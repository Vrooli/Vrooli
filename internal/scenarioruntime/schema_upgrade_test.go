package scenarioruntime

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"

	"github.com/vrooli/vrooli/internal/testenv"
)

// TestMain lets this package's migration tests upgrade the registries they
// make. Below the real rule is put back; who counts as installed is tested in
// internal/installed.
func TestMain(m *testing.M) {
	mayUpgradeRegistry = func(string) (bool, error) { return true, nil }
	os.Exit(m.Run())
}

func TestAProgramThatIsNotInstalledLeavesAnOlderRegistryAsItIs(t *testing.T) {
	previous := mayUpgradeRegistry
	mayUpgradeRegistry = installedWithRegistry // this test binary is not installed
	t.Cleanup(func() { mayUpgradeRegistry = previous })

	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	testenv.StampSQLiteUserVersion(t, path, SchemaVersion-1)
	for _, readOnly := range []bool{false, true} {
		if _, err := NewSQLiteStore(t.Context(), Config{DBPath: path, ReadOnly: readOnly}); !errors.Is(err, ErrRegistryOutdated) {
			t.Fatalf("open (read only %v) = %v, want ErrRegistryOutdated", readOnly, err)
		}
	}
	if !AwaitsInstall(t.Context(), path) {
		t.Fatal("an older registry that this program may not upgrade waits for the install")
	}
	db, err := sql.Open("sqlite", buildReadOnlyDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if version, err := readSchemaVersion(t.Context(), db); err != nil || version != SchemaVersion-1 {
		t.Fatalf("the registry moved to version %d, %v", version, err)
	}
}

func TestOnlyAnOlderRegistryAwaitsTheInstall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	if AwaitsInstall(t.Context(), path) {
		t.Fatal("a registry that does not exist awaits nothing")
	}
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if AwaitsInstall(t.Context(), path) {
		t.Fatal("a current registry awaits nothing")
	}
	testenv.StampSQLiteUserVersion(t, path, SchemaVersion-1)
	if AwaitsInstall(t.Context(), path) {
		t.Fatal("the installed control plane upgrades an older registry itself")
	}
}

