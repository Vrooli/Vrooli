package binaryfetch

import (
	"os"
	"path/filepath"
	"testing"
)

// Simulate a crash between the two renames, then a failed retry. The one
// remaining complete copy must be back in place before another download.
func TestInterruptedTreePublicationRecoversBeforeRetry(t *testing.T) {
	for _, custom := range []bool{false, true} {
		t.Run(map[bool]string{false: "beside", true: "explicit-scratch"}[custom], func(t *testing.T) {
			parent := t.TempDir()
			dest := filepath.Join(parent, "runtime")
			spec := Target{URL: "http://127.0.0.1:1", SHA256: "unused", Archive: "tar.gz"}
			if custom {
				spec.ScratchDir = t.TempDir()
			}
			stage, err := scratchBeside(spec, dest)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(stage.publication, "before", "working"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := FetchTree(t.Context(), spec, dest, nil); err == nil {
				t.Fatal("expected download error")
			}
			only(t, dest, "working")
			only(t, parent, "runtime")
		})
	}
}

func TestScratchCleanupLeavesUnownedSiblingsAlone(t *testing.T) {
	parent := t.TempDir()
	dest := filepath.Join(parent, "tool")
	unrelated := filepath.Join(parent, ".tool.binaryfetch-1234")
	if err := os.MkdirAll(filepath.Join(unrelated, "mine"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := scratchBeside(Target{}, dest); err != nil {
		t.Fatal(err)
	}
	only(t, unrelated, "mine")
}
