package resources

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	resourcedeployment "github.com/vrooli/vrooli/packages/resource-deployment"
)

func modelCacheFixture(t *testing.T) (*modelCacheStore, *bool, *time.Time) {
	t.Helper()
	root := t.TempDir()
	models := filepath.Join(root, "data", "models")
	if err := os.MkdirAll(models, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(models, "weights.bin"), []byte("owned weights"), 0o600); err != nil {
		t.Fatal(err)
	}
	now, running := time.Unix(100*86400, 0), false
	manifest := ResourceManifest{
		Name: "test-model-cache", ManagedService: &resourcedeployment.ManagedService{
			DataArtifacts: []resourcedeployment.ManagedServiceDataArtifact{{Name: "weights", Path: "models/weights.bin"}},
		},
		Storage: &ResourceStorage{Entries: map[string]ResourceStorageEntry{"models": {
			Kind: "dir", Class: "data", Subpath: "models",
			Budget:  &manifestpkg.ResourceStorageBudget{MaxAge: "30d"},
			Reclaim: &manifestpkg.ResourceStorageReclaim{Pruner: "custom", Command: modelCacheOwnerCommand + " test-model-cache"},
		}}},
	}
	return &modelCacheStore{
		manifest: manifest, entryName: "models", root: models, state: filepath.Join(root, "state", "usage.json"), age: 30 * 24 * time.Hour,
		now: func() time.Time { return now }, running: func() (bool, error) { return running, nil },
	}, &running, &now
}

