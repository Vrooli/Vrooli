package engine_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"data-backup-manager/internal/engine"

	"github.com/vrooli/cli-core/cliutil"
)

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
}

// Backups go on with an old program, so somebody has to be told when it stays
// old. A rebuild that would change nothing is not worth telling.
func TestAnOldBackupProgramIsNoticed(t *testing.T) {
	bin, module := t.TempDir(), filepath.Join(t.TempDir(), "kopia", "cli")
	source, test := filepath.Join(module, "main.go"), filepath.Join(module, "main_test.go")
	write(t, source, "package main", 0o600)
	write(t, test, "package main", 0o600)
	binary := filepath.Join(bin, cliutil.InstalledExecutableName("resource-kopia"))
	write(t, binary, "installed", 0o700)
	t.Setenv("PATH", bin)

	find := func(want string) {
		t.Helper()
		got, err := engine.FindOutdated()
		if err != nil {
			t.Fatal(err)
		}
		if got == nil && want != "" || got != nil && (got.File != want || got.Changed.IsZero()) {
			t.Fatalf("found %+v, want %q", got, want)
		}
	}
	find("") // no record of how it was built

	meta, err := json.Marshal(map[string]string{"module_path": module})
	if err != nil {
		t.Fatal(err)
	}
	write(t, binary+".build.meta", string(meta), 0o600)
	manifest, err := cliutil.ComputeFreshnessManifest(cliutil.FreshnessSpec{
		SourceRoot: module, ContextRoot: filepath.Dir(module), Inputs: []string{"cli/**"},
	}, "cli", nil, time.Now().UnixNano())
	if err != nil {
		t.Fatal(err)
	}
	if err := cliutil.WriteFreshnessManifest(cliutil.FreshnessManifestPath(binary), manifest); err != nil {
		t.Fatal(err)
	}
	find("")
	write(t, test, "package main // changed", 0o600)
	find("")
	write(t, source, "package main // changed", 0o600)
	find("main.go")
	if err := os.RemoveAll(module); err != nil { // an installation without its source
		t.Fatal(err)
	}
	find("")
}
