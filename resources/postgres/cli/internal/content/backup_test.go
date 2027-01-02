package content

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// startServer runs a real PostgreSQL of its own, with its data in a temporary
// folder. It runs only when asked, with the PostgreSQL this computer has already
// downloaded:
//
//	VROOLI_PROOF_POSTGRES=$HOME/.vrooli/artifacts/postgres go test ./postgres/cli/internal/content/
func startServer(t *testing.T) *Handlers {
	t.Helper()
	artifacts := os.Getenv("VROOLI_PROOF_POSTGRES")
	if artifacts == "" || runtime.GOOS == "windows" {
		t.Skip("set VROOLI_PROOF_POSTGRES to a downloaded PostgreSQL artifact folder")
	}
	client, err := findPSQL(artifacts)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(psqlExecutableEnv, client)
	bin, folder := filepath.Dir(client), t.TempDir()
	secret := filepath.Join(folder, "secret")
	if err := os.WriteFile(secret, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	data := filepath.Join(folder, "data")
	environment := append(os.Environ(), serverLibraries(t, bin)...)
	setup := exec.Command(filepath.Join(bin, "initdb"), "-D", data, "-U", "vrooli", "--pwfile="+secret, "-A", "scram-sha-256", "-E", "UTF8", "--no-locale", "--no-sync")
	setup.Env = environment
	if out, err := setup.CombinedOutput(); err != nil {
		t.Fatalf("initdb: %v %s", err, out)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(listener.Addr().(*net.TCPAddr).Port)
	listener.Close()
	server := exec.Command(filepath.Join(bin, "postgres"), "-D", data, "-p", port, "-c", "listen_addresses=127.0.0.1",
		"-c", "unix_socket_directories=", "-c", "shared_buffers=8MB", "-c", "fsync=off")
	server.Env = environment
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = server.Process.Signal(os.Interrupt)
		_ = server.Wait()
	})
	h, _, _ := newHandlers(t, NewProcessRunner(), map[string]string{
		"POSTGRES_HOST": "127.0.0.1", "POSTGRES_PORT": port, "POSTGRES_USER": "vrooli", "POSTGRES_PASSWORD": "secret",
	})
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(100 * time.Millisecond) {
		db, err := openManagedDatabase(t.Context(), address(h), "postgres")
		if err == nil {
			db.Close()
			return h
		}
		if time.Now().After(deadline) {
			t.Fatalf("the server does not answer: %v", err)
		}
	}
}

// serverLibraries is how the manifest lets the staged server find its libraries.
func serverLibraries(t *testing.T, bin string) []string {
	t.Helper()
	manifest, err := os.ReadFile("../../../resource.json")
	if err != nil {
		t.Fatal(err)
	}
	folders, _ := filepath.Glob(filepath.Join(bin, "../../../*-linux-gnu"))
	if len(folders) == 0 {
		return nil
	}
	for _, m := range regexp.MustCompile(`"(LD_PRELOAD)": "([^"]+)"`).FindAllSubmatch(manifest, -1) {
		if value := string(m[2]); strings.Contains(value, "/"+filepath.Base(folders[0])+"/") {
			root := filepath.Join(folders[0], "../../..")
			return []string{"LD_PRELOAD=" + strings.ReplaceAll(value, "${RESOURCE_ARTIFACT_DIR}", root)}
		}
	}
	return nil
}

func address(h *Handlers) DatabaseEnsureRequest {
	return DatabaseEnsureRequest{Host: h.resolveHost(""), Port: h.resolvePort(), User: "vrooli", Password: "secret"}
}

func open(t *testing.T, h *Handlers, database string) *sql.DB {
	t.Helper()
	db, err := openManagedDatabase(t.Context(), address(h), database)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func do(t *testing.T, db *sql.DB, statement string) {
	t.Helper()
	if _, err := db.Exec(statement); err != nil {
		t.Fatalf("%s: %v", statement, err)
	}
}

func answer(t *testing.T, db *sql.DB, query string) (out string) {
	t.Helper()
	if err := db.QueryRow(query).Scan(&out); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return out
}

func exists(t *testing.T, h *Handlers, database string) bool {
	t.Helper()
	var there bool
	if err := open(t, h, "postgres").QueryRow("SELECT EXISTS (SELECT 1 FROM pg_database WHERE datname = $1)", database).Scan(&there); err != nil {
		t.Fatal(err)
	}
	return there
}

// unfinished lists the databases that a restore made and did not hand over.
func unfinished(t *testing.T, h *Handlers) (names []string) {
	t.Helper()
	rows, err := open(t, h, "postgres").Query("SELECT datname FROM pg_database WHERE starts_with(datname, $1)", restoring)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		names = append(names, name)
	}
	return names
}

