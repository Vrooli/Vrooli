package profiles

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func writeScenario(t *testing.T, dir, serviceJSON string, withElectron bool) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".vrooli", "service.json"), []byte(serviceJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if withElectron {
		if err := os.MkdirAll(filepath.Join(dir, "platforms", "electron"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProfileTablesMatchConceptDocument(t *testing.T) {
	require.Len(t, WebPublicV1.Targets, 11)
	require.Equal(t, "ui/public/public", WebPublicV1.Root)
	og, ok := targetByID(WebPublicV1, "og-image")
	require.True(t, ok)
	require.Equal(t, 1200, og.Width)
	require.Equal(t, 630, og.Height)
	require.Equal(t, VariantSocialCard, og.Variant)
	mask, ok := targetByID(WebPublicV1, "maskable-512")
	require.True(t, ok)
	require.Equal(t, VariantMaskable, mask.Variant)
	require.Equal(t, WiringManifestMaskable, mask.Wiring)
	require.Len(t, ElectronV1.Targets, 10)
	ico, ok := targetByID(ElectronV1, "ico")
	require.True(t, ok)
	require.Equal(t, "ico", ico.Format)
	require.Equal(t, []int{16, 24, 32, 48, 64, 128, 256}, ico.Sizes)
}

func TestResolveReturnsBothProfilesWhenElectronExists(t *testing.T) {
	dir := t.TempDir()
	writeScenario(t, dir, `{"branding":{"brand":"aquila","targets":["web-public-v1","electron-v1"]}}`, true)
	got, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "web-public-v1" || got[1].ID != "electron-v1" {
		t.Fatalf("resolved = %+v", got)
	}
}

func TestResolveDropsElectronWithoutDir(t *testing.T) {
	dir := t.TempDir()
	writeScenario(t, dir, `{"branding":{"brand":"aquila","targets":["web-public-v1","electron-v1"]}}`, false)
	got, err := Resolve(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].ID != "web-public-v1" {
		t.Fatalf("resolved = %+v", got)
	}
}

func TestResolveErrorsWithoutBranding(t *testing.T) {
	dir := t.TempDir()
	writeScenario(t, dir, `{"service":{"name":"x"}}`, false)
	if _, err := Resolve(dir); err == nil {
		t.Fatal("expected ErrNoBranding")
	}
}

func targetByID(p Profile, id string) (Target, bool) {
	for _, t := range p.Targets {
		if t.ID == id {
			return t, true
		}
	}
	return Target{}, false
}
func TestStoreProfileKeepsShopArtOutsidePublicAssets(t *testing.T) {
	profile, ok := ByID("store-v1")
	if !ok || profile.Root != "platforms/store/assets" {
		t.Fatal(profile)
	}
	want := map[string][2]int{"app-store": {1024, 1024}, "play": {512, 512}, "play-feature": {1024, 500}, "android-maskable": {512, 512}, "windows-tile": {300, 300}, "chrome": {128, 128}}
	for _, target := range profile.Targets {
		if target.Format != "png" || target.Wiring != WiringNone || want[target.ID] != [2]int{target.Width, target.Height} {
			t.Fatal(target)
		}
		delete(want, target.ID)
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
}
