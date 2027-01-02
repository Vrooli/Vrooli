package runs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/scheduletest"
)

func TestStagingUsesRequiredScratchWithoutFallback(t *testing.T) {
	local, managed := t.TempDir(), t.TempDir()
	unavailable := errors.New("required backup volume is unmounted")
	blocked := false
	released := false
	managedRun := filepath.Join(managed, "dbm-run-test")
	s := &service{deps: Deps{
		StagingRoot: local,
		OpenScratch: func(ctx context.Context, purpose string, create bool) (string, func(), error) {
			if purpose != "staging" || !create {
				t.Fatalf("staging opened %q with create=%t", purpose, create)
			}
			if blocked {
				return "", nil, unavailable
			}
			return managed, func() {
				if _, err := os.Stat(managedRun); !os.IsNotExist(err) {
					t.Errorf("staging released volume before cleanup: %v", err)
				}
				released = true
			}, nil
		},
	}}
	path, cleanup, err := s.stagingDir(context.Background(), "test")
	if err != nil || path != managedRun || released {
		t.Fatalf("staging = %q, err = %v, volume released = %t", path, err, released)
	}
	if err := cleanup(); err != nil || !released {
		t.Fatalf("cleanup error = %v, volume released = %t", err, released)
	}
	blocked = true
	if _, _, err := s.stagingDir(context.Background(), "test"); !errors.Is(err, unavailable) {
		t.Fatalf("unmounted policy failure = %v", err)
	}
	if entries, err := os.ReadDir(local); err != nil || len(entries) != 0 {
		t.Fatalf("local fallback contains %v, err = %v", entries, err)
	}
}

func TestSweepStaleStagingRemovesOnlyOldRunDirs(t *testing.T) {
	base := t.TempDir()
	now := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	s := &service{deps: Deps{StagingRoot: base, Clock: scheduletest.New(now)}}

	oldDir := filepath.Join(base, "dbm-run-old")
	freshDir := filepath.Join(base, "dbm-run-fresh")
	unrelated := filepath.Join(base, "operator-notes")
	for _, dir := range []string{oldDir, freshDir, unrelated} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	old := now.Add(-48 * time.Hour)
	if err := os.Chtimes(oldDir, old, old); err != nil {
		t.Fatal(err)
	}

	removed, err := s.SweepStaleStaging(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want only the stale run directory", removed)
	}
	if _, err := os.Stat(oldDir); !os.IsNotExist(err) {
		t.Fatalf("stale staging dir survived: %v", err)
	}
	for _, dir := range []string{freshDir, unrelated} {
		if _, err := os.Stat(dir); err != nil {
			t.Fatalf("%s should be preserved: %v", dir, err)
		}
	}
}
