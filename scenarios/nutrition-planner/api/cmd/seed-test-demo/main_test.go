package main

import (
	"path/filepath"
	"testing"
)

func TestValidateTestDatabasePathRequiresIsolatedLease(t *testing.T) {
	root := t.TempDir()
	database := filepath.Join(root, "fixture.sqlite")
	t.Setenv("TEST_GENIE_SEEDS", "1")
	t.Setenv("VROOLI_STORAGE_ROOT", root)
	t.Setenv("PLAYBOOKS_SQLITE_PATH", database)

	if err := validateTestDatabasePath(database); err != nil {
		t.Fatalf("validate leased test database: %v", err)
	}

	t.Setenv("TEST_GENIE_SEEDS", "0")
	if err := validateTestDatabasePath(database); err == nil {
		t.Fatal("fixture seeder accepted a non-Test Genie invocation")
	}
	t.Setenv("TEST_GENIE_SEEDS", "1")

	outside := filepath.Join(t.TempDir(), "personal.sqlite")
	t.Setenv("PLAYBOOKS_SQLITE_PATH", outside)
	if err := validateTestDatabasePath(outside); err == nil {
		t.Fatal("fixture seeder accepted a database outside the Test Genie storage root")
	}

	other := filepath.Join(root, "other.sqlite")
	t.Setenv("PLAYBOOKS_SQLITE_PATH", database)
	if err := validateTestDatabasePath(other); err == nil {
		t.Fatal("fixture seeder accepted a database different from the active lease")
	}
}
