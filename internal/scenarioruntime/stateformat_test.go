package scenarioruntime

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/internal/stateformat"
	"github.com/vrooli/vrooli/internal/testenv"
)

func TestStateFormatDescribesTheCurrentSchema(t *testing.T) {
	store := StateFormat()
	if store.Name != "runtime-registry" {
		t.Fatalf("store name = %q", store.Name)
	}
	if store.Write != stateformat.Version(SchemaVersion) {
		t.Fatalf("write = %d, want %d", store.Write, SchemaVersion)
	}
	if _, ok := store.Schemas[store.Write]; !ok {
		t.Fatalf("schemas has no digest for the write version %d", store.Write)
	}
	if err := stateformat.SortStores([]stateformat.Store{store}); err != nil {
		t.Fatalf("state format is invalid: %v", err)
	}
}

// TestSchemaHistoryIsMinimalAndCurrent enforces the greenfield rule: a store
// keeps the format it writes and at most the one it migrates from. A third
// snapshot means a dead branch is being carried.
func TestSchemaHistoryIsMinimalAndCurrent(t *testing.T) {
	digests := registrySchemaDigests()
	if _, ok := digests[SchemaVersion]; !ok {
		t.Fatalf("schema history has no v%d snapshot", SchemaVersion)
	}
	for version := range digests {
		if version != SchemaVersion && version != SchemaVersion-1 {
			t.Fatalf("schema history contains v%d; keep only v%d and v%d", version, SchemaVersion-1, SchemaVersion)
		}
	}
	if got, wantDigest := digests[SchemaVersion], liveSchemaDigest(); got != wantDigest {
		t.Fatalf("v%d snapshot digest = %s, live schema digest = %s; regenerate the snapshot", SchemaVersion, got, wantDigest)
	}
}

// TestNoOlderProgramIsPromisedToReadThisFormat uses the real reader: a claim
// that it could go on after an upgrade would let an ordinary install keep the
// old program as its way back, and then no command would work.
func TestNoOlderProgramIsPromisedToReadThisFormat(t *testing.T) {
	path := filepath.Join(t.TempDir(), "runtime.db")
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	testenv.StampSQLiteUserVersion(t, path, SchemaVersion+1)
	for _, readOnly := range []bool{false, true} {
		var newer *SchemaCompatibilityError
		if _, err := NewSQLiteStore(t.Context(), Config{DBPath: path, ReadOnly: readOnly}); !errors.As(err, &newer) {
			t.Fatalf("a program reads a newer registry (read only %v): %v. Then the claim can be earned again", readOnly, err)
		}
	}
	if claim := StateFormat().AdditiveFrom; claim != 0 {
		t.Fatalf("additive_from = %d, and no older program reads this format", claim)
	}
}

// TestUpdateSchemaHistorySnapshot regenerates the write version's frozen
// snapshot. Run it only when SchemaVersion changes:
//
//	UPDATE_SCHEMA_HISTORY=1 go test ./internal/scenarioruntime -run TestUpdateSchemaHistorySnapshot
func TestUpdateSchemaHistorySnapshot(t *testing.T) {
	if os.Getenv("UPDATE_SCHEMA_HISTORY") == "" {
		t.Skip("set UPDATE_SCHEMA_HISTORY=1 to rewrite the current schema snapshot")
	}
	dir := "schema_history"
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		version, err := parseSchemaSnapshotName(entry.Name())
		if err != nil {
			t.Fatal(err)
		}
		if version != SchemaVersion && version != SchemaVersion-1 {
			t.Fatalf("refusing to rewrite: %s is neither the current nor the previous format", entry.Name())
		}
		if version >= SchemaVersion {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	content := canonicalDDL(schemaSQL) + "\n"
	if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("v%d.sql", SchemaVersion)), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCanonicalDDLIsLayoutInsensitive(t *testing.T) {
	a := canonicalDDL("CREATE TABLE t (\n  id TEXT\n);\n")
	b := canonicalDDL("CREATE   TABLE t ( id TEXT );")
	if a != b {
		t.Fatalf("canonical DDL depends on layout:\n%s\n%s", a, b)
	}
	if canonicalDDL("CREATE TABLE t (id TEXT);") == canonicalDDL("CREATE TABLE t (id INTEGER);") {
		t.Fatal("canonical DDL ignored a declaration change")
	}
}

func TestSchemaSnapshotNamesAreParsed(t *testing.T) {
	if version, err := parseSchemaSnapshotName("v17.sql"); err != nil || version != 17 {
		t.Fatalf("v17.sql: version=%d err=%v", version, err)
	}
	for _, bad := range []string{"17.sql", "vx.sql", "v0.sql", "v17.txt"} {
		if _, err := parseSchemaSnapshotName(bad); err == nil {
			t.Fatalf("%q must be rejected", bad)
		}
	}
}

func TestDigestSchemaTextIgnoresLayout(t *testing.T) {
	first := sha256.Sum256([]byte(canonicalDDL("a  b")))
	second := sha256.Sum256([]byte(canonicalDDL("a b")))
	if hex.EncodeToString(first[:]) != hex.EncodeToString(second[:]) || digestSchemaText("a  b") != digestSchemaText("a\tb") {
		t.Fatal("schema digest depends on layout")
	}
	_ = strings.TrimSpace
}
