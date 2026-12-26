//go:build linux

package hostfs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
	"storage-manager/internal/cleanup"
	"storage-manager/internal/providers"

	"github.com/vrooli/api-core/schedule"
)

func TestTemporaryWalkRefusesMountBoundaryAtUnitRoot(t *testing.T) {
	walk, err := New(Options{AllowForeignOwnership: true}).OpenTemporaryWalk(context.Background(), "/", "/proc")
	if err != nil {
		t.Fatal(err)
	}
	defer walk.Close()
	if _, err := walk.Next(context.Background()); !errors.Is(err, unix.EXDEV) {
		t.Fatalf("mounted root did not produce a mount boundary refusal: %v", err)
	}
}

func TestEmptyTemporaryGitMarkerDoesNotMistakeMetadataForAnEmptyDirectory(t *testing.T) {
	root := t.TempDir()
	marker := filepath.Join(root, ".git")
	if err := os.Mkdir(marker, 0700); err != nil {
		t.Fatal(err)
	}
	native := New(Options{})
	empty, err := native.EmptyTemporaryGitMarker(context.Background(), root)
	if err != nil || !empty {
		t.Fatalf("empty Git placeholder: empty=%t err=%v", empty, err)
	}
	if err := os.Symlink("unavailable-target", filepath.Join(marker, "HEAD")); err != nil {
		t.Fatal(err)
	}
	empty, err = native.EmptyTemporaryGitMarker(context.Background(), root)
	if err != nil || empty {
		t.Fatalf("Git metadata containing a dangling link: empty=%t err=%v", empty, err)
	}
}

func TestTemporaryWalkRefusesSameDeviceBindMount(t *testing.T) {
	root, other := t.TempDir(), t.TempDir()
	path := filepath.Join(root, "mount")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := unix.Mount(other, path, "", unix.MS_BIND, ""); err != nil {
		if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EACCES) {
			t.Skip("same-device bind fixture requires CAP_SYS_ADMIN")
		}
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unix.Unmount(path, 0); err != nil {
			t.Error(err)
		}
	})
	walk, err := New(Options{}).OpenTemporaryWalk(context.Background(), root, path)
	if err != nil {
		t.Fatal(err)
	}
	defer walk.Close()
	if _, err := walk.Next(context.Background()); !errors.Is(err, unix.EXDEV) {
		t.Fatalf("same-device bind mount was traversable: %v", err)
	}
}

func TestTemporaryApplyDoesNotCountSparseOrHardLinkedBlocks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	sparse, linked, ordinary := filepath.Join(root, "sparse"), filepath.Join(root, "hardlink"), filepath.Join(root, "reclaim")
	write(t, sparse, "")
	if err := os.Truncate(sparse, 1<<30); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(outside, "retained"), strings.Repeat("x", 16*1024))
	if err := os.Link(filepath.Join(outside, "retained"), linked); err != nil {
		t.Fatal(err)
	}
	write(t, ordinary, strings.Repeat("y", 8*1024))
	old := time.Now().Add(-96 * time.Hour)
	for _, path := range []string{sparse, linked, ordinary} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	p := providers.NewTmpProvider(New(Options{}), schedule.System(), providers.FileProviderConfig{
		ID: "tmp", Roots: []string{root}, TopLevelEntries: true, ProtectActive: true, LeaseCheck: "temporary", ActivityObserver: fixtureActivity{},
	})
	policy := cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour}
	preview, err := p.Preview(context.Background(), cleanup.PreviewRequest{
		Scope: cleanup.ObservationScope{Recovery: true}, Policy: policy,
	})
	if err != nil || len(preview.Items) != 1 || preview.Items[0].Path != ordinary {
		t.Fatalf("overstated sparse or shared allocation: %+v err=%v", preview.Items, err)
	}
	// The file gained a hard link after planning, so the effect preserves its
	// allocations even though removing this pathname still succeeds.
	if err := os.Link(ordinary, filepath.Join(outside, "other-link")); err != nil {
		t.Fatal(err)
	}
	got, err := p.Apply(context.Background(), cleanup.ApplyRequest{ProviderVersion: p.Metadata().Version, IdempotencyKey: "link-after-preview", Preview: preview})
	if err != nil || got.ReclaimedBytes != 0 || len(got.AppliedItems) != 1 {
		t.Fatalf("credited a file still allocated after removal: %+v err=%v", got, err)
	}
}

