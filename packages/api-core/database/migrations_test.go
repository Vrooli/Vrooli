package database

import (
	"context"
	"database/sql"
	"io/fs"
	"testing"
	"testing/fstest"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"
)

type testMigrationProvider struct {
	domain string
	mode   MigrationMode
	files  fstest.MapFS
}

func (p testMigrationProvider) DomainID() string             { return p.domain }
func (p testMigrationProvider) MigrationMode() MigrationMode { return p.mode }
func (p testMigrationProvider) Migrations() fs.FS            { return p.files }

func migrationFixture() testMigrationProvider {
	return testMigrationProvider{
		domain: "accounts",
		mode:   MigrationModeVersioned,
		files: fstest.MapFS{
			"20261209010101_add_accounts.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE accounts (id INTEGER PRIMARY KEY);\n")},
		},
	}
}

func TestDescribeMigrationsBindsExplicitNoDataChangeMode(t *testing.T) {
	identity, err := DescribeMigrations(testMigrationProvider{
		domain: "accounts", mode: MigrationModeNoDataChange, files: fstest.MapFS{},
	})
	if err != nil {
		t.Fatal(err)
	}
	if identity.Mode != MigrationModeNoDataChange || identity.TargetVersion != 0 || len(identity.Versions) != 0 || identity.SetDigest == "" {
		t.Fatalf("no-data-change identity = %+v", identity)
	}
	if _, err := DescribeMigrations(testMigrationProvider{
		domain: "accounts", mode: MigrationModeNoDataChange, files: migrationFixture().files,
	}); err == nil {
		t.Fatal("no-data-change mode accepted migration files")
	}
}

func TestDescribeMigrationsBindsOrderedFileNamesAndContents(t *testing.T) {
	provider := migrationFixture()
	first, err := DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	second, err := DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	if first.SetDigest == "" || first.SetDigest != second.SetDigest || first.TargetVersion != 20261209010101 || first.VersionTable != "schema_migrations_accounts" {
		t.Fatalf("unstable or incomplete migration identity: %+v / %+v", first, second)
	}
	provider.files["20261209010101_add_accounts.sql"].Data = []byte("-- +goose Up\nCREATE TABLE accounts (id TEXT PRIMARY KEY);\n")
	changed, err := DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	if changed.SetDigest == first.SetDigest {
		t.Fatal("migration content change did not change the set digest")
	}
}

func TestDescribeMigrationsRejectsAmbiguousDomainAndVersion(t *testing.T) {
	for _, tc := range []struct {
		name     string
		provider testMigrationProvider
	}{
		{name: "domain", provider: testMigrationProvider{domain: "accounts-prod", mode: MigrationModeVersioned, files: migrationFixture().files}},
		{name: "filename", provider: testMigrationProvider{domain: "accounts", mode: MigrationModeVersioned, files: fstest.MapFS{
			"1_first.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 1;\n")},
		}}},
		{name: "down migration", provider: testMigrationProvider{domain: "accounts", mode: MigrationModeVersioned, files: fstest.MapFS{
			"20261209010101_first.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 1;\n-- +goose Down\nSELECT 2;\n")},
		}}},
		{name: "non-transactional migration", provider: testMigrationProvider{domain: "accounts", mode: MigrationModeVersioned, files: fstest.MapFS{
			"20261209010101_first.sql": &fstest.MapFile{Data: []byte("-- +goose NO TRANSACTION\n-- +goose Up\nSELECT 1;\n")},
		}}},
		{name: "duplicate version", provider: testMigrationProvider{domain: "accounts", mode: MigrationModeVersioned, files: fstest.MapFS{
			"20261209010101_first.sql":  &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 1;\n")},
			"20261209010101_second.sql": &fstest.MapFile{Data: []byte("-- +goose Up\nSELECT 2;\n")},
		}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := DescribeMigrations(tc.provider); err == nil {
				t.Fatal("DescribeMigrations() succeeded for ambiguous input")
			}
		})
	}
}

