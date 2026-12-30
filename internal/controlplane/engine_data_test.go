package controlplane

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestWhereAnEngineKeepsItsDataFollowsTheHomeOfTheDoor(t *testing.T) {
	home := t.TempDir()
	// Keep every class of engine storage in this temporary home, so the
	// fixture never resolves a person's engine directories on any system.
	for name, value := range map[string]string{
		"XDG_DATA_HOME":                   "",
		"XDG_CONFIG_HOME":                 filepath.Join(home, ".config"),
		"XDG_CACHE_HOME":                  filepath.Join(home, ".cache"),
		"XDG_STATE_HOME":                  filepath.Join(home, ".local", "state"),
		"APPDATA":                         filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA":                    filepath.Join(home, "AppData", "Local"),
		"VROOLI_STORAGE_ROOT":             "",
		"VROOLI_RESOURCE_STORAGE_ROOT":    "",
		"VROOLI_RESOURCE_CONFIG_ROOT":     "",
		"VROOLI_RESOURCE_DATA_ROOT":       "",
		"VROOLI_RESOURCE_CACHE_ROOT":      "",
		"VROOLI_RESOURCE_LOGS_ROOT":       "",
		"VROOLI_RESOURCE_STATE_ROOT":      "",
		"VROOLI_RESOURCE_CREDENTIAL_ROOT": "",
	} {
		t.Setenv(name, value)
	}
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
