package sources

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"data-backup-manager/internal/failures"
)

// resource-postgres has these commands and finds host, user and password itself,
// so no secret ever appears in argv (resources/postgres/docs/OPERATIONS.md):
//
//	resource-postgres dump          --database <name> --output <new file>
//	resource-postgres restore       --database <name> --input <file>
//	resource-postgres dump-users    --output <new file>
//	resource-postgres restore-users --input <file>
//	resource-postgres content list
//
// restore creates the database and refuses a name that is in use. restore-users
// changes nothing about users that exist.

const (
	postgresBinary     = "resource-postgres"
	postgresSubDump    = "dump"
	postgresSubRestore = "restore"
	postgresFlagDB     = "--database"
	postgresFlagOutput = "--output"
	postgresFlagInput  = "--input"
	postgresDumpFile   = "dump.pgdump"
	postgresUsersFile  = "users.sql"
)

// PostgresUsers is the locator of a target of KindPostgresUsers, and the location
// to restore it to.
const PostgresUsers = "users"

// PostgresDatabaseOf is the database that Vrooli gives a scenario
// (internal/scenarioruntime, InstanceKey.Namespace).
func PostgresDatabaseOf(scenario string) string {
	return "vrooli_" + strings.ReplaceAll(scenario, "-", "_")
}

// PostgresDatabases lists the databases of the server, templates left out.
func PostgresDatabases(ctx context.Context, runner CommandRunner) ([]string, error) {
	out, err := runner.Run(ctx, postgresBinary, "content", "list")
	if err != nil {
		return nil, fmt.Errorf("list the Postgres databases: %w", err)
	}
	var names []string
	for line := range strings.Lines(string(out)) {
		if name := strings.TrimRight(line, "\r\n"); name != "" {
			names = append(names, name)
		}
	}
	return names, nil
}

// postgresCause asks the server what a failed dump means. Its own message can be
// in any language, and is about the command.
func postgresCause(ctx context.Context, runner CommandRunner, database string, err error) error {
	if ctx.Err() != nil {
		return err
	}
	names, unreachable := PostgresDatabases(ctx, runner)
	switch {
	case unreachable != nil:
		return fmt.Errorf("%w: %w", failures.Cause{
			Code: failures.SourceUnreadable, Category: failures.CategorySource, Scope: failures.ScopeTarget, Retryable: true,
			Message:    "the Postgres server could not be reached, so nothing new was saved; the earlier backups stay",
			NextAction: "start it with `vrooli resource start postgres`; the next backup tries again",
		}, err)
	case database != "" && !slices.Contains(names, database):
		return fmt.Errorf("%w: %w", failures.Cause{
			Code: failures.SourceMissing, Category: failures.CategorySource, Scope: failures.ScopeTarget,
			Message:    fmt.Sprintf("the Postgres server has no database %q any more; its earlier backups stay", database),
			NextAction: "restore it, or deregister this target if nobody needs the database any longer",
		}, err)
	}
	return err
}

// postgresCapturer captures a PostgreSQL database by delegating to the
// resource-postgres CLI (which wraps pg_dump/pg_restore). Credentials are
// self-sourced by the resource CLI; this capturer never passes secrets in argv.
type postgresCapturer struct {
	runner CommandRunner
}

// Compile-time guarantee.
var _ Capturer = (*postgresCapturer)(nil)

func newPostgresCapturer(r CommandRunner) *postgresCapturer {
	return &postgresCapturer{runner: r}
}

func (c *postgresCapturer) Kind() SourceKind { return KindPostgres }

// Capture runs:
//
//	resource-postgres dump --database <spec.Locator> --output <StageDir>/postgres/dump.pgdump
//
// The artifact is the folder, not the file: the engine can't restore a snapshot
// of a single file into a folder.
func (c *postgresCapturer) Capture(ctx context.Context, spec CaptureSpec) (Artifact, error) {
	dir := filepath.Join(spec.StageDir, "postgres")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Artifact{}, fmt.Errorf("postgres capture: %w", err)
	}
	dst := filepath.Join(dir, postgresDumpFile)
	_, err := c.runner.Run(ctx, postgresBinary,
		postgresSubDump,
		postgresFlagDB, spec.Locator,
		postgresFlagOutput, dst,
	)
	if err != nil {
		return Artifact{}, fmt.Errorf("postgres capture %q: %w", spec.Locator, postgresCause(ctx, c.runner, spec.Locator, err))
	}
	return folderWith(dst)
}

// folderWith is the artifact of a command that wrote one file into a folder of
// its own.
func folderWith(file string) (Artifact, error) {
	info, err := os.Stat(file)
	if err != nil {
		return Artifact{}, fmt.Errorf("the dump is not where it should be: %w", err)
	}
	return Artifact{Path: filepath.Dir(file), Bytes: info.Size()}, nil
}

// Restore runs:
//
//	resource-postgres restore --database <spec.Target> --input <spec.ArtifactPath>/dump.pgdump
//
// spec.Target is the destination database name; no secrets appear in argv.
func (c *postgresCapturer) Restore(ctx context.Context, spec RestoreSpec) error {
	if spec.Target == "" || strings.ContainsAny(spec.Target, `/\`) {
		return fmt.Errorf("postgres restore: %q is no name; the location of a database is a new name for it on the server", spec.Target)
	}
	_, err := c.runner.Run(ctx, postgresBinary,
		postgresSubRestore,
		postgresFlagDB, spec.Target,
		postgresFlagInput, filepath.Join(spec.ArtifactPath, postgresDumpFile),
	)
	if err != nil {
		return fmt.Errorf("postgres restore %q: %w", spec.Target, err)
	}
	return nil
}

// postgresUsersCapturer saves the users of the server. They belong to none of its
// databases.
type postgresUsersCapturer struct{ runner CommandRunner }

var _ Capturer = (*postgresUsersCapturer)(nil)

func (c *postgresUsersCapturer) Kind() SourceKind { return KindPostgresUsers }

func (c *postgresUsersCapturer) Capture(ctx context.Context, spec CaptureSpec) (Artifact, error) {
	dir := filepath.Join(spec.StageDir, "postgres")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Artifact{}, fmt.Errorf("postgres users capture: %w", err)
	}
	file := filepath.Join(dir, postgresUsersFile)
	if _, err := c.runner.Run(ctx, postgresBinary, "dump-users", postgresFlagOutput, file); err != nil {
		return Artifact{}, fmt.Errorf("postgres users capture: %w", postgresCause(ctx, c.runner, "", err))
	}
	return folderWith(file)
}

// Restore creates users on the running server. Whoever gives a folder wants to look
// at the backup, not that.
func (c *postgresUsersCapturer) Restore(ctx context.Context, spec RestoreSpec) error {
	if spec.Target != PostgresUsers {
		return fmt.Errorf("postgres users restore: this creates the missing users on the running server; give the location %q if you want that", PostgresUsers)
	}
	if _, err := c.runner.Run(ctx, postgresBinary, "restore-users", postgresFlagInput, filepath.Join(spec.ArtifactPath, postgresUsersFile)); err != nil {
		return fmt.Errorf("postgres users restore: %w", err)
	}
	return nil
}
