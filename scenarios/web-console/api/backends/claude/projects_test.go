package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestProjectKeyMatchesNativeClaudePaths(t *testing.T) {
	// Observed with Claude Code 2.1.321, including the signed hash and
	// surrogate pair in a path exceeding the directory-name cutoff.
	for path, want := range map[string]string{
		"/tmp/tmps6qs6xbm/repo.name_1 (test) α":               "-tmp-tmps6qs6xbm-repo-name-1--test---",
		"/tmp/tmpefo7o7ew/dir.A_🚀" + strings.Repeat("z", 206): "-tmp-tmpefo7o7ew-dir-A---" + strings.Repeat("z", 175) + "-o1n936",
		`C:\Users\Ada Lovelace\work.v2`:                       "C--Users-Ada-Lovelace-work-v2",
	} {
		if got := ProjectKey(path); got != want {
			t.Errorf("key %q, want %q", got, want)
		}
	}
}

func TestProjectsRootScopesCustomProfileToActiveHome(t *testing.T) {
	home := t.TempDir()
	other := t.TempDir()
	profile := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", profile)
	if got := ProjectsRoot(home); got != filepath.Join(profile, "projects") {
		t.Fatal(got)
	}
	if got := ProjectsRoot(other); got != filepath.Join(other, ".claude", "projects") {
		t.Fatal(got)
	}
}
