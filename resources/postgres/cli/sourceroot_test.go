package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/vrooli/vrooli/resources/postgres/cli/internal/content"

	repocontract "github.com/vrooli/repo-contract-go"
)

// Called from any folder, the program uses the psql of the installation, not
// one that happens to be on PATH.
func TestRunByHandOutsideTheVrooliFolderFindsItsOwnPSQL(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-ins are Unix executables")
	}
	repo, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	home, somebody := t.TempDir(), t.TempDir()
	executable := func(path string) string {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	bin := filepath.Join(home, ".vrooli", "artifacts", "postgres", "16", "bin")
	own := executable(filepath.Join(bin, "psql"))
	executable(filepath.Join(bin, "postgres"))
	executable(filepath.Join(somebody, "psql"))
	if err := os.WriteFile(repocontract.SourceRootPointerPath(home), []byte(repo+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("PATH", somebody)
	for _, key := range []string{sourceRootEnv, repoRootEnv, "RESOURCE_ARTIFACT_DIR", "POSTGRES_PSQL"} {
		t.Setenv(key, "")
	}
	t.Chdir(somebody)

	findSourceRoot()
	found, err := content.LookupPSQL()
	if err != nil || found != own {
		t.Fatalf("psql = %q, %v", found, err)
	}
}