func dump(t *testing.T, h *Handlers, database string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "saved")
	if err := h.Dump([]string{"--database", database, "--output", file}); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestADatabaseInUseComesBackAsItWasAtOneMoment(t *testing.T) {
	h := startServer(t)
	const name = `shop-1 host=elsewhere 'a\b`
	do(t, open(t, h, "postgres"), `CREATE DATABASE "`+name+`"`)
	db := open(t, h, name)
	do(t, db, `CREATE ROLE clerk; CREATE TABLE orders (id serial PRIMARY KEY, note text); CREATE TABLE copies (id int REFERENCES orders);
		CREATE VIEW recent AS SELECT * FROM orders; ALTER TABLE orders OWNER TO clerk;
		INSERT INTO orders (note) SELECT repeat('ü', 200) FROM generate_series(1, 20000); INSERT INTO copies SELECT id FROM orders;
		SELECT lo_from_bytea(0, 'a large object')`)

	ctx, stop := context.WithCancel(t.Context())
	wrote := make(chan int)
	go func() {
		n := 0
		for ctx.Err() == nil {
			if _, err := db.Exec(`WITH o AS (INSERT INTO orders (note) VALUES ('while it is saved') RETURNING id) INSERT INTO copies SELECT id FROM o`); err == nil {
				n++
			}
		}
		wrote <- n
	}()
	file := dump(t, h, name)
	stop()
	if n := <-wrote; n == 0 {
		t.Fatal("the app could not write while its database was saved")
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("others can read the file: %v %v", info.Mode(), err)
	}

	if err := h.Restore([]string{"--database", "back", "--input", file}); err != nil {
		t.Fatal(err)
	}
	back := open(t, h, "back")
	if got := answer(t, back, `SELECT (count(*) >= 20000 AND count(*) = (SELECT count(*) FROM copies) AND count(*) = (SELECT count(*) FROM recent))::text FROM orders`); got != "true" {
		t.Fatal("the two tables, filled together, came back from different moments")
	}
	if got := answer(t, back, `SELECT tableowner FROM pg_tables WHERE tablename = 'orders'`); got != "clerk" {
		t.Fatalf("the table belongs to %s", got)
	}
	if got := answer(t, back, `SELECT count(*)::text FROM pg_largeobject_metadata`); got != "1" {
		t.Fatalf("%s large objects came back", got)
	}
	do(t, back, `INSERT INTO orders (note) VALUES ('the numbering goes on')`)
}

func TestRestoreLeavesADatabaseOfThatNameAlone(t *testing.T) {
	h := startServer(t)
	admin := open(t, h, "postgres")
	do(t, admin, `CREATE DATABASE app`)
	app := open(t, h, "app")
	do(t, app, `CREATE TABLE t (v text); INSERT INTO t VALUES ('old')`)
	file := dump(t, h, "app")
	do(t, app, `UPDATE t SET v = 'new'`)

	if err := h.Restore([]string{"--database", "app", "--input", file}); err == nil || !strings.Contains(err.Error(), "another name") {
		t.Fatalf("restore over the app's data: %v", err)
	}
	if got := answer(t, app, `SELECT v FROM t`); got != "new" {
		t.Fatalf("the app's data is %q", got)
	}
	for _, name := range []string{"postgres", "template0", "template1", strings.Repeat("n", 64)} {
		if err := h.Restore([]string{"--database", name, "--input", file}); err == nil {
			t.Errorf("restored as %q", name)
		}
	}
	if got := unfinished(t, h); len(got) != 0 {
		t.Fatalf("left behind: %v", got)
	}
}

