package changedetect_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"workspace-sandbox/internal/driver/changedetect"
)

func TestEphemeralScratchExcludedOnlyWhenDeclared(t *testing.T) {
	strategies := map[string]changedetect.Strategy{
		"copy":    &changedetect.CopyStrategy{FileIDFn: stableFileID},
		"overlay": &changedetect.OverlayStrategy{FileIDFn: stableFileID},
	}
	for name, strategy := range strategies {
		t.Run(name, func(t *testing.T) {
			lower := t.TempDir()
			upper := t.TempDir()
			writeFile(t, filepath.Join(lower, "normal.txt"), "before\n")
			writeFile(t, filepath.Join(upper, "normal.txt"), "after\n")
			writeFile(t, filepath.Join(upper, ".vrooli-test-cache", "ab", "blob-d"), "\x00binary")
			writeFile(t, filepath.Join(upper, ".vrooli-test-tmp", "scratch"), "temp")
			writeFile(t, filepath.Join(lower, ".vrooli-test-cache", "owner"), "old")

			declared, err := changedetect.Walk(context.Background(), changedetect.WalkOpts{
				Lower: lower, Upper: upper, SandboxID: uuid.New(),
				EphemeralPaths: []string{".vrooli-test-cache", ".vrooli-test-tmp"},
			}, strategy, time.Now())
			if err != nil {
				t.Fatalf("Walk ephemeral: %v", err)
			}
			mustHave(t, declared, "normal.txt", "modified")
			for _, change := range declared {
				if strings.HasPrefix(change.FilePath, ".vrooli-test-") {
					t.Fatalf("declared ephemeral path leaked into changes: %s", change.FilePath)
				}
			}

			normal, err := changedetect.Walk(context.Background(), changedetect.WalkOpts{
				Lower: lower, Upper: upper, SandboxID: uuid.New(),
			}, strategy, time.Now())
			if err != nil {
				t.Fatalf("Walk normal: %v", err)
			}
			mustHave(t, normal, "normal.txt", "modified")
			mustHave(t, normal, filepath.Join(".vrooli-test-cache", "ab", "blob-d"), "added")
		})
	}
}