func TestModelCacheRequiresKnownConfirmedIdleLifetime(t *testing.T) {
	store, running, now := modelCacheFixture(t)
	preview, err := store.preview()
	if err != nil || preview.Eligible {
		t.Fatalf("unknown history must be kept: %+v %v", preview, err)
	}
	*running = true
	if err := store.note("started"); err != nil {
		t.Fatal(err)
	}
	*running = false
	*now = now.Add(40 * 24 * time.Hour)
	preview, err = store.preview()
	if err != nil || preview.Eligible || !strings.Contains(preview.Reason, "confirmed stop") {
		t.Fatalf("abnormal loss must not invent idle time: %+v %v", preview, err)
	}
	if err := store.note("stopped"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	preview, err = store.preview()
	if err != nil || !preview.Eligible {
		t.Fatalf("confirmed idle bundle must become eligible: %+v %v", preview, err)
	}
}

func TestModelCacheApplyProtectsLivePinnedAndChangedInputs(t *testing.T) {
	for _, change := range []string{"live", "pin", "bytes", "model-revision", "unexpected-file"} {
		t.Run(change, func(t *testing.T) {
			store, running, now := modelCacheFixture(t)
			if err := store.note("stopped"); err != nil {
				t.Fatal(err)
			}
			*now = now.Add(31 * 24 * time.Hour)
			preview, err := store.preview()
			if err != nil || !preview.Eligible {
				t.Fatalf("fixture not eligible: %v %+v", err, preview)
			}
			switch change {
			case "live":
				*running = true
			case "pin":
				usage, _ := store.usage()
				usage.Pinned = true
				if err := store.save(usage); err != nil {
					t.Fatal(err)
				}
			case "bytes":
				if err := os.WriteFile(filepath.Join(store.root, "weights.bin"), []byte("new bytes"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "model-revision":
				store.manifest.ManagedService.DataArtifacts[0].Name = "replacement"
			case "unexpected-file":
				if err := os.WriteFile(filepath.Join(store.root, "notes.txt"), []byte("operator source"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if result, err := store.apply(preview); err == nil || result.Removed {
				t.Fatalf("changed/protected cache was removed: %+v %v", result, err)
			}
			if _, err := os.Stat(filepath.Join(store.root, "weights.bin")); err != nil {
				t.Fatal("weights disappeared")
			}
		})
	}
}

func TestModelCacheReacquisitionStartsFreshWindowAndPreservesPin(t *testing.T) {
	store, _, now := modelCacheFixture(t)
	if err := store.note("stopped"); err != nil {
		t.Fatal(err)
	}
	usage, _ := store.usage()
	usage.Pinned = true
	if err := store.save(usage); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(40 * 24 * time.Hour)
	if err := store.note("installed"); err != nil {
		t.Fatal(err)
	}
	preview, err := store.preview()
	if err != nil || preview.Eligible || !preview.Pinned || !preview.LastActivity.Equal(*now) {
		t.Fatalf("reacquisition lost protection: %+v %v", preview, err)
	}
}

func TestModelCacheDeletesOnlyItsOwnedBundleAndRejectsSymlinks(t *testing.T) {
	store, _, now := modelCacheFixture(t)
	outside := filepath.Join(filepath.Dir(store.root), "operator.wav")
	if err := os.WriteFile(outside, []byte("preserve"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.note("stopped"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	if err := os.Symlink(outside, filepath.Join(store.root, "escape")); err != nil {
		t.Fatal(err)
	}
	if _, err := store.preview(); err == nil {
		t.Fatal("symlink tree accepted")
	}
	os.Remove(filepath.Join(store.root, "escape"))
	preview, err := store.preview()
	if err != nil {
		t.Fatal(err)
	}
	result, err := store.apply(preview)
	if err != nil || !result.Removed {
		t.Fatalf("eligible bundle not removed: %+v %v", result, err)
	}
	if data, err := os.ReadFile(outside); err != nil || string(data) != "preserve" {
		t.Fatal("operator export was changed")
	}
}

func TestModelCacheCorruptUsageNeverResetsPinsOrAllowsDeletion(t *testing.T) {
	store, _, _ := modelCacheFixture(t)
	os.MkdirAll(filepath.Dir(store.state), 0o700)
	os.WriteFile(store.state, []byte(`{"pinned":`), 0o600)
	if err := store.note("installed"); err == nil {
		t.Fatal("corrupt usage was silently replaced")
	}
	if _, err := store.preview(); err == nil {
		t.Fatal("corrupt usage allowed a deletion preview")
	}
}

func TestModelCacheUsageRefusesSymlinkedStateBeforeReading(t *testing.T) {
	store, _, _ := modelCacheFixture(t)
	target := filepath.Join(filepath.Dir(store.state), "other.json")
	if err := os.MkdirAll(filepath.Dir(store.state), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(`{"pinned":false}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, store.state); err != nil {
		t.Fatal(err)
	}
	if _, err := store.usage(); err == nil || !strings.Contains(err.Error(), "regular owned file") {
		t.Fatalf("symlinked usage state was followed: %v", err)
	}
}

func TestModelCacheGeneratedSupportFilesAreExplicitAndDoNotAdmitOperatorFiles(t *testing.T) {
	store, _, now := modelCacheFixture(t)
	entry := store.manifest.Storage.Entries["models"]
	entry.Reclaim.GeneratedFiles = []string{"generated.py"}
	if _, _, err := modelCacheEntry(store.manifest, "models"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"generated.py", "generated.py.sha256"} {
		if err := os.WriteFile(filepath.Join(store.root, path), []byte("derived"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.note("stopped"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	preview, err := store.preview()
	if want := modelCacheAllocation(t, store.root, "weights.bin", "generated.py", "generated.py.sha256"); err != nil || !preview.Eligible || preview.Bytes != want {
		t.Fatalf("declared support files protected: %+v %v", preview, err)
	}
	if err := os.WriteFile(filepath.Join(store.root, "operator-notes.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	preview, err = store.preview()
	if err != nil || preview.Eligible {
		t.Fatalf("unknown operator data admitted: %+v %v", preview, err)
	}
	entry.Reclaim.GeneratedFiles = []string{"../operator-notes.txt"}
	if _, _, err := modelCacheEntry(store.manifest, "models"); err == nil {
		t.Fatal("generated-file traversal accepted")
	}
}

func TestModelCacheUsesAllocationAndOnlyCountsLinksItWouldRemove(t *testing.T) {
	store, _, now := modelCacheFixture(t)
	weights := filepath.Join(store.root, "weights.bin")
	if err := os.Truncate(weights, 64<<20); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(weights)
	if err != nil {
		t.Fatal(err)
	}
	inode, _, allocated := artifactFileIdentity(info)
	if inode == (artifactInode{}) || allocated == info.Size() {
		t.Skip("filesystem does not expose allocated bytes for sparse files")
	}
	if err := os.Link(weights, filepath.Join(store.root, "second.bin")); err != nil {
		t.Fatal(err)
	}
	store.manifest.ManagedService.DataArtifacts = append(store.manifest.ManagedService.DataArtifacts,
		resourcedeployment.ManagedServiceDataArtifact{Name: "second", Path: "models/second.bin"})
	if err := store.note(modelCacheEventStopped); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	preview, err := store.preview()
	if err != nil || !preview.Eligible || preview.Bytes != allocated {
		t.Fatalf("expected one inode to be counted: %+v %v", preview, err)
	}
	external := filepath.Join(filepath.Dir(store.root), "external.bin")
	if err := os.Link(weights, external); err != nil {
		t.Fatal(err)
	}
	if result, err := store.apply(preview); err == nil || result.Removed {
		t.Fatalf("reviewed allocation changed after another link was created: %+v %v", result, err)
	}
	preview, err = store.preview()
	if err != nil || !preview.Eligible || preview.Bytes != 0 {
		t.Fatalf("a surviving outside link frees no payload bytes: %+v %v", preview, err)
	}
}

func TestModelCacheAcceptsLegacyWholeCacheUsageAndProtectsUnexpectedDirectories(t *testing.T) {
	store, _, now := modelCacheFixture(t)
	const idle = 31 * 24 * time.Hour
	if err := store.save(ModelCacheUsage{
		Event: modelCacheEventStopped, LastActivity: now.Add(-idle).UTC(), Content: store.content(false),
	}); err != nil {
		t.Fatal(err)
	}
	preview, err := store.preview()
	if err != nil || !preview.Eligible {
		t.Fatalf("legacy whole-cache usage lost its idle proof: %+v %v", preview, err)
	}
	if err := os.Mkdir(filepath.Join(store.root, "operator"), 0o700); err != nil {
		t.Fatal(err)
	}
	if result, err := store.apply(preview); err == nil || result.Removed {
		t.Fatalf("unexpected directory did not prevent apply: %+v %v", result, err)
	}
}

func modelCacheAllocation(t *testing.T, root string, names ...string) int64 {
	t.Helper()
	var total int64
	for _, name := range names {
		info, err := os.Stat(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		_, _, bytes := artifactFileIdentity(info)
		total += bytes
	}
	return total
}

func whisperModelCacheFixture(t *testing.T) (*modelCacheStore, *bool, *time.Time) {
	t.Helper()
	root := t.TempDir()
	models := filepath.Join(root, "data", "models")
	if err := os.MkdirAll(models, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"ggml-small.bin":          "small default",
		"ggml-medium.bin":         "medium tier",
		"ggml-large-v3-turbo.bin": "turbo tier",
	} {
		if err := os.WriteFile(filepath.Join(models, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(models, "ggml-medium.bin.sha256"), []byte("medium checksum"), 0o600); err != nil {
		t.Fatal(err)
	}
	now, running := time.Unix(100*86400, 0), false
	artifacts := []resourcedeployment.ManagedServiceDataArtifact{
		{Name: "small-model", Path: "models/ggml-small.bin"},
		{Name: "medium-model", Path: "models/ggml-medium.bin", Group: "medium-model", AcquisitionMode: "on-demand"},
		{Name: "turbo-model", Path: "models/ggml-large-v3-turbo.bin", Group: "turbo-model", AcquisitionMode: "on-demand"},
	}
	entry := func(artifact string) ResourceStorageEntry {
		return ResourceStorageEntry{Kind: "dir", Class: "data", Subpath: "models", Budget: &manifestpkg.ResourceStorageBudget{MaxAge: "30d"}, Reclaim: &manifestpkg.ResourceStorageReclaim{Pruner: "custom", Command: modelCacheOwnerCommand + " whisper", ArtifactNames: []string{artifact}}}
	}
	manifest := ResourceManifest{
		Name: "whisper", ManagedService: &resourcedeployment.ManagedService{DataArtifacts: artifacts},
		Storage: &ResourceStorage{Entries: map[string]ResourceStorageEntry{
			"medium-model-cache": entry("medium-model"), "turbo-model-cache": entry("turbo-model"),
		}},
	}
	return &modelCacheStore{manifest: manifest, entryName: "medium-model-cache", root: models, state: filepath.Join(root, "state", "medium.json"), age: 30 * 24 * time.Hour, now: func() time.Time { return now }, running: func() (bool, error) { return running, nil }}, &running, &now
}

func TestModelCacheSelectedArtifactPrunePreservesOtherTiers(t *testing.T) {
	store, running, now := whisperModelCacheFixture(t)
	if err := store.note("stopped"); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	preview, err := store.preview()
	if want := modelCacheAllocation(t, store.root, "ggml-medium.bin", "ggml-medium.bin.sha256"); err != nil || !preview.Eligible || preview.Bytes != want {
		t.Fatalf("selected tier should be eligible and report only its bytes: %+v %v", preview, err)
	}
	*running = true
	if result, err := store.apply(preview); err == nil || result.Removed {
		t.Fatalf("running resource was pruned: %+v %v", result, err)
	}
	*running = false
	usage, err := store.usage()
	if err != nil {
		t.Fatal(err)
	}
	usage.Pinned = true
	if err := store.save(usage); err != nil {
		t.Fatal(err)
	}
	if result, err := store.apply(preview); err == nil || result.Removed {
		t.Fatalf("pinned tier was pruned: %+v %v", result, err)
	}
	usage.Pinned = false
	if err := store.save(usage); err != nil {
		t.Fatal(err)
	}
	preview, err = store.preview()
	if err != nil || !preview.Eligible {
		t.Fatalf("unpin should restore eligibility: %+v %v", preview, err)
	}
	if err := os.WriteFile(filepath.Join(store.root, "operator.txt"), []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := store.apply(preview); err == nil || result.Removed {
		t.Fatalf("unexpected file did not block prune: %+v %v", result, err)
	}
	if err := os.Remove(filepath.Join(store.root, "operator.txt")); err != nil {
		t.Fatal(err)
	}
	preview, err = store.preview()
	if err != nil || !preview.Eligible {
		t.Fatalf("clean tier should be eligible: %+v %v", preview, err)
	}
	if err := os.WriteFile(filepath.Join(store.root, "ggml-medium.bin"), []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if result, err := store.apply(preview); err == nil || result.Removed {
		t.Fatalf("changed tier snapshot did not block prune: %+v %v", result, err)
	}
	preview, err = store.preview()
	if err != nil || !preview.Eligible {
		t.Fatalf("updated tier should have a fresh eligible preview: %+v %v", preview, err)
	}
	result, err := store.apply(preview)
	if err != nil || !result.Removed {
		t.Fatalf("selected tier was not reclaimed: %+v %v", result, err)
	}
	for _, name := range []string{"ggml-small.bin", "ggml-large-v3-turbo.bin"} {
		if _, err := os.Stat(filepath.Join(store.root, name)); err != nil {
			t.Fatalf("unselected tier %s was removed: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(store.root, "ggml-medium.bin")); !os.IsNotExist(err) {
		t.Fatalf("selected tier remains after reclaim: %v", err)
	}
	if _, err := os.Stat(filepath.Join(store.root, "ggml-medium.bin.sha256")); !os.IsNotExist(err) {
		t.Fatalf("selected checksum remains after reclaim: %v", err)
	}
	entry := store.manifest.Storage.Entries["medium-model-cache"]
	entry.Reclaim.ArtifactNames = []string{"small-model"}
	store.manifest.Storage.Entries["medium-model-cache"] = entry
	if _, _, err := modelCacheEntry(store.manifest, "medium-model-cache"); err == nil {
		t.Fatal("eager default artifact was allowed in a selective reclaim")
	}
}

func TestModelCacheSelectiveProtectsPathsSharedByAnotherArtifact(t *testing.T) {
	store, _, _ := whisperModelCacheFixture(t)
	store.manifest.ManagedService.DataArtifacts[0].Path = "models/ggml-medium.bin.sha256"
	if _, err := store.preview(); err == nil || !strings.Contains(err.Error(), "conflicting selection") {
		t.Fatalf("shared path of a kept artifact was admitted: %v", err)
	}
}

func TestModelCacheSelectiveCanFinishInterruptedRemoval(t *testing.T) {
	store, _, now := whisperModelCacheFixture(t)
	if err := store.note(modelCacheEventStopped); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	if err := os.Remove(filepath.Join(store.root, "ggml-medium.bin")); err != nil {
		t.Fatal(err)
	}
	preview, err := store.preview()
	if want := modelCacheAllocation(t, store.root, "ggml-medium.bin.sha256"); err != nil || !preview.Eligible || preview.Bytes != want {
		t.Fatalf("leftover checksum was missed: %+v %v", preview, err)
	}
	if result, err := store.apply(preview); err != nil || !result.Removed {
		t.Fatalf("leftover checksum remains: %+v %v", result, err)
	}
	preview, err = store.preview()
	if err != nil || preview.Eligible || preview.Bytes != 0 {
		t.Fatalf("empty selection reported reclaimable: %+v %v", preview, err)
	}
}

func TestSelectiveModelCacheRequiresVersionedOwnerRoute(t *testing.T) {
	store, _, _ := whisperModelCacheFixture(t)
	if err := validateModelCacheOwnerRoute(store.manifest, "medium-model-cache", false); err == nil {
		t.Fatal("legacy whole-root route accepted a selective artifact entry")
	}
	entry := store.manifest.Storage.Entries["medium-model-cache"]
	entry.Reclaim.Command = modelCacheArtifactsOwnerCommand + " whisper"
	store.manifest.Storage.Entries["medium-model-cache"] = entry
	if err := validateModelCacheOwnerRoute(store.manifest, "medium-model-cache", true); err != nil {
		t.Fatalf("selective owner route rejected its entry: %v", err)
	}
	if err := validateModelCacheOwnerRoute(store.manifest, "medium-model-cache", false); err == nil {
		t.Fatal("legacy route accepted selective owner identity")
	}
	// Older binaries match only this exact legacy owner identity when they
	// record lifecycle activity. The new declaration cannot be marked by them.
	if entry.Reclaim.Command == modelCacheOwnerCommand+" whisper" {
		t.Fatal("fixture unexpectedly matches legacy lifecycle recorder")
	}
}

func TestModelCacheSelectiveUsageSurvivesUnrelatedManifestChanges(t *testing.T) {
	store, _, now := whisperModelCacheFixture(t)
	if err := store.note(modelCacheEventStopped); err != nil {
		t.Fatal(err)
	}
	*now = now.Add(31 * 24 * time.Hour)
	previous, err := store.preview()
	if err != nil || !previous.Eligible {
		t.Fatalf("initial preview = %+v, %v", previous, err)
	}

	store.manifest.ManagedService.DataArtifacts = append(store.manifest.ManagedService.DataArtifacts,
		resourcedeployment.ManagedServiceDataArtifact{Name: "new-variant", Path: "models/variant.bin"})
	current, err := store.preview()
	if err != nil || !current.Eligible || current.Snapshot == previous.Snapshot {
		t.Fatalf("unrelated addition lost usage or retained an obsolete snapshot: %+v, %v", current, err)
	}
	if result, err := store.apply(previous); err == nil || result.Removed {
		t.Fatalf("pre-change snapshot could still remove weights: %+v, %v", result, err)
	}

	for i := range store.manifest.ManagedService.DataArtifacts {
		artifact := &store.manifest.ManagedService.DataArtifacts[i]
		if artifact.Name == "medium-model" {
			artifact.SizeBytes++
		}
	}
	changed, err := store.preview()
	if err != nil || changed.Eligible || changed.Reason != "usage or model identity is unknown" {
		t.Fatalf("changed selected identity inherited usage: %+v, %v", changed, err)
	}
}

func TestModelCacheTierAcquisitionDoesNotRefreshOtherTier(t *testing.T) {
	fixture, _, _ := whisperModelCacheFixture(t)
	root := t.TempDir()
	t.Setenv("VROOLI_RESOURCE_STORAGE_ROOT", root)
	manifest := fixture.manifest

	medium, err := newModelCacheStore(manifest, "medium-model-cache")
	if err != nil {
		t.Fatal(err)
	}
	turbo, err := newModelCacheStore(manifest, "turbo-model-cache")
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []*modelCacheStore{medium, turbo} {
		relative, err := filepath.Rel(root, store.state)
		if err != nil || !filepath.IsLocal(relative) {
			t.Fatalf("fixture state escaped %s: %s (%v)", root, store.state, err)
		}
	}
	legacy := ModelCacheUsage{Event: modelCacheEventStopped, LastActivity: time.Unix(100, 0).UTC(), Content: turbo.usageContent()}
	if err := turbo.save(legacy); err != nil {
		t.Fatal(err)
	}
	declarations := selectDataArtifacts(manifest, "medium-model")
	if len(declarations) != 1 {
		t.Fatalf("unexpected medium declarations: %+v", declarations)
	}
	if err := noteModelCachesLocked(manifest, modelCacheEventInstalled, declarations); err != nil {
		t.Fatal(err)
	}
	acquired, err := medium.usage()
	if err != nil || acquired.Event != modelCacheEventInstalled || !medium.knownContent(acquired.Content) {
		t.Fatalf("selected tier did not record acquisition: %+v (%v)", acquired, err)
	}
	unrelated, err := turbo.usage()
	if err != nil || unrelated != legacy {
		t.Fatalf("unrelated tier refreshed: %+v (%v)", unrelated, err)
	}
}
