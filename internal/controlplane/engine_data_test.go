package controlplane

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWhereAnEngineKeepsItsDataFollowsTheHomeOfTheDoor(t *testing.T) {
	for _, name := range []string{"XDG_DATA_HOME", "VROOLI_STORAGE_ROOT", "VROOLI_RESOURCE_STORAGE_ROOT"} {
		t.Setenv(name, "")
	}
	home := t.TempDir()
	first, err := Open(t.TempDir(), home).EngineData("records")
	if err != nil {
		t.Fatal(err)
	}
	other, err := Open(t.TempDir(), home).EngineData("search")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(first, home+string(filepath.Separator)) || first == other {
		t.Errorf("%s and %s for the home %s", first, other, home)
	}
	if _, err := Open(t.TempDir(), home).EngineData("../outside"); err == nil {
		t.Error("a name leads out of the folder")
	}
}
