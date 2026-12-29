package inputcapture

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/vrooli/api-core/retention"
)

// A capture collects the copy a stopped build left beside it, and nothing that
// is still used, young, or not a copy.
func TestCaptureCollectsOnlyAbandonedCopies(t *testing.T) {
	parent, source := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "go.mod"), []byte("module x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * abandonedAfter)
	// left makes a frozen copy the way a killed build leaves it.
	left := func(name string, markedAt time.Time) string {
		dir := filepath.Join(parent, name)
		if err := os.MkdirAll(filepath.Join(dir, "internal"), 0o755); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(dir, retention.BuildSnapshotTemporaryMarker)
		for _, path := range []string{filepath.Join(dir, "internal", "a.go"), marker} {
			if err := os.WriteFile(path, nil, 0o444); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.Chtimes(marker, markedAt, markedAt); err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{filepath.Join(dir, "internal"), dir} {
			if err := os.Chmod(path, 0o555); err != nil {
				t.Fatal(err)
			}
		}
		t.Cleanup(func() { _ = removeSnapshot(dir, func() {}) })
		return dir
	}
	abandoned := left("vrooli-build-111", old)
	young := left("vrooli-build-222", time.Now())
	foreign := left("vrooli-build-notes", old)
	unmarked := filepath.Join(parent, "vrooli-build-333")
	if err := os.Mkdir(unmarked, 0o755); err != nil {
		t.Fatal(err)
	}
	options := Options{Root: source, Paths: []string{"go.mod"}, ParentDir: parent}

	// A live producer holds its copy however old it looks.
	held, err := Capture(context.Background(), options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = held.Remove(context.Background()) })
	heldMarker := filepath.Join(held.Dir, retention.BuildSnapshotTemporaryMarker)
	if err := os.Chtimes(heldMarker, old, old); err != nil {
		t.Fatal(err)
	}

	var worked string
	var worker *exec.Cmd
	if runtime.GOOS == "linux" {
		// A compiler that outlived its build still runs inside the copy.
		worked = left("vrooli-build-444", old)
		worker = exec.Command("sleep", "60")
		worker.Dir = worked
		if err := worker.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = worker.Process.Kill(); _ = worker.Wait() })
	}

	collectAbandoned(parent, time.Now())

	if _, err := os.Stat(abandoned); !os.IsNotExist(err) {
		t.Fatalf("the abandoned copy is still there: %v", err)
	}
	for _, dir := range []string{young, foreign, unmarked, held.Dir, worked} {
		if dir == "" {
			continue
		}
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("%s was removed: %v", filepath.Base(dir), err)
		}
	}
}