func TestTemporaryRemovalRestoresAfterUncertainActivity(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "entry")
	write(t, filepath.Join(path, "payload"), "preserve")
	f := New(Options{})
	info, err := f.Stat(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	activityFailure := errors.New("fixture observation dropped")
	removed, _, err := f.RemoveTemporary(context.Background(), root, info, 4096, func(_ context.Context, parked string) error {
		if _, err := os.Stat(filepath.Join(parked, "payload")); err != nil {
			t.Fatal(err)
		}
		return activityFailure
	})
	if removed || !errors.Is(err, activityFailure) {
		t.Fatalf("uncertain activity reached deletion: removed=%t err=%v", removed, err)
	}
	if contents, err := os.ReadFile(filepath.Join(path, "payload")); err != nil || string(contents) != "preserve" {
		t.Fatalf("rollback did not restore the original object: %q %v", contents, err)
	}
}

type changingActivityObserver struct {
	action func() (map[string]struct{}, error)
	calls  int
}

func (o *changingActivityObserver) ObserveTemporary(context.Context, string) (map[string]struct{}, error) {
	o.calls++
	if o.calls == 3 {
		return o.action()
	}
	return nil, nil
}

func TestTemporaryApplyRefusesActivityAndNewWorktreeInsideParkedUnit(t *testing.T) {
	for _, reason := range []string{"live descriptor", "new nested worktree"} {
		t.Run(reason, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "entry")
			write(t, filepath.Join(path, "nested", "fixture"), "original content")
			old := time.Now().Add(-96 * time.Hour)
			for _, name := range []string{path, filepath.Join(path, "nested"), filepath.Join(path, "nested", "fixture")} {
				if err := os.Chtimes(name, old, old); err != nil {
					t.Fatal(err)
				}
			}
			observer := &changingActivityObserver{action: func() (map[string]struct{}, error) {
				matches, err := filepath.Glob(filepath.Join(root, ".vrooli-removal-*", "entry"))
				if err != nil || len(matches) != 1 {
					t.Fatalf("expected exactly one parked unit: %v %v", matches, err)
				}
				nested := filepath.Join(matches[0], "nested")
				if reason == "live descriptor" {
					return map[string]struct{}{filepath.Join(nested, "fixture"): {}}, nil
				}
				write(t, filepath.Join(nested, ".git"), "gitdir: /private/fixture")
				return nil, nil
			}}
			p := providers.NewTmpProvider(New(Options{}), schedule.System(), providers.FileProviderConfig{
				ID: "tmp", Roots: []string{root}, TopLevelEntries: true, ProtectActive: true, LeaseCheck: "temporary", ActivityObserver: observer,
			})
			preview, err := p.Preview(context.Background(), cleanup.PreviewRequest{
				Scope: cleanup.ObservationScope{Recovery: true}, Policy: cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour},
			})
			if err != nil || len(preview.Items) != 1 {
				t.Fatalf("fixture not eligible before change: %v %v", preview, err)
			}
			result, err := p.Apply(context.Background(), cleanup.ApplyRequest{
				ProviderVersion: p.Metadata().Version, IdempotencyKey: "parked-activity", Preview: preview,
			})
			if err != nil || result.Applied || len(result.SkippedItems) != 1 || observer.calls != 3 {
				t.Fatalf("failed to revalidate parked candidate: result=%+v err=%v calls=%d", result, err, observer.calls)
			}
			if got, err := os.ReadFile(filepath.Join(path, "nested", "fixture")); err != nil || string(got) != "original content" {
				t.Fatalf("original data was not restored: %q %v", got, err)
			}
		})
	}
}

type faultContext struct {
	context.Context
	err func() error
}

func (c faultContext) Err() error { return c.err() }

func TestTemporaryRemovalRetainsQuarantineAfterPartialEffect(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "entry")
	write(t, filepath.Join(path, "first"), "fixture")
	write(t, filepath.Join(path, "second"), "fixture")
	f := New(Options{})
	info, err := f.Stat(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	var parked string
	ctx := faultContext{Context: context.Background(), err: func() error {
		if parked != "" {
			for _, name := range []string{"first", "second"} {
				if _, err := os.Stat(filepath.Join(parked, name)); errors.Is(err, os.ErrNotExist) {
					return context.Canceled
				}
			}
		}
		return nil
	}}
	removed, _, err := f.RemoveTemporary(ctx, root, info, 16*1024, func(_ context.Context, placement string) error {
		parked = placement
		return nil
	})
	if removed || !errors.Is(err, context.Canceled) || !strings.Contains(err.Error(), parked) ||
		!strings.Contains(err.Error(), "estimated allocated bytes remain") {
		t.Fatalf("partial cancellation lost quarantine evidence: removed=%t err=%v parked=%s", removed, err, parked)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("partially removed data reappeared under original name: %v", err)
	}
	if items, err := os.ReadDir(parked); err != nil || len(items) != 1 {
		t.Fatalf("remaining part was not retained in quarantine: %v err=%v", items, err)
	}
}