// An app that starts while its database is being restored makes itself an empty
// one and writes into it.
func TestADatabaseThatAppearsDuringTheRestoreStays(t *testing.T) {
	h := startServer(t)
	admin := open(t, h, "postgres")
	do(t, admin, `CREATE DATABASE app`)
	app := open(t, h, "app")
	do(t, app, `CREATE TABLE t AS SELECT 'old' AS v`)
	file := dump(t, h, "app")
	app.Close()
	do(t, admin, `DROP DATABASE app`)

	h.Tool = func(ctx context.Context, tool string, args, env []string) (string, error) {
		said, err := runStagedTool(ctx, tool, args, env)
		if tool == "pg_restore" && args[0] != "--list" {
			if exists(t, h, "app") {
				t.Error("the database had its name before it was complete")
			}
			do(t, admin, `CREATE DATABASE app`)
			do(t, open(t, h, "app"), `CREATE TABLE t AS SELECT 'written by the app' AS v`)
		}
		return said, err
	}
	err := h.Restore([]string{"--database", "app", "--input", file})
	left := unfinished(t, h)
	if err == nil || len(left) != 1 || !strings.Contains(err.Error(), left[0]) {
		t.Fatalf("%v does not name %v", err, left)
	}
	if got := answer(t, open(t, h, "app"), `SELECT v FROM t`); got != "written by the app" {
		t.Fatalf("the app's data is %q", got)
	}
	if got := answer(t, open(t, h, left[0]), `SELECT v FROM t`); got != "old" {
		t.Fatalf("the restored data is %q", got)
	}
}

func TestAnInterruptedRestoreLeavesNothingBehind(t *testing.T) {
	h := startServer(t)
	do(t, open(t, h, "postgres"), `CREATE DATABASE app`)
	do(t, open(t, h, "app"), `CREATE TABLE t AS SELECT repeat(md5(i::text), 20) AS v FROM generate_series(1, 200000) i`)
	file := dump(t, h, "app")
	ended := make(chan struct{})
	h.Tool = func(ctx context.Context, tool string, args, env []string) (string, error) {
		if args[0] == "--list" {
			return runStagedTool(ctx, tool, args, env)
		}
		go func() {
			defer close(ended)
			time.Sleep(300 * time.Millisecond)
			self, _ := os.FindProcess(os.Getpid())
			_ = self.Signal(os.Interrupt)
		}()
		// Its connection outlives it, as that of a killed pg_restore can.
		do(t, open(t, h, strings.Split(args[2], "'")[1]), `SELECT 1`)
		return runStagedTool(ctx, tool, args, env)
	}
	err := h.Restore([]string{"--database", "back", "--input", file})
	<-ended
	if err == nil || !strings.Contains(err.Error(), "interrupted") {
		t.Fatalf("an interrupted restore says %v", err)
	}
	if left := unfinished(t, h); len(left) != 0 || exists(t, h, "back") {
		t.Fatalf("left behind: %v, back: %v", left, exists(t, h, "back"))
	}
}

// Whoever saved the users, or brings them back, must not change the password of
// a user that is there.
func TestUsersComeBackAndTheOthersStayAsTheyAre(t *testing.T) {
	h := startServer(t)
	admin := open(t, h, "postgres")
	do(t, admin, `CREATE ROLE clerk LOGIN PASSWORD 'first'; CREATE ROLE "Night Shift"; GRANT clerk TO "Night Shift"; CREATE ROLE clerks`)
	hashOf := func(name string) string {
		return answer(t, admin, `SELECT coalesce(rolpassword, 'none') FROM pg_authid WHERE rolname = '`+name+`'`)
	}
	before, own := hashOf("clerk"), hashOf("vrooli")
	folder := t.TempDir()
	plain, secret := filepath.Join(folder, "plain"), filepath.Join(folder, "secret")
	if err := errors.Join(h.DumpUsers([]string{"--output", plain}), h.DumpUsers([]string{"--output", secret, "--with-password-hashes"})); err != nil {
		t.Fatal(err)
	}
	for file, wants := range map[string]bool{plain: false, secret: true} {
		text, err := os.ReadFile(file)
		if err != nil || strings.Contains(string(text), "SCRAM-SHA-256") != wants {
			t.Errorf("%s: hashes in the file: %v, %v", filepath.Base(file), !wants, err)
		}
		if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("others can read %s", filepath.Base(file))
		}
	}

	do(t, admin, `ALTER ROLE vrooli PASSWORD 'secret'; DROP ROLE "Night Shift"; DROP ROLE clerk`)
	now := hashOf("vrooli")
	if now == own {
		t.Fatal("the hash should differ, it has a new salt")
	}
	if err := h.RestoreUsers([]string{"--input", secret}); err != nil {
		t.Fatal(err)
	}
	if hashOf("vrooli") != now {
		t.Fatal("the file changed a user that was there")
	}
	if hashOf("clerk") != before {
		t.Fatal("clerk has another password than when it was saved")
	}
	if got := answer(t, admin, `SELECT pg_has_role('Night Shift', 'clerk', 'member')::text`); got != "true" {
		t.Fatal("the users came back without belonging together")
	}
}

