package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/vrooli/internal/baselinefloor"
)

func writeFloorEngagement(t *testing.T, store *baselinefloor.Store, scenario, slug string, mode baselinefloor.Mode) {
	t.Helper()
	when := time.Now().UTC()
	if err := store.WriteManifest(baselinefloor.Manifest{Scenario: scenario, Slug: slug, Mode: mode, RestorePointPath: store.RestorePointPath(scenario, slug), CreatedAt: when, LastTouchedAt: when}); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
}

func TestFloorEngagementResolverShadowAndLive(t *testing.T) {
	store := baselinefloor.NewStore(t.TempDir())
	writeFloorEngagement(t, store, "demo", "abc", baselinefloor.ModeShadow)
	resolver := newFloorEngagementResolverWithStore(store)
	info, engaged, err := resolver.Engagement("demo")
	if err != nil || !engaged || info.RestorePointDir != store.RestorePointPath("demo", "abc") {
		t.Fatalf("shadow engagement = %+v, %v, %t", info, err, engaged)
	}

	liveStore := baselinefloor.NewStore(t.TempDir())
	writeFloorEngagement(t, liveStore, "demo", "abc", baselinefloor.ModeLive)
	_, engaged, err = newFloorEngagementResolverWithStore(liveStore).Engagement("demo")
	if err != nil || engaged {
		t.Fatalf("live engagement = engaged %t, err %v; want unsplit", engaged, err)
	}
}

func TestFloorEngagementResolverRejectsDuplicates(t *testing.T) {
	store := baselinefloor.NewStore(t.TempDir())
	writeFloorEngagement(t, store, "demo", "abc", baselinefloor.ModeShadow)
	writeFloorEngagement(t, store, "demo", "def", baselinefloor.ModeShadow)
	if _, _, err := newFloorEngagementResolverWithStore(store).Engagement("demo"); err == nil {
		t.Fatal("expected duplicate shadow engagement error")
	}
}

// The serving generation is the capture ID, so a recapture (start --replace)
// keeps CreatedAt but still gets a new serving tree. An engagement captured
// before capture records falls back to CreatedAt and is unfrozen.
func TestFloorEngagementResolverUsesCaptureIdentity(t *testing.T) {
	store := baselinefloor.NewStore(t.TempDir())
	writeFloorEngagement(t, store, "demo", "abc", baselinefloor.ModeShadow)
	resolver := newFloorEngagementResolverWithStore(store)
	legacy, engaged, err := resolver.Engagement("demo")
	if err != nil || !engaged || legacy.SharedSourcesFrozen || legacy.CaptureID != "" || legacy.Generation == "" {
		t.Fatalf("legacy engagement = %+v, %v", legacy, err)
	}

	record := baselinefloor.CaptureRecord{
		CaptureID:     "20261007T120000.000000000Z-abcd",
		SharedSources: baselinefloor.SharedSources{Status: baselinefloor.SharedSourcesFrozen, ProtoArtifactID: "art-1"},
	}
	if err := store.WriteCaptureRecord("demo", "abc", record); err != nil {
		t.Fatal(err)
	}
	info, _, err := resolver.Engagement("demo")
	if err != nil || info.Generation != record.CaptureID || !info.SharedSourcesFrozen || info.ProtoArtifactID != "art-1" {
		t.Fatalf("captured engagement = %+v, %v", info, err)
	}
	if info.Generation == legacy.Generation {
		t.Fatal("a capture must change the serving generation")
	}
}

func TestFloorEngagementMaterializesVersionedSharedSourceSnapshot(t *testing.T) {
	store := baselinefloor.NewStore(t.TempDir())
	writeFloorEngagement(t, store, "demo", "abc", baselinefloor.ModeShadow)
	id := "20261007T120000.000000000Z-abcd"
	if err := store.WriteCaptureRecord("demo", "abc", baselinefloor.CaptureRecord{
		CaptureID: id,
		SharedSources: baselinefloor.SharedSources{
			Status: baselinefloor.SharedSourcesFrozen, SnapshotID: id,
			Roots: []baselinefloor.SharedRoot{{Path: "packages/shared"}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(store.SharedSourcesSnapshotPath("demo", "abc", id), "packages/shared/source.ts")
	if err := os.MkdirAll(filepath.Dir(shared), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shared, []byte("export const source = 'refreshed';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "scenarios"), 0o755); err != nil {
		t.Fatal(err)
	}
	api := filepath.Join(store.RestorePointPath("demo", "abc"), "api/main.go")
	if err := os.MkdirAll(filepath.Dir(api), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(api, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	resolver := newFloorEngagementResolverWithStore(store)
	info, engaged, err := resolver.Engagement("demo")
	if err != nil || !engaged {
		t.Fatalf("engagement: info=%+v engaged=%t err=%v", info, engaged, err)
	}
	serving, err := resolver.MaterializeServingSource("demo", info, repo)
	if err != nil {
		t.Fatalf("materialize: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(filepath.Dir(filepath.Dir(serving)), "packages/shared/source.ts"))
	if err != nil || string(got) != "export const source = 'refreshed';\n" {
		t.Fatalf("versioned shared source = %q err=%v", got, err)
	}
}

func TestFloorEngagementResolverLocatesServingGenerationWithoutMaterializing(t *testing.T) {
	store := baselinefloor.NewStore(t.TempDir())
	writeFloorEngagement(t, store, "demo", "goal", baselinefloor.ModeShadow)
	resolver := newFloorEngagementResolverWithStore(store)
	info, engaged, err := resolver.Engagement("demo")
	if err != nil || !engaged {
		t.Fatalf("engagement = %+v, engaged=%v err=%v", info, engaged, err)
	}

	location, err := resolver.ServingSourceLocation("demo", info, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wantRoot := filepath.Join(store.ServingBasePath("demo", "goal"), baselinefloor.ServingGenerationKey(info.Generation))
	if location.RepoRoot != wantRoot || location.ScenarioDir != baselinefloor.ServingScenarioDir(wantRoot, "demo") {
		t.Fatalf("serving location = %+v, want root %q", location, wantRoot)
	}
	if _, err := os.Stat(location.RepoRoot); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("read-only source lookup created serving tree or returned unexpected stat error: %v", err)
	}
}
