package providers

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"time"

	coreRetention "github.com/vrooli/api-core/retention"
	"storage-manager/internal/cleanup"
	cleanupfakes "storage-manager/internal/testutil/cleanup"
)

type temporaryTestObserver struct {
	calls     int
	responses map[int]error
	active    map[int][]string
}

func (o *temporaryTestObserver) ObserveTemporary(context.Context, string) (map[string]struct{}, error) {
	o.calls++
	paths := map[string]struct{}{}
	for _, path := range o.active[o.calls] {
		paths[path] = struct{}{}
	}
	return paths, o.responses[o.calls]
}

func guardedTemporaryFixture(t *testing.T, observer *temporaryTestObserver, roots []string, entries ...cleanup.FileInfo) (*FileProvider, *cleanupfakes.FileSystem) {
	t.Helper()
	fsys := &cleanupfakes.FileSystem{Root: tmpRoot, Files: map[string]cleanup.FileInfo{}, AllowRemove: true}
	for _, entry := range entries {
		entry.Identity = "fixture:" + entry.Path
		fsys.Files[entry.Path] = entry
	}
	provider := NewTmpProvider(&treeWalkFS{fsys}, cleanupfakes.Clock{Time: now}, FileProviderConfig{
		ID: "tmp", Roots: roots, TopLevelEntries: true, ProtectActive: true, LeaseCheck: "temporary", ActivityObserver: observer,
	})
	t.Cleanup(provider.CloseRecoveryWalks)
	return provider, fsys
}

func TestGuardedTemporaryScopeKeepsWorktreesAndSpecialFilesWhole(t *testing.T) {
	repo, clean := "/tmp/wrapper", "/tmp/old-output"
	socket, fifo := "/tmp/socket-without-extension", "/tmp/fifo-without-extension"
	old := now.Add(-10 * 24 * time.Hour)
	sockInfo, fifoInfo := file(socket, 1024, old), file(fifo, 1024, old)
	sockInfo.Mode, fifoInfo.Mode = fs.ModeSocket, fs.ModeNamedPipe
	provider, fsys := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{tmpRoot},
		dir(repo, old), dir(repo+"/nested", old), dir(repo+"/nested/worktree", old),
		file(repo+"/nested/worktree/.git", 30, old), file(repo+"/nested/worktree/changes", 1024, old),
		dir(clean, old), file(clean+"/old.log", 1024, old), sockInfo, fifoInfo)
	policy := cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour}
	for _, complete := range []bool{false, true} {
		for _, scoped := range [][]string{nil, {repo + "/nested/worktree/changes", clean + "/old.log", fifo, socket}} {
			got, err := provider.Preview(context.Background(), cleanup.PreviewRequest{
				Policy: policy,
				Scope:  cleanup.ObservationScope{Now: now, Recovery: !complete, CompleteCensus: complete, RootPaths: scoped},
			})
			if err != nil || !slices.Equal(previewPaths(got), []string{clean}) {
				t.Fatalf("complete=%t scoped=%v preview=%v err=%v", complete, scoped, previewPaths(got), err)
			}
		}
	}
	for _, path := range []string{repo, repo + "/nested/worktree/changes", fifo, socket} {
		entry := fsys.Files[path]
		got, err := provider.Apply(context.Background(), cleanup.ApplyRequest{
			ProviderVersion: provider.Metadata().Version, IdempotencyKey: "fixture-" + path,
			Preview: cleanup.Preview{MinAge: policy.MinAge, Items: []cleanup.PreviewItem{{
				ID: path, Path: path, Identity: entry.Identity, ModTime: old, Bytes: 1024,
			}}},
		})
		if err != nil || got.Applied || len(got.SkippedItems) != 1 || len(fsys.Removed) != 0 {
			t.Fatalf("unsafe apply %s: %+v err=%v", path, got, err)
		}
	}
}

type unavailableTemporaryRootListing struct{ *treeWalkFS }

func (f unavailableTemporaryRootListing) ReadDir(ctx context.Context, path string) ([]cleanup.FileInfo, error) {
	if path == tmpRoot {
		return nil, errors.New("unrelated stale mount in the host temporary root")
	}
	return f.treeWalkFS.ReadDir(ctx, path)
}

func TestGuardedTemporaryExactScopeDoesNotReadUnrelatedSiblings(t *testing.T) {
	path := filepath.Join(tmpRoot, "owner-scratch")
	old := now.Add(-96 * time.Hour)
	provider, fsys := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{tmpRoot},
		dir(path, old), file(filepath.Join(path, "payload"), 1024, old))
	provider.files = unavailableTemporaryRootListing{&treeWalkFS{fsys}}
	for _, recovery := range []bool{false, true} {
		preview, err := provider.Preview(context.Background(), cleanup.PreviewRequest{
			Policy: cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour},
			Scope:  cleanup.ObservationScope{Now: now, Recovery: recovery, CompleteCensus: !recovery, RootPaths: []string{path}},
		})
		if err != nil || !slices.Equal(previewPaths(preview), []string{path}) {
			t.Fatalf("recovery=%t preview=%+v err=%v", recovery, preview, err)
		}
	}
}

