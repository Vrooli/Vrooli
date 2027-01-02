package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWhatThisVeryProgramHasToCarryOut(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "vrooli")
	if err := os.Symlink(self, link); err != nil {
		t.Skip(err)
	}
	other := filepath.Join(t.TempDir(), "vrooli")
	if err := os.WriteFile(other, nil, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		args []string
		want bool
	}{
		"installs itself":              {[]string{"runtime", "update", "rebaseline", self}, true},
		"installs itself, with reason": {[]string{"runtime", "update", "rebaseline", self, "--force", "--reason=x"}, true},
		"installs itself by a link":    {[]string{"runtime", "update", "rebaseline", link}, true},
		"installs another program":     {[]string{"runtime", "update", "rebaseline", other}, false},
		"installs one that is gone":    {[]string{"runtime", "update", "rebaseline", other + "x"}, false},
		"installs nothing":             {[]string{"runtime", "update", "rebaseline"}, false},
		"another update":               {[]string{"runtime", "update", "apply", self}, false},
		"the way back":                 {[]string{"runtime", "update", "go-back", "--yes"}, true},
		"moves the settings":           {[]string{"scenario", "mode", "--move-over", "--plan", "x"}, true},
		"moves them back":              {[]string{"scenario", "mode", "--move-over", "--undo"}, true},
		"one app's mode":               {[]string{"scenario", "mode", "notes", "always_on"}, false},
		"nothing":                      {nil, false},
	} {
		if got := leadsItself(tc.args); got != tc.want {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}
