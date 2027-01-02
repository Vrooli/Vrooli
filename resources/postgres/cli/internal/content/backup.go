package content

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"

	"github.com/lib/pq"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/envkit-go"
)

// ToolRunner runs one of the programs that come with PostgreSQL, such as
// pg_dump, and returns what it said on standard error.
type ToolRunner func(ctx context.Context, tool string, args, env []string) (string, error)

// restoring starts the name of a database that is not complete yet. No app knows
// it, and what an ended computer leaves behind can be told by it.
const restoring = "vrooli_restoring_"

// BackupCommandGroup registers the commands that save one database as a file and
// bring it back, and the one for the server's users. Data Backup Manager calls
// them.
func BackupCommandGroup(h *Handlers) cliapp.CommandGroup {
	if h == nil {
		h = Default()
	}
	return cliapp.CommandGroup{
		Title: "Backup",
		Commands: []cliapp.Command{
			{
				Name:        "dump",
				Description: "Save one database to a new file while its apps go on working",
				Usage:       "resource-postgres dump --database <name> --output <new file>",
				Run:         h.Dump,
			},
			{
				Name:        "restore",
				Description: "Bring a saved database back under a name that is not in use",
				Usage:       "resource-postgres restore --database <name> --input <file> [--no-owner]",
				Run:         h.Restore,
			},
			{
				Name:        "dump-users",
				Description: "Save the server's users and their rights to a new file, without their passwords",
				Usage:       "resource-postgres dump-users --output <new file> [--with-password-hashes]",
				Run:         h.DumpUsers,
			},
			{
				Name:        "restore-users",
				Description: "Create the saved users that this server does not have; nothing changes for the others",
				Usage:       "resource-postgres restore-users --input <file>",
				Run:         h.RestoreUsers,
			},
		},
	}
}