// previousRegistry is a registry as the version before this one left it, with
// one app in it.
func previousRegistry(t *testing.T) string {
	t.Helper()
	schema, err := schemaHistoryFS.ReadFile("schema_history/v17.sql")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "runtime.db")
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{string(schema), `
INSERT INTO runtime_instances (instance_id, scenario, phase, status, generation, schema_version, started_at, updated_at)
VALUES ('one', 'notes', 'api', 'running', 1, 17, '2026-12-25T00:00:00Z', '2026-12-25T00:00:00Z')`, `PRAGMA user_version = 17`} {
		if _, err := db.ExecContext(t.Context(), statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// look reads a registry of any version: its version and its apps.
func look(t *testing.T, path string) (version, apps int) {
	t.Helper()
	db, err := sql.Open("sqlite", buildReadOnlyDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if version, err = readSchemaVersion(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM runtime_instances WHERE scenario = 'notes'`).Scan(&apps); err != nil {
		t.Fatal(err)
	}
	return version, apps
}

func copiesOf(t *testing.T, path string) []string {
	t.Helper()
	copies, err := filepath.Glob(path + copyMark + "*")
	if err != nil {
		t.Fatal(err)
	}
	return copies
}

func TestManyProgramsUpgradeARegistryOnceAndACopyStays(t *testing.T) {
	path := previousRegistry(t)
	var all sync.WaitGroup
	for range 6 {
		all.Go(func() {
			store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
			if err != nil {
				t.Error(err)
				return
			}
			defer store.Close()
			if _, err := store.ListEngineStates(t.Context()); err != nil {
				t.Errorf("the new tables are missing: %v", err)
			}
		})
	}
	all.Wait()
	if version, apps := look(t, path); version != SchemaVersion || apps != 1 {
		t.Fatalf("after the upgrade: version %d, %d apps", version, apps)
	}
	copies := copiesOf(t, path)
	if len(copies) != 1 {
		t.Fatalf("one upgrade keeps one copy, not %v", copies)
	}
	if version, apps := look(t, copies[0]); version != 17 || apps != 1 {
		t.Fatalf("the copy: version %d, %d apps, want what was there before", version, apps)
	}
	if info, err := os.Stat(copies[0]); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Fatalf("others can read the copy: %v, %v", info, err)
	}
}

func TestAnUpgradeThatIsCutOffChangesNothing(t *testing.T) {
	path := previousRegistry(t)
	whole := schemaMigrations[17]
	t.Cleanup(func() { schemaMigrations[17] = whole })
	cut := errors.New("cut off")
	schemaMigrations[17] = func(ctx context.Context, db statements) error {
		return errors.Join(whole(ctx, db), cut) // every table is there, the version is not
	}
	if _, err := NewSQLiteStore(t.Context(), Config{DBPath: path}); !errors.Is(err, cut) {
		t.Fatalf("open = %v", err)
	}
	if version, apps := look(t, path); version != 17 || apps != 1 {
		t.Fatalf("version %d, %d apps after a step that failed", version, apps)
	}
	db, err := sql.Open("sqlite", buildReadOnlyDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var added int
	if err := db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM sqlite_master WHERE name = 'runtime_engine_states'`).Scan(&added); err != nil || added != 0 {
		t.Fatalf("a part of the failed step stayed: %d, %v", added, err)
	}

	schemaMigrations[17] = whole
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
	if err != nil {
		t.Fatalf("the next try: %v", err)
	}
	_ = store.Close()
}

func TestWithoutRoomForACopyNothingIsUpgraded(t *testing.T) {
	path := previousRegistry(t)
	measure := freeSpace
	t.Cleanup(func() { freeSpace = measure })
	freeSpace = func(string) (int64, error) { return roomBesideCopy, nil }
	if _, err := NewSQLiteStore(t.Context(), Config{DBPath: path}); err == nil || !strings.Contains(err.Error(), "make room") {
		t.Fatalf("open = %v, want to hear that the disk is full", err)
	}
	if version, _ := look(t, path); version != 17 {
		t.Fatalf("version %d without a copy", version)
	}
}

func TestTheTwoNewestCopiesStay(t *testing.T) {
	path := previousRegistry(t)
	other := path + ".v2-backup-20260509T204108Z" // somebody made it by hand
	for _, name := range []string{path + copyMark + "20260101T000000Z-v15", path + copyMark + "20260201T000000Z-v16", other} {
		if err := os.WriteFile(name, nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	_ = store.Close()
	copies := copiesOf(t, path)
	if len(copies) != keptCopies || !strings.HasSuffix(copies[0], "-v16") || !strings.HasSuffix(copies[1], "-v17") {
		t.Fatalf("copies = %v", copies)
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatalf("a file this program did not make is gone: %v", err)
	}
}

func TestATestCannotWriteToThePersonsRegistry(t *testing.T) {
	account, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := repocontract.RuntimeHomeEntryPath(account.HomeDir, repocontract.HomeKeyRuntimeDB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Skip("nobody uses Vrooli on this computer")
	}
	// Only the question is asked here: the registry itself is never opened.
	link := filepath.Join(t.TempDir(), "runtime.db")
	if err := os.Symlink(theirs, link); err != nil {
		t.Skipf("this computer makes no links: %v", err)
	}
	if !isPersonsRegistry(theirs) || !isPersonsRegistry(link) {
		t.Fatal("the person's registry is not recognised")
	}
	if isPersonsRegistry(filepath.Join(t.TempDir(), "runtime.db")) {
		t.Fatal("a registry of a test counts as the person's")
	}
}

// A restored v17 registry may already contain the additive v18 tables.
// Preserve any scheduler state in them, including across a retry and rollback.
func TestUpgradePreservesJobsAlreadyInVersion17(t *testing.T) {
	path := previousRegistry(t)
	db, err := sql.Open("sqlite", buildDSN(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), houseSchemaSQL+`
INSERT INTO runtime_job_runs(run_id, job_id, app, due_at, started_at, outcome)
VALUES ('one', 'daily', 'notes', '2026-12-25T02:00:00Z', '2026-12-25T02:00:04Z', 'done')`); err != nil {
		_ = db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	check := func(path string, wantVersion int) {
		t.Helper()
		if version, apps := look(t, path); version != wantVersion || apps != 1 {
			t.Fatalf("got version %d, apps %d, want version %d and one app", version, apps, wantVersion)
		}
		db, err := sql.Open("sqlite", buildReadOnlyDSN(path))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var count int
		if err := db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM runtime_job_runs WHERE job_id = 'daily' AND outcome = 'done'").Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected one retained job result, got %d: %v", count, err)
		}
	}
	check(path, 17)
	for range 2 {
		store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		check(path, SchemaVersion)
	}
	copies := copiesOf(t, path)
	if len(copies) != 1 {
		t.Fatalf("expected one backup, got %v", copies)
	}
	check(copies[0], 17)
	back, err := findWayBack(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := back.Take(t.Context()); err != nil {
		t.Fatal(err)
	}
	check(path, 17)
}