func TestObserveMigrationsRejectsEditedAppliedMigration(t *testing.T) {
	db := openMigrationSQLite(t)
	seedMigrationBaseline(t, db)
	provider := migrationFixture()
	identity, err := DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyMigrations(context.Background(), db, goose.DialectSQLite3, provider, identity.SetDigest, 0); err != nil {
		t.Fatal(err)
	}
	provider.files["20261209010101_add_accounts.sql"].Data = []byte("-- +goose Up\nCREATE TABLE accounts (id TEXT PRIMARY KEY);\n")
	provider.files["20261209020202_add_account_status.sql"] = &fstest.MapFile{Data: []byte("-- +goose Up\nALTER TABLE accounts ADD COLUMN status TEXT;\n")}
	if _, err := ObserveMigrations(context.Background(), db, provider); err == nil {
		t.Fatal("ObserveMigrations() accepted changed content for an applied version")
	}
	var applied int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations_accounts WHERE version_id = 20261209020202 AND is_applied = 1`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 0 {
		t.Fatal("edited history observation unexpectedly applied the new migration")
	}
}

func TestApplyMigrationsCommitsVersionAndContentLineageAtomically(t *testing.T) {
	db := openMigrationSQLite(t)
	seedMigrationBaseline(t, db)
	if _, err := db.Exec(`CREATE TABLE schema_migration_lineage_accounts (version_id BIGINT PRIMARY KEY, migration_digest VARCHAR(80) NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TRIGGER reject_lineage BEFORE INSERT ON schema_migration_lineage_accounts BEGIN SELECT RAISE(ABORT, 'lineage write rejected'); END`); err != nil {
		t.Fatal(err)
	}
	provider := migrationFixture()
	identity, err := DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyMigrations(context.Background(), db, goose.DialectSQLite3, provider, identity.SetDigest, 0); err == nil {
		t.Fatal("ApplyMigrations() succeeded despite rejected content-lineage write")
	}
	var exists int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='accounts'`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists != 0 {
		t.Fatal("migration DDL committed without its content lineage")
	}
	var applied int
	if err := db.QueryRow(`SELECT count(*) FROM schema_migrations_accounts WHERE version_id = 20261209010101 AND is_applied = 1`).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 0 {
		t.Fatal("migration version committed without its content lineage")
	}
}

func TestObserveMigrationsDoesNotCreateUnknownBaseline(t *testing.T) {
	db := openMigrationSQLite(t)
	_, err := ObserveMigrations(context.Background(), db, migrationFixture())
	if err == nil {
		t.Fatal("ObserveMigrations() accepted a database with no migration baseline")
	}
	var exists int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations_accounts'`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists != 0 {
		t.Fatal("read-only observation created a migration table")
	}
}

func TestObserveMigrationsKeepsNoDataChangeCompatibilityUnproven(t *testing.T) {
	db := openMigrationSQLite(t)
	provider := testMigrationProvider{domain: "accounts", mode: MigrationModeNoDataChange, files: fstest.MapFS{}}
	if _, err := ObserveMigrations(context.Background(), db, provider); err == nil {
		t.Fatal("migration observation claimed compatibility for a no-data-change declaration")
	}
	var exists int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='schema_migrations_accounts'`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists != 0 {
		t.Fatal("no-data-change observation created a migration table")
	}
}

func TestApplyMigrationsRequiresReviewedIdentityAndPredecessor(t *testing.T) {
	db := openMigrationSQLite(t)
	seedMigrationBaseline(t, db)
	provider := migrationFixture()
	identity, err := DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ApplyMigrations(context.Background(), db, goose.DialectSQLite3, provider, "sha256:stale", 0); err == nil {
		t.Fatal("ApplyMigrations() accepted a stale migration-set identity")
	}
	if _, err := ApplyMigrations(context.Background(), db, goose.DialectSQLite3, provider, identity.SetDigest, 1); err == nil {
		t.Fatal("ApplyMigrations() accepted a stale predecessor version")
	}
	var count int
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='accounts'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatal("stale migration review changed the database")
	}
	result, err := ApplyMigrations(context.Background(), db, goose.DialectSQLite3, provider, identity.SetDigest, 0)
	if err != nil {
		t.Fatal(err)
	}
	if result.CurrentVersion != identity.TargetVersion || result.Pending || len(result.AppliedVersions) != 1 || len(result.AppliedMigrations) != 1 || result.AppliedMigrations[0].Digest != identity.Files[0].Digest || len(result.PendingVersions) != 0 {
		t.Fatalf("applied migration state = %+v", result)
	}
	if _, err := ApplyMigrations(context.Background(), db, goose.DialectSQLite3, provider, identity.SetDigest, 0); err == nil {
		t.Fatal("ApplyMigrations() accepted a replay against a changed predecessor")
	}
	if err := db.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type='table' AND name='accounts'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("migration did not create its domain table exactly once")
	}
}

func openMigrationSQLite(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Ping(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func seedMigrationBaseline(t *testing.T, db *sql.DB) {
	t.Helper()
	_, err := db.Exec(`CREATE TABLE schema_migrations_accounts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied BOOLEAN NOT NULL,
		tstamp TIMESTAMP DEFAULT CURRENT_TIMESTAMP
	)`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO schema_migrations_accounts(version_id, is_applied) VALUES (0, 1)`); err != nil {
		t.Fatal(err)
	}
}