// Dump saves a database as it is at one moment. The file appears under its name
// only when it is complete.
func (h *Handlers) Dump(args []string) error {
	fs := flag.NewFlagSet("dump", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	database := fs.String("database", "", "Database to save")
	output := fs.String("output", "", "New file to save it to")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	if *database == "" || *output == "" {
		return errors.New("--database and --output are required")
	}
	// Not compressed: the backup store compresses, and finds what is unchanged
	// since the last time only in plain data.
	if err := h.saveTo(*output, "pg_dump", "--format=custom", "--compress=0", "--dbname="+connection(*database)); err != nil {
		return fmt.Errorf("save database %q: %w", *database, err)
	}
	return nil
}

// DumpUsers saves what belongs to the server and not to one database. Who has the
// hash of a password can try passwords against it for as long as they like, so
// hashes are in the file only when asked for.
func (h *Handlers) DumpUsers(args []string) error {
	fs := flag.NewFlagSet("dump-users", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	output := fs.String("output", "", "New file to save them to")
	hashes := fs.Bool("with-password-hashes", false, "Save the hashes of the passwords, too; treat the file like the passwords")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	if *output == "" {
		return errors.New("--output is required")
	}
	options := []string{"--roles-only"}
	if !*hashes {
		options = append(options, "--no-role-passwords")
	}
	if err := h.saveTo(*output, "pg_dumpall", options...); err != nil {
		return fmt.Errorf("save the users: %w", err)
	}
	return nil
}

// RestoreUsers creates the users that are missing, all of them or none. The
// others stay untouched: an old file would give them their old passwords, and
// rights that they have lost since.
func (h *Handlers) RestoreUsers(args []string) error {
	fs := flag.NewFlagSet("restore-users", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	input := fs.String("input", "", "File that dump-users made")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	if *input == "" {
		return errors.New("--input is required")
	}
	saved, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	password, err := h.resolvePassword()
	if err != nil {
		return err
	}
	ctx := context.Background()
	server, err := openManagedAdminDatabase(ctx, DatabaseEnsureRequest{
		Host: h.resolveHost(defaultInstance), Port: h.resolvePort(), User: h.resolveUser(), Password: password,
	})
	if err != nil {
		return err
	}
	defer server.Close()
	var known pq.StringArray
	if err := server.QueryRowContext(ctx, "SELECT array_agg(rolname::text) FROM pg_roles").Scan(&known); err != nil {
		return fmt.Errorf("list the users: %w", err)
	}
	missing, err := withoutUsers(string(saved), known)
	if err != nil {
		return fmt.Errorf("read %s: %w", *input, err)
	}
	// Neither the server's log nor an error of psql repeats a statement.
	script := "\\set VERBOSITY terse\nSET log_statement = 'none'; SET log_min_error_statement = 'panic';\n" + missing
	return h.runPSQLAs(password, "", "postgres", []string{"-q", "--single-transaction", "-f", "-"}, strings.NewReader(script))
}

// withoutUsers leaves out the statements that would create or change one of these
// users: a role itself, its settings, its comment, what it is a member of, and
// which settings of the server it may change.
func withoutUsers(script string, names []string) (string, error) {
	var out strings.Builder
	for script != "" {
		statement, rest, err := nextStatement(script)
		if err != nil {
			return "", err
		}
		if name, is := userOf(strings.TrimSpace(statement)); !is || !slices.Contains(names, name) {
			out.WriteString(statement)
		}
		script = rest
	}
	return out.String(), nil
}

// userOf reads which user a statement of pg_dumpall is about.
func userOf(statement string) (string, bool) {
	if grant, is := strings.CutPrefix(statement, "GRANT "); is {
		// "GRANT boss TO app", or "GRANT SET ON PARAMETER work_mem TO app".
		if !strings.HasPrefix(grant, `"`) {
			if rights, setting, is := strings.Cut(grant, " ON PARAMETER "); is && !strings.Contains(rights, " TO ") {
				grant = setting
			}
		}
		_, member := leadingName(grant)
		if member, is = strings.CutPrefix(member, " TO "); !is {
			return "", false
		}
		name, _ := leadingName(member)
		return name, true
	}
	if label, is := strings.CutPrefix(statement, "SECURITY LABEL FOR "); is {
		_, statement = leadingName(label)
	}
	for _, start := range []string{"CREATE ROLE ", "ALTER ROLE ", "COMMENT ON ROLE ", " ON ROLE "} {
		if about, is := strings.CutPrefix(statement, start); is {
			name, _ := leadingName(about)
			return name, true
		}
	}
	return "", false
}

// leadingName splits off the name that text starts with, which may be quoted.
func leadingName(text string) (name, rest string) {
	if !strings.HasPrefix(text, `"`) {
		end := strings.IndexAny(text, "; \n")
		if end < 0 {
			end = len(text)
		}
		return text[:end], text[end:]
	}
	for i := 1; i < len(text); i++ {
		if text[i] != '"' {
			continue
		}
		if !strings.HasPrefix(text[i+1:], `"`) {
			return strings.ReplaceAll(text[1:i], `""`, `"`), text[i+1:]
		}
		i++
	}
	return text, ""
}

// nextStatement splits off the first statement, comment line or psql command.
// Lines would not do: a user may put line breaks into a setting of their own, and
// without its first line the rest of it would run as statements. pg_dumpall
// doubles every quote and backslash inside a value, so counting quotes is enough.
func nextStatement(script string) (statement, rest string, err error) {
	var quote byte
	for i := 0; i < len(script); i++ {
		c := script[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == ';':
			return script[:i+1], script[i+1:], nil
		case c == '\\' || strings.HasPrefix(script[i:], "--"):
			end := strings.IndexByte(script[i:], '\n')
			if end < 0 {
				return script, "", nil
			}
			return script[:i+end+1], script[i+end+1:], nil
		}
	}
	if quote != 0 || strings.TrimSpace(script) != "" {
		return "", "", errors.New("the file ends in the middle of a statement")
	}
	return script, "", nil
}

// saveTo lets a tool write a file that nobody else can read, and that has its
// name only when it is complete.
func (h *Handlers) saveTo(output, tool string, options ...string) (err error) {
	if _, err := os.Lstat(output); err == nil {
		return fmt.Errorf("%s exists already", output)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	partial := output + ".partial"
	file, err := os.OpenFile(partial, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(partial)
		}
	}()
	if err := file.Close(); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := h.runTool(ctx, tool, append(options, "--file="+partial)...); err != nil {
		return err
	}
	return os.Rename(partial, output)
}

// Restore brings a file that Dump made back as a new database. It works under a
// name of its own and takes the wanted one at the end: no app meets a database
// that is still being filled, and what goes wrong can only touch the new one.
func (h *Handlers) Restore(args []string) (err error) {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(h.Stderr)
	database := fs.String("database", "", "Name for the restored database; it must not be in use")
	input := fs.String("input", "", "File that dump made")
	noOwner := fs.Bool("no-owner", false, "Give everything to the signed-in user instead of its first owners, and leave out who may use it")
	if err := parseOnlyFlags(fs, args); err != nil {
		return err
	}
	if *database == "" || *input == "" {
		return errors.New("--database and --input are required")
	}
	if slices.Contains([]string{"postgres", "template0", "template1"}, *database) {
		return fmt.Errorf("%q belongs to the server itself; restore under another name", *database)
	}
	if len(*database) > maxNameBytes {
		return fmt.Errorf("the name is longer than the %d bytes that PostgreSQL keeps", maxNameBytes)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// Asked before anything is created: is it such a file, and a whole one?
	if err := h.runTool(ctx, "pg_restore", "--list", "--file="+os.DevNull, *input); err != nil {
		return fmt.Errorf("read %s: %w", *input, err)
	}
	password, err := h.resolvePassword()
	if err != nil {
		return err
	}
	server, err := openManagedAdminDatabase(ctx, DatabaseEnsureRequest{
		Host: h.resolveHost(defaultInstance), Port: h.resolvePort(), User: h.resolveUser(), Password: password,
	})
	if err != nil {
		return err
	}
	defer server.Close()
	var taken bool
	if err := server.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", *database).Scan(&taken); err != nil {
		return fmt.Errorf("look for database %q: %w", *database, err)
	}
	if taken {
		return fmt.Errorf("database %q exists and stays as it is; restore under another name", *database)
	}
	// template0 has nothing of this server in it that the file has, too.
	own := restoring + strings.ToLower(rand.Text())
	if _, err := server.ExecContext(ctx, "CREATE DATABASE "+pq.QuoteIdentifier(own)+" TEMPLATE template0"); err != nil {
		return fmt.Errorf("create a database: %w", err)
	}
	options := []string{"--exit-on-error", "--single-transaction", "--dbname=" + connection(own)}
	if *noOwner {
		options = append(options, "--no-owner", "--no-privileges")
	}
	if err := h.runTool(ctx, "pg_restore", append(options, *input)...); err != nil {
		err = fmt.Errorf("restore database %q: %w", *database, err)
		// Forced, because the server may still work on what an ended pg_restore
		// sent. Nobody else is in there.
		if _, undo := server.ExecContext(context.WithoutCancel(ctx), "DROP DATABASE "+pq.QuoteIdentifier(own)+" WITH (FORCE)"); undo != nil {
			err = errors.Join(err, fmt.Errorf("the unfinished database %q stays: %w", own, undo))
		}
		return err
	}
	// The server refuses a name that somebody took meanwhile.
	if _, err := server.ExecContext(ctx, "ALTER DATABASE "+pq.QuoteIdentifier(own)+" RENAME TO "+pq.QuoteIdentifier(*database)); err != nil {
		return fmt.Errorf("everything is restored and complete, but as database %q, because it could not get the name %q: %w", own, *database, err)
	}
	fmt.Fprintf(h.Stdout, "database %q restored\n", *database)
	return nil
}

// maxNameBytes is where the server cuts a longer name off without an error.
const maxNameBytes = 63

func parseOnlyFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected positional arguments: %v", fs.Args())
	}
	return nil
}

// connection names a database so that no part of the name can be taken for
// another setting, such as a different server.
func connection(database string) string {
	return "dbname='" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(database) + "'"
}

func (h *Handlers) runTool(ctx context.Context, tool string, args ...string) error {
	password, err := h.resolvePassword()
	if err != nil {
		return err
	}
	run := h.Tool
	if run == nil {
		run = runStagedTool
	}
	// The password travels in the child environment, never in argv.
	said, err := run(ctx, tool, args, []string{
		"PGHOST=" + h.resolveHost(defaultInstance), "PGPORT=" + h.resolvePort(), "PGUSER=" + h.resolveUser(),
		"PGPASSWORD=" + password,
	})
	if ctx.Err() != nil {
		return errors.New("it was interrupted")
	}
	if err != nil {
		if said = strings.TrimSpace(said); said != "" {
			return fmt.Errorf("%w: %s", err, said)
		}
		return err
	}
	return nil
}

// runStagedTool has no time limit: how long a large database takes is not known
// here, and the caller can end it.
func runStagedTool(ctx context.Context, tool string, args, env []string) (string, error) {
	executable, loader, err := lookupTool(tool)
	if err != nil {
		return "", err
	}
	// #nosec G204 -- the program is one of two fixed names beside the psql client
	// that LookupPSQL checked.
	command := exec.CommandContext(ctx, executable, args...)
	command.Env = envkit.WithOverlay(envkit.Env(os.Environ()), envkit.Resource, envkit.Env(append(env, loader...)))
	var stderr bytes.Buffer
	command.Stderr = &stderr
	err = command.Run()
	return stderr.String(), err
}

// lookupTool finds a program in the folder of the psql client, so that it is of
// the server's version: an older pg_dump refuses to work. A client that Vrooli
// brought along needs its own libraries, too, which loader names.
func lookupTool(tool string) (path string, loader []string, err error) {
	client, stagedRoot, err := lookupPSQL()
	if err != nil {
		return "", nil, err
	}
	if stagedRoot != "" && runtime.GOOS == "linux" {
		if loader, err = stagedClientLibraries(client, stagedRoot); err != nil {
			return "", nil, err
		}
	}
	if runtime.GOOS == "windows" {
		tool += ".exe"
	}
	path = filepath.Join(filepath.Dir(client), tool)
	if err := executableAt(path); err != nil {
		return "", nil, fmt.Errorf("%s is not usable: %w", path, err)
	}
	return path, loader, nil
}
