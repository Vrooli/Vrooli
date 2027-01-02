package inputcapture

import (
	"github.com/vrooli/api-core/retention"
	platform "github.com/vrooli/platform-go"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFrozenReview(t *testing.T) {
	for _, tc := range []string{"idle", "held", "shared", "linked", "recent", "edited marker", "working"} {
		t.Run(tc, func(t *testing.T) {
			root := t.TempDir()
			p := filepath.Join(root, "vrooli-build-123")
			marker := filepath.Join(p, retention.BuildSnapshotTemporaryMarker)
			must := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, d := range []string{".go-toolchain", ".module-cache"} {
				must(os.MkdirAll(filepath.Join(p, d), 0700))
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0700) })
			must(os.WriteFile(filepath.Join(p, "go.mod"), []byte("module demo"), 0444))
			var data []byte
			if tc == "edited marker" {
				data = []byte("keep")
			}
			must(os.WriteFile(marker, data, 0444))
			must(os.Chmod(marker, 0444))
			if tc == "shared" {
				must(os.Link(filepath.Join(p, "go.mod"), filepath.Join(root, "outside")))
			}
			if tc == "linked" {
				must(os.Symlink(root, filepath.Join(p, "link")))
			}
			if tc == "held" {
				f, err := os.Open(marker)
				must(err)
				defer f.Close()
				unlock, err := platform.LockFile(f, true)
				must(err)
				defer unlock()
			}
			if tc == "working" {
				t.Chdir(p)
			}
			must(os.Chmod(p, 0555))
			cutoff := time.Now().Add(time.Hour)
			if tc == "recent" {
				cutoff = time.Now().Add(-abandonedAfter)
			}
			for _, apply := range []bool{false, true} {
				size, found, err := sweepFrozen(p, cutoff, apply)
				must(err)
				if found != (tc == "idle") || found && size == 0 {
					t.Fatalf("found=%t bytes=%d", found, size)
				}
				if _, err := os.Stat(p); os.IsNotExist(err) != (apply && found) {
					t.Fatalf("unexpected removal: %v", err)
				}
			}
		})
	}
}
