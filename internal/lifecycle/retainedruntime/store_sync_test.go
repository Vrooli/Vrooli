package retainedruntime

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/vrooli/vrooli/internal/config"
)

func TestCaptureCommitsChildDirectoriesBeforePublication(t *testing.T) {
	s, spec := fixture(t)
	put(t, filepath.Join(spec.SourceDir, "ui/assets/chunk.js"), "asset", 0o600)
	scope, _ := s.scope(spec.Scenario, spec.Variant)
	var mu sync.Mutex
	var steps []string
	record := func(dir string) error {
		if err := syncDir(dir); err != nil {
			return err
		}
		mu.Lock()
		steps = append(steps, filepath.Base(dir))
		mu.Unlock()
		return nil
	}
	chain := func(root string) error {
		// The manifest and runtime must both be in the private stage.
		if filepath.Base(root) != "runtime" || filepath.Dir(filepath.Dir(root)) != scope {
			t.Fatalf("wrong durability root %q", root)
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(root), "manifest.json")); err != nil {
			return err
		}
		steps = append(steps, "chain")
		return config.SyncOwnedDirectoryChain(root)
	}
	if _, err := s.capture(t.Context(), spec, record, chain); err != nil {
		t.Fatal(err)
	}
	if len(steps) != 5 || !slices.Equal(steps[3:], []string{"chain", spec.Variant}) || steps[0] != "assets" || !slices.Contains(steps, "bin") || !slices.Contains(steps, "ui") {
		t.Fatalf("expected one sync per directory, then ancestor chain, rename and scope acknowledgement, got %v", steps)
	}
}

func TestCaptureDoesNotAcknowledgeFailedSync(t *testing.T) {
	for _, phase := range []string{"child", "chain", "cancel-before-rename", "scope"} {
		t.Run(phase, func(t *testing.T) {
			s, spec := fixture(t)
			scope, _ := s.scope(spec.Scenario, spec.Variant)
			if phase == "chain" {
				dir := filepath.Join(spec.SourceDir, "ui")
				if err := os.Chmod(dir, 0500); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(dir, 0700) })
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			failed := errors.New("injected sync failure")
			syncOne := func(dir string) error {
				if phase == "child" && dir != scope || phase == "scope" && dir == scope {
					return failed
				}
				return syncDir(dir)
			}
			chain := func(root string) error {
				if phase == "chain" {
					return failed
				}
				if phase == "cancel-before-rename" {
					cancel()
				}
				return config.SyncOwnedDirectoryChain(root)
			}
			_, err := s.capture(ctx, spec, syncOne, chain)
			want := failed
			if phase == "cancel-before-rename" {
				want = context.Canceled
			}
			if !errors.Is(err, want) {
				t.Fatalf("capture returned %v, want %v", err, want)
			}
			names, err := os.ReadDir(scope)
			if err != nil {
				t.Fatal(err)
			}
			if phase == "scope" {
				if len(names) != 1 || capture(t, s, spec).ID != names[0].Name() {
					t.Fatal("retry could not confirm the visible release")
				}
			} else if len(names) != 0 {
				t.Fatalf("incomplete release or leaked private stage: %v", names)
			}
		})
	}
}

func TestConcurrentCapturesShareOnlyThePublishedRelease(t *testing.T) {
	s, spec := fixture(t)
	arrived := make(chan struct{}, 2)
	ready := make(chan struct{})
	s.afterCopy = func() { arrived <- struct{}{}; <-ready }
	type result struct {
		release Release
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			r, err := s.Capture(t.Context(), spec)
			results <- result{r, err}
		}()
	}
	for range 2 {
		select {
		case <-arrived:
		case r := <-results:
			close(ready)
			t.Fatalf("capture stopped before the publication barrier: %v", r.err)
		}
	}
	close(ready)
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.release.ID == "" || a.release.ID != b.release.ID {
		t.Fatalf("different publication results: %v / %v", a, b)
	}
	scope, _ := s.scope(spec.Scenario, spec.Variant)
	names, err := os.ReadDir(scope)
	if err != nil || len(names) != 1 || names[0].Name() != a.release.ID {
		t.Fatalf("expected one complete retained tree, got %v, %v", names, err)
	}
}
