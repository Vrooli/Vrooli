package validation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corestorage "github.com/vrooli/api-core/storage"
)

func TestSQLiteMaintenancePolicies(t *testing.T) {
	root := t.TempDir()
	writeSQLitePolicyFixture(t, root, "scenarios/example/api/maintenance.go", "package main")
	const db = `{"rung":"owned","kind":"file","format":"sqlite","class":"data","subpath":"new.db"`
	cases := []struct {
		name  string
		entry string
		code  string
	}{
		{"new database", db + `}`, sqliteMaintenanceRequired},
		{"database without format", strings.Replace(db, `"format":"sqlite",`, "", 1) + `}`, sqliteMaintenanceRequired},
		{"sidecar skips", strings.Replace(db, "new.db", "new.db-wal", 1) + `}`, ""},
		{"platform main with sidecar branch", strings.Replace(db, `"subpath":"new.db"`, `"path":{"linux":"main","macos":"new.db-wal"}`, 1) + `}`, sqliteMaintenanceRequired},
		{"incremental", db + `,"sqlite_maintenance":{"mode":"incremental","owner":"scenarios/example/api/maintenance.go","rationale":"Owners reclaim stale pages each cycle"}}`, ""},
		{"incremental without owner", db + `,"sqlite_maintenance":{"mode":"incremental","rationale":"Owners reclaim stale pages each cycle"}}`, sqliteMaintenanceInvalid},
		{"incremental without owner file", db + `,"sqlite_maintenance":{"mode":"incremental","owner":"scenarios/example/api/missing.go","rationale":"Scheduled maintenance"}}`, sqliteMaintenanceInvalid},
		{"incremental owner points outside repository", db + `,"sqlite_maintenance":{"mode":"incremental","owner":"../fixture.go","rationale":"Scheduled maintenance"}}`, sqliteMaintenanceInvalid},
		{"reuse with byte budget", db + `,"budget":{"max_bytes":"2GiB"},"sqlite_maintenance":{"mode":"reuse","rationale":"Bounded retained pages serve the next import"}}`, ""},
		{"reuse with age only", db + `,"budget":{"max_age":"7d"},"sqlite_maintenance":{"mode":"reuse","rationale":"Working set reuses pages"}}`, sqliteMaintenanceInvalid},
		{"reuse with a zero byte ceiling", db + `,"budget":{"max_bytes":"0B"},"sqlite_maintenance":{"mode":"reuse","rationale":"Working set reuses pages"}}`, sqliteMaintenanceInvalid},
		{"external read-only", db + `,"sqlite_maintenance":{"mode":"external","rationale":"Opened read-only by the archive reader"}}`, ""},
		{"upstream with no policy", strings.Replace(db, "owned", "pinned", 1) + `}`, ""},
		{"blank rationale", db + `,"sqlite_maintenance":{"mode":"external","rationale":"  "}}`, sqliteMaintenanceInvalid},
		{"unknown mode", db + `,"sqlite_maintenance":{"mode":"full","rationale":"unknown mode"}}`, sqliteMaintenanceInvalid},
		{"unknown property", db + `,"sqlite_maintenance":{"mode":"external","rationale":"read-only","checkpoint":"automatic"}}`, sqliteMaintenanceInvalid},
		{"wrong policy type", db + `,"sqlite_maintenance":"incremental"}`, sqliteMaintenanceInvalid},
		{"wrong budget type", db + `,"budget":7}`, sqliteMaintenanceInvalid},
		{"policy on sidecar", strings.Replace(db, "new.db", "new.db-shm", 1) + `,"sqlite_maintenance":{"mode":"external","rationale":"read-only"}}`, sqliteMaintenanceInvalid},
		{"policy on JSON", strings.ReplaceAll(strings.ReplaceAll(db, "sqlite", "json"), "new.db", "new.json") + `,"sqlite_maintenance":{"mode":"external","rationale":"read-only"}}`, sqliteMaintenanceInvalid},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			const manifest = "scenarios/example/.vrooli/service.json"
			writeSQLitePolicyFixture(t, root, manifest, `{"name":"example","storage":{"entries":{"db":`+tc.entry+`}}}`)
			findings := runSQLitePolicyAnalyzer(t, root, manifest)
			if tc.code == "" {
				if len(findings) != 0 {
					t.Fatalf("findings = %+v, want none", findings)
				}
				return
			}
			if len(findings) != 1 || findings[0].Code != tc.code || findings[0].Severity != SeverityError || findings[0].Location != manifest {
				t.Fatalf("findings = %+v, want error %s on %s", findings, tc.code, manifest)
			}
		})
	}
}