func TestGuardedTemporaryPressureRequiresExactProducerDeclaration(t *testing.T) {
	old := now.Add(-36 * time.Hour)
	build := "/tmp/vrooli-build-123456"
	ordinary := "/tmp/other"
	lookalike := "/tmp/vrooli-build-project"
	nested := "/tmp/relocated/vrooli-build-987"
	active := "/tmp/vrooli-build-444"
	badMarker := "/tmp/vrooli-build-555"
	observer := &temporaryTestObserver{active: map[int][]string{2: {active + "/open-file"}}}
	var entries []cleanup.FileInfo
	for _, path := range []string{build, ordinary, lookalike, nested, active, badMarker} {
		marker := file(filepath.Join(path, coreRetention.BuildSnapshotTemporaryMarker), 0, old)
		marker.Mode = 0o444 // a frozen copy is read-only, marker included
		if path == badMarker {
			marker.Mode = fs.ModeSymlink | 0o600
		}
		entries = append(entries, dir(path, old), marker, file(path+"/payload", 1024, old))
	}
	provider, fsys := guardedTemporaryFixture(t, observer, []string{tmpRoot, "/tmp/relocated"}, entries...)
	scope := cleanup.ObservationScope{Now: now, Recovery: true}
	policy := cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour}
	normal, err := provider.Preview(context.Background(), cleanup.PreviewRequest{Scope: scope, Policy: policy})
	if err != nil || len(normal.Items) != 0 {
		t.Fatalf("baseline pressure disabled preview=%v err=%v", previewPaths(normal), err)
	}
	observer.calls = 1 // The next root scan observes the active producer marker.
	policy.TemporaryDisposableMinAge = 24 * time.Hour
	estimate, err := provider.Estimate(context.Background(), cleanup.EstimateRequest{Scope: scope, Policy: policy})
	if err != nil || estimate.ItemCount != 1 {
		t.Fatalf("estimate=%+v err=%v", estimate, err)
	}
	pressure, err := provider.Preview(context.Background(), cleanup.PreviewRequest{Scope: scope, Policy: policy, Estimate: estimate})
	if err != nil || !slices.Equal(previewPaths(pressure), []string{build}) || pressure.TemporaryDisposableMinAge != 24*time.Hour {
		t.Fatalf("pressure preview=%+v err=%v", pressure, err)
	}
	delete(fsys.Files, filepath.Join(build, coreRetention.BuildSnapshotTemporaryMarker))
	applied, err := provider.Apply(context.Background(), cleanup.ApplyRequest{ProviderVersion: provider.Metadata().Version, IdempotencyKey: "marker-removed", Preview: pressure})
	if err != nil || applied.Applied || len(applied.SkippedItems) != 1 {
		t.Fatalf("removed younger data after marker disappeared: %+v %v", applied, err)
	}
}

func TestGuardedTemporaryTransientBrokerErrorDoesNotPoisonCandidate(t *testing.T) {
	path := "/tmp/stale-unit"
	old := now.Add(-96 * time.Hour)
	observer := &temporaryTestObserver{responses: map[int]error{3: errors.New("process inspection temporarily unavailable")}}
	provider, fsys := guardedTemporaryFixture(t, observer, []string{tmpRoot}, dir(path, old), file(path+"/data", 1024, old))
	first := recoveryPreview(t, provider, 72*time.Hour)
	req := cleanup.ApplyRequest{ProviderVersion: provider.Metadata().Version, IdempotencyKey: "failed-at-effect", Preview: first}
	result, err := provider.Apply(context.Background(), req)
	if err != nil || result.Applied || len(result.SkippedItems) != 1 || observer.calls != 3 {
		t.Fatalf("failed effect-boundary proof: %+v err=%v scans=%d", result, err, observer.calls)
	}
	req.IdempotencyKey = "retry-after-observation"
	req.Preview = recoveryPreview(t, provider, 72*time.Hour)
	result, err = provider.Apply(context.Background(), req)
	if err != nil || !result.Applied || len(fsys.Removed) != 1 {
		t.Fatalf("transient observer failure poisoned next pass: %+v err=%v", result, err)
	}
}

func TestGuardedTemporaryPreviewDistinguishesPunctuationInUnitIDs(t *testing.T) {
	old := now.Add(-96 * time.Hour)
	provider, _ := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{tmpRoot},
		file("/tmp/old.out", 1024, old), file("/tmp/old-out", 1024, old),
	)
	got := recoveryPreview(t, provider, 72*time.Hour)
	if len(got.Items) != 2 || got.Items[0].ID == got.Items[1].ID {
		t.Fatalf("distinct selection units shared an ID: %+v", got.Items)
	}
}