// The file is run by an administrator. Any user can write a setting of their own
// into it, and what a user may do can have changed since it was made.
func TestAnOldFileGivesNobodyMoreRights(t *testing.T) {
	h := startServer(t)
	admin := open(t, h, "postgres")
	do(t, admin, `CREATE ROLE clerk LOGIN; CREATE ROLE "the ""TO clerk"" one" LOGIN; CREATE ROLE newcomer LOGIN; CREATE ROLE boss`)
	do(t, admin, `GRANT boss TO clerk WITH ADMIN OPTION; GRANT boss TO "the ""TO clerk"" one"; GRANT boss TO newcomer; GRANT SET ON PARAMETER log_statement TO clerk, newcomer; GRANT ALTER SYSTEM ON PARAMETER work_mem TO clerk; CREATE ROLE "b ON PARAMETER c"; GRANT boss TO "b ON PARAMETER c"; COMMENT ON ROLE clerk IS 'it''s; old'`)
	do(t, admin, `ALTER ROLE clerk SET "my.note" = E'\nALTER  ROLE clerk SUPERUSER;\nGRANT boss  TO clerk;\\n'`)
	do(t, admin, `ALTER ROLE newcomer SET "my.note" = E'it''s\nmine; \\\\ all of it'`)
	file := filepath.Join(t.TempDir(), "users")
	if err := h.DumpUsers([]string{"--output", file}); err != nil {
		t.Fatal(err)
	}
	do(t, admin, `REVOKE boss FROM clerk; REVOKE boss FROM "b ON PARAMETER c"; REVOKE boss FROM "the ""TO clerk"" one"; REVOKE SET ON PARAMETER log_statement FROM clerk; REVOKE ALTER SYSTEM ON PARAMETER work_mem FROM clerk; COMMENT ON ROLE clerk IS 'new'; ALTER ROLE clerk RESET ALL`)
	setting := `SELECT coalesce(array_to_string(rolconfig, ','), 'none') FROM pg_roles WHERE rolname = '`
	note := answer(t, admin, setting+`newcomer'`)
	do(t, admin, `REVOKE SET ON PARAMETER log_statement FROM newcomer; DROP ROLE newcomer`)

	if err := h.RestoreUsers([]string{"--input", file}); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{
		`SELECT count(*)::text FROM pg_auth_members WHERE roleid = 'boss'::regrole AND member <> 'newcomer'::regrole`:                             "0",
		`SELECT pg_has_role('newcomer', 'boss', 'member')::text`:                                                                                  "true",
		`SELECT (has_parameter_privilege('clerk', 'log_statement', 'SET') OR has_parameter_privilege('clerk', 'work_mem', 'ALTER SYSTEM'))::text`: "false",
		`SELECT has_parameter_privilege('newcomer', 'log_statement', 'SET')::text`:                                                                "true",
		`SELECT rolsuper::text FROM pg_roles WHERE rolname = 'clerk'`:                                                                             "false",
		`SELECT shobj_description('clerk'::regrole, 'pg_authid')`:                                                                                 "new",
		setting + `clerk'`:    "none",
		setting + `newcomer'`: note,
	} {
		if got := answer(t, admin, query); got != want {
			t.Errorf("%s\nis %q, not %q", query, got, want)
		}
	}
}