func TestSQLiteMaintenanceLegacyRatchet(t *testing.T) {
	root := t.TempDir()
	const manifest = "scenarios/device-studio/.vrooli/service.json"
	const fixture = `{"name":"device-studio","storage":{"entries":{"database":{
		"rung":"owned","kind":"file","class":"data","subpath":"device-studio.db",
		"format":"sqlite","regenerable":false,"rationale":"Edited description",
		"budget":{"max_bytes":"1GiB","rationale":"Edited budget rationale"}
	}}}}`
	writeSQLitePolicyFixture(t, root, manifest, fixture)
	findings := runSQLitePolicyAnalyzer(t, root, manifest)
	if len(findings) != 1 || findings[0].Code != sqliteMaintenanceLegacy || findings[0].Severity != SeverityWarning {
		t.Fatalf("legacy findings = %+v, want %s warning", findings, sqliteMaintenanceLegacy)
	}
	writeSQLitePolicyFixture(t, root, manifest, strings.Replace(fixture, `"device-studio.db"`, `"replacement.db"`, 1))
	findings = runSQLitePolicyAnalyzer(t, root, manifest)
	if len(findings) != 1 || findings[0].Code != sqliteMaintenanceRequired || findings[0].Severity != SeverityError {
		t.Fatalf("changed findings = %+v, want %s error", findings, sqliteMaintenanceRequired)
	}
}

func writeSQLitePolicyFixture(t *testing.T, root, relative, contents string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(relative))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func runSQLitePolicyAnalyzer(t *testing.T, root, manifest string) []Finding {
	t.Helper()
	ac := AnalyzerContext{RepoRoot: root, Owner: &corestorage.OwnerManifest{
		ManifestPath: filepath.Join(root, filepath.FromSlash(manifest)), StorageDeclared: true,
	}}
	findings, err := (sqliteMaintenance{}).Analyze(context.Background(), ac)
	if err != nil {
		t.Fatal(err)
	}
	return findings
}

func TestSQLiteMaintenanceOpenersRequireMatchingMainEntry(t *testing.T) {
	root := t.TempDir()
	const source = `package main
import (
  "context"
  sqlpkg "database/sql"
  db "github.com/vrooli/api-core/database"
  storage "github.com/vrooli/api-core/storage"
)
const owner = "new-owner"
func open() {
  db.Open(context.Background(), db.Config{Driver: db.DriverSQLite, Scenario: owner})
  storage.SQLiteDSN(storage.SQLiteConfig{Scenario: owner, Filename: "index.sqlite", Class: storage.ClassCache})
  sqlpkg.Open("sqlite", "file:owner.sqlite?mode=ro")
  sqlpkg.Open("sqlite", "file::memory:?cache=shared")
}`
	const name = "new-owner"
	scenarioDir := filepath.Join(root, "scenarios", name)
	writeSQLitePolicyFixture(t, root, "scenarios/new-owner/api/main.go", source)
	ac := AnalyzerContext{
		RepoRoot: root, Scenario: name, ScenarioDir: scenarioDir,
		APIDir: filepath.Join(scenarioDir, "api"), Language: "go",
		Owner: &corestorage.OwnerManifest{StorageEntries: []corestorage.StorageEntry{
			{Kind: "dir", Class: corestorage.ClassData},
			{Kind: "file", Format: "sqlite", Class: corestorage.ClassData, Subpath: "index.sqlite"},
		}},
	}
	findings, err := (sqliteMaintenanceOpeners{}).Analyze(context.Background(), ac)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || !strings.Contains(findings[0].Message, "data/new-owner.db") || !strings.Contains(findings[1].Message, "cache/index.sqlite") {
		t.Fatalf("findings = %+v, want both distinct writable main files", findings)
	}
	for _, finding := range findings {
		if finding.Code != sqliteMaintenanceRequired || finding.Severity != SeverityError {
			t.Fatalf("finding = %+v, want SQLite maintenance gate error", finding)
		}
	}
	ac.Owner.StorageEntries = append(ac.Owner.StorageEntries,
		corestorage.StorageEntry{Kind: "file", Format: "sqlite", Class: corestorage.ClassData, Subpath: "new-owner.db"},
		corestorage.StorageEntry{Kind: "file", Format: "sqlite", Class: corestorage.ClassCache, Subpath: "index.sqlite"},
	)
	findings, err = (sqliteMaintenanceOpeners{}).Analyze(context.Background(), ac)
	if err != nil || len(findings) != 0 {
		t.Fatalf("findings = %+v, err = %v, want declared main files accepted", findings, err)
	}
}

func TestSQLiteMaintenanceLegacyOpenerOnlyExemptsOriginalFile(t *testing.T) {
	root := t.TempDir()
	scenarioDir := filepath.Join(root, "scenarios", "agent-inbox")
	writeSQLitePolicyFixture(t, root, "scenarios/agent-inbox/api/main.go", `package main
import ("context"; "github.com/vrooli/api-core/database"; "github.com/vrooli/api-core/storage")
func open() {
  database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, Scenario: "agent-inbox"})
  storage.SQLiteDSN(storage.SQLiteConfig{Scenario: "agent-inbox", Filename: "new.db"})
}`)
	ac := AnalyzerContext{RepoRoot: root, Scenario: "agent-inbox", ScenarioDir: scenarioDir, APIDir: filepath.Join(scenarioDir, "api"), Language: "go"}
	findings, err := (sqliteMaintenanceOpeners{}).Analyze(context.Background(), ac)
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 2 || findings[0].Code != sqliteMaintenanceLegacy || findings[1].Code != sqliteMaintenanceRequired {
		t.Fatalf("findings = %+v, want legacy warning and changed-file error", findings)
	}
}