func TestGuardedTemporaryProtectsUnleasedAgentOwnerRoots(t *testing.T) {
	old := now.Add(-96 * time.Hour)
	paths := []string{"/tmp/claude-12345", "/tmp/opencode"}
	var entries []cleanup.FileInfo
	for _, root := range paths {
		entries = append(entries, dir(root, old), file(root+"/old-preimage", 1024, old))
	}
	provider, fsys := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{tmpRoot, "/tmp/opencode"}, entries...)
	preview, err := provider.Preview(context.Background(), cleanup.PreviewRequest{
		Scope:  cleanup.ObservationScope{Now: now, Recovery: true},
		Policy: cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour, TemporaryDisposableMinAge: 24 * time.Hour},
	})
	if err != nil || len(preview.Items) != 0 {
		t.Fatalf("offered unleased agent owner state: %+v %v", preview.Items, err)
	}
	for _, path := range []string{paths[0], paths[1], paths[1] + "/old-preimage"} {
		result, err := provider.Apply(context.Background(), cleanup.ApplyRequest{
			ProviderVersion: provider.Metadata().Version, IdempotencyKey: "owner-" + path,
			Preview: cleanup.Preview{MinAge: preview.MinAge, Items: []cleanup.PreviewItem{{
				ID: path, Path: path, Identity: fsys.Files[path].Identity, ModTime: old, Bytes: 1024,
			}}},
		})
		if err != nil || result.Applied || len(result.SkippedItems) != 1 || len(fsys.Removed) != 0 {
			t.Fatalf("apply missed agent owner boundary for %s: %+v %v", path, result, err)
		}
	}
}

func TestGuardedTemporaryPreservesQuarantineWithSeparateConfiguredRoot(t *testing.T) {
	parked := filepath.Join(tmpRoot, coreRetention.TemporaryRemovalPrefix+"old-evidence")
	payload := filepath.Join(parked, "retained-fixture")
	old := now.Add(-240 * time.Hour)
	p, fsys := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{tmpRoot, parked},
		dir(parked, old), file(payload, 1024, old))
	got := recoveryPreview(t, p, 72*time.Hour)
	if len(got.Items) != 0 {
		t.Fatalf("offered recovered quarantine evidence: %+v", got.Items)
	}
	result, err := p.Apply(context.Background(), cleanup.ApplyRequest{
		ProviderVersion: p.Metadata().Version, IdempotencyKey: "old-quarantine",
		Preview: cleanup.Preview{MinAge: 72 * time.Hour, Items: []cleanup.PreviewItem{
			{ID: payload, Path: payload, Bytes: 1024, Identity: fsys.Files[payload].Identity, ModTime: old},
		}},
	})
	if err != nil || result.Applied || len(result.SkippedItems) != 1 || len(fsys.Removed) != 0 {
		t.Fatalf("effect boundary released quarantine evidence: %+v %v", result, err)
	}
}

func TestGoWorkPressureRetainsUnrelatedAndRecentlyWrittenTrees(t *testing.T) {
	old := now.Add(-8 * time.Hour)
	root := "/private/go-work"
	good := root + "/go-build123"
	recent := root + "/go-build456"
	other := root + "/go-build123-copy"
	_, fsys := guardedTemporaryFixture(t, &temporaryTestObserver{}, []string{root}, dir(good, old), file(good+"/a", 100, old), dir(recent, old), file(recent+"/a", 100, now), dir(other, old), file(other+"/a", 100, old))
	p := NewCacheProvider(&treeWalkFS{fsys}, cleanupfakes.Clock{Time: now}, FileProviderConfig{ID: "go-work-dirs", Roots: []string{root}, TopLevelEntries: true, ProtectActive: true, LeaseCheck: "open_handle", OpenHandleSkipsNonDumpable: true, RetentionMaxAge: 6 * time.Hour})
	t.Cleanup(p.CloseRecoveryWalks)
	pol := cleanup.ProviderPolicy{Enabled: true, MinAge: 72 * time.Hour, TemporaryDisposableMinAge: 6 * time.Hour}
	ctx := context.Background()
	for _, complete := range []bool{true, false} {
		preview, err := p.Preview(ctx, cleanup.PreviewRequest{Scope: cleanup.ObservationScope{Now: now, Recovery: !complete, CompleteCensus: complete}, Policy: pol})
		if err != nil || !slices.Equal(previewPaths(preview), []string{good}) {
			t.Fatalf("complete=%v got %+v err=%v", complete, preview, err)
		}
		if err := p.validateTemporaryApplyAt(ctx, preview.Items[0], pol.MinAge, pol.TemporaryDisposableMinAge, root, good); err != nil {
			t.Fatal(err)
		}
		fsys.Files[good+"/a"] = file(good+"/a", 100, now)
		if err := p.validateTemporaryApplyAt(ctx, preview.Items[0], pol.MinAge, pol.TemporaryDisposableMinAge, root, good); err == nil {
			t.Fatal("fresh child was accepted")
		}
		fsys.Files[good+"/a"] = file(good+"/a", 100, old)
	}
}
