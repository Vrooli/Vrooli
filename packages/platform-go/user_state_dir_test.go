package platform

import (
	"path/filepath"
	"testing"
)

func TestResolveUserStateDirUsesXDGThenHomeFallback(t *testing.T) {
	lookup := func(key string) string {
		if key == "XDG_STATE_HOME" {
			return "/xdg/state"
		}
		return ""
	}
	if got, want := ResolveUserStateDir("linux", "/home/u", lookup, "vrooli-bridge-agent"), filepath.Join("/xdg/state", "vrooli-bridge-agent"); got != want {
		t.Fatalf("xdg state dir = %q, want %q", got, want)
	}
	if got, want := ResolveUserStateDir("darwin", "/Users/u", func(string) string { return "" }, "vrooli-bridge-agent"), filepath.Join("/Users/u", ".local", "state", "vrooli-bridge-agent"); got != want {
		t.Fatalf("home fallback state dir = %q, want %q", got, want)
	}
}

func TestResolveUserStateDirWindowsUsesLocalAppData(t *testing.T) {
	lookup := func(key string) string {
		if key == "LOCALAPPDATA" {
			return `C:\Users\u\AppData\Local`
		}
		return ""
	}
	got := ResolveUserStateDir("windows", `C:\Users\u`, lookup, "Vrooli", "Bridge", "agent")
	if filepath.Base(got) != "agent" || filepath.Base(filepath.Dir(got)) != "Bridge" {
		t.Fatalf("windows state dir = %q", got)
	}
}
