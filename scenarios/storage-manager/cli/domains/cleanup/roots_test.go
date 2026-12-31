package cleanup

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
)

func TestRootsUseGovernedHostSettings(t *testing.T) {
	root := t.TempDir()
	t.Setenv("VROOLI_ROOT", root)
	t.Setenv("VROOLI_HOME", filepath.Join(root, "custom"))
	t.Setenv("GOCACHE", "")
	t.Setenv("GOENV", filepath.Join(root, "env"))
	for _, name := range []string{".vrooli", "custom", "configured cache", "$GOCACHE"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)
	cache := filepath.Join(root, "configured cache")
	if err := os.WriteFile(os.Getenv("GOENV"), []byte("GOCACHE="+cache+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".vrooli", "repo-contract.json"), []byte(`{"storage":{"roots":[{"root":"$GOCACHE"},{"root":"$VROOLI_HOME"}]}}`), 0600); err != nil {
		t.Fatal(err)
	}
	var ctx cliapp.OperationContext
	rows, err := new(handlers).rootsCall(ctx)
	if err != nil || len(rows) != 2 || rows[0].ResolvedRoot != cache || !rows[0].Present || rows[1].ResolvedRoot != os.Getenv("VROOLI_HOME") || !rows[1].Present {
		t.Fatalf("settings ignored: %+v %v", rows, err)
	}
	t.Setenv("GOCACHE", "off")
	rows, err = new(handlers).rootsCall(ctx)
	if err != nil || len(rows) != 2 || rows[0].Present {
		t.Fatalf("literal directory mistaken for disabled cache: %+v %v", rows, err)
	}
}