func TestACutFileOfUsersIsRefused(t *testing.T) {
	for _, script := range []string{"CREATE ROLE clerk;\nALTER ROLE clerk SET x TO 'half", "CREATE ROLE clerk;\nALTER ROLE cl"} {
		if got, err := withoutUsers(script, nil); err == nil {
			t.Errorf("%q was taken as %q", script, got)
		}
	}
}

func TestAFailedRestoreOfUsersDoesNotRepeatAHash(t *testing.T) {
	h := startServer(t)
	said := h.Stderr.(*bytes.Buffer)
	broken := filepath.Join(t.TempDir(), "users")
	if err := os.WriteFile(broken, []byte("CREATE ROLE clerk;\nALTER ROLE clerk WITH LOGN PASSWORD 'SCRAM-SHA-256$4096:abc';\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	err := h.RestoreUsers([]string{"--input", broken})
	if err == nil || strings.Contains(err.Error()+said.String(), "SCRAM") {
		t.Fatalf("%v %s", err, said)
	}
	if got := answer(t, open(t, h, "postgres"), `SELECT count(*)::text FROM pg_roles WHERE rolname = 'clerk'`); got != "0" {
		t.Fatal("half of the users are there")
	}
}

func TestAFailedRestoreLeavesNothingBehind(t *testing.T) {
	h := startServer(t)
	admin := open(t, h, "postgres")
	do(t, admin, `CREATE DATABASE app`)
	app := open(t, h, "app")
	do(t, app, `CREATE ROLE gone; CREATE TABLE t AS SELECT repeat(md5(i::text), 20) AS v FROM generate_series(1, 5000) i; ALTER TABLE t OWNER TO gone`)
	file := dump(t, h, "app")

	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	cut, other := filepath.Join(t.TempDir(), "cut"), filepath.Join(t.TempDir(), "other")
	if err := errors.Join(os.WriteFile(cut, whole[:len(whole)/2], 0o600), os.WriteFile(other, []byte("no database"), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, broken := range []string{cut, other} {
		if err := h.Restore([]string{"--database", "back", "--input", broken}); err == nil || exists(t, h, "back") || len(unfinished(t, h)) != 0 {
			t.Fatalf("%s: %v, database there: %v", filepath.Base(broken), err, exists(t, h, "back"))
		}
	}

	do(t, app, `ALTER TABLE t OWNER TO vrooli; DROP ROLE gone`)
	if err := h.Restore([]string{"--database", "back", "--input", file}); err == nil || !strings.Contains(err.Error(), `"gone"`) || exists(t, h, "back") || len(unfinished(t, h)) != 0 {
		t.Fatalf("an owner is missing: %v", err)
	}
	if err := h.Restore([]string{"--database", "back", "--input", file, "--no-owner"}); err != nil {
		t.Fatal(err)
	}
	if got := answer(t, open(t, h, "back"), `SELECT count(*)::text FROM t`); got != "5000" {
		t.Fatalf("%s rows came back", got)
	}
}

func TestDumpLeavesAFileOnlyWhenItIsComplete(t *testing.T) {
	h, _, _ := newHandlers(t, &fakeRunner{}, map[string]string{"POSTGRES_PASSWORD": "secret"})
	folder := t.TempDir()
	file := filepath.Join(folder, "saved")
	var fails error = errors.New("exit status 1")
	h.Tool = func(_ context.Context, _ string, args, _ []string) (string, error) {
		if strings.Contains(strings.Join(args, " "), "secret") {
			t.Errorf("everybody on this computer can read the password in %q", args)
		}
		return "server closed the connection", errors.Join(os.WriteFile(file+".partial", []byte("half"), 0o600), fails)
	}
	if err := h.Dump([]string{"--database", "app", "--output", file}); err == nil || !strings.Contains(err.Error(), "server closed the connection") {
		t.Fatalf("a failed dump says %v", err)
	}
	if left, err := os.ReadDir(folder); err != nil || len(left) != 0 {
		t.Fatalf("a failed dump left %v, %v", left, err)
	}
	fails = nil
	if err := h.Dump([]string{"--database", "app", "--output", file}); err != nil {
		t.Fatal(err)
	}
	if err := h.Dump([]string{"--database", "app", "--output", file}); err == nil {
		t.Fatal("an earlier file was replaced")
	}
}
