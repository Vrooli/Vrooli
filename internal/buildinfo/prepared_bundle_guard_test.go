package buildinfo

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPreparedBundleIntentBoundedRoundTrip(t *testing.T) {
	home := t.TempDir()
	path, _, err := PreparedBundlePaths(home)
	if err != nil {
		t.Fatal(err)
	}
	intent := PreparedBundleIntent{Version: 1, Manifest: strings.Repeat("a", 64), Root: strings.Repeat("b", 64), SourceRoot: filepath.Join(home, strings.Repeat("a&", 1800))}
	if err := WritePreparedBundleIntent(home, intent); err != nil {
		t.Fatal(err)
	}
	got, err := ReadPreparedBundleIntent(home)
	if err != nil || got == nil || got.SourceRoot != intent.SourceRoot {
		t.Fatalf("long source path not preserved: %v", err)
	}
	intent.SourceRoot = filepath.Join(home, strings.Repeat("&", 65536))
	if err := WritePreparedBundleIntent(home, intent); err == nil {
		t.Fatal("accepted oversized intent")
	}
	if runtime.GOOS != "windows" {
		if err := os.Rename(path, path+".saved"); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path+".saved", path); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadPreparedBundleIntent(home); err == nil {
			t.Fatal("accepted redirected intent")
		}
	}
}
