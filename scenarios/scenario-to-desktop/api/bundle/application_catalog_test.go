package bundle

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	bundlemanifest "github.com/vrooli/vrooli/scenarios/scenario-to-desktop/runtime/manifest"
)

func TestApplicationCatalogBuildBindsOnlySelectedAPI(t *testing.T) {
	pin := strings.Repeat("d", 64)
	config := &bundlemanifest.BuildConfig{Type: "go", Args: []string{"-mod=readonly"}}
	m := &bundlemanifest.Manifest{DesktopLayoutSHA256: pin, Services: []bundlemanifest.Service{
		{ID: "peer--api", Build: config}, {ID: "api", Build: config},
	}}
	p := NewPackager()
	if err := p.bindApplicationBuild(m); err != nil {
		t.Fatal(err)
	}
	if p.runtimeBuilder.(*defaultRuntimeBuilder).desktopLayout != pin {
		t.Fatal("runtime missed the catalog pin")
	}
	if !slices.Equal(m.Services[1].Build.Args, []string{"-mod=readonly", "-ldflags", "-s -w -X github.com/vrooli/vrooli/internal/applist.DesktopLayoutSHA256=" + pin}) {
		t.Fatalf("wrong owner flags %q", m.Services[1].Build.Args)
	}
	if !slices.Equal(config.Args, []string{"-mod=readonly"}) || m.Services[0].Build != config {
		t.Fatal("mutated an unrelated service")
	}
	if err := p.bindApplicationBuild(m); err == nil {
		t.Fatal("accepted duplicate linker flags")
	}
	m.Services = m.Services[:1]
	if err := p.bindApplicationBuild(m); err == nil {
		t.Fatal("a peer cannot own the catalog")
	}
}

func TestApplicationCatalogOwnsLinkerOptions(t *testing.T) {
	for _, option := range []string{"-ldflags", "--ldflags", "-ldflags=-s", "--ldflags=-s"} {
		config := &bundlemanifest.BuildConfig{Type: "go", Args: []string{"-mod=readonly", option}}
		m := &bundlemanifest.Manifest{DesktopLayoutSHA256: strings.Repeat("1", 64), Services: []bundlemanifest.Service{{ID: "api", Build: config}}}
		if err := NewPackager().bindApplicationBuild(m); err == nil {
			t.Errorf("allowed scenario-supplied linker option %s to compete with the catalog", option)
		}
	}
}

func TestApplicationCatalogRefusesMixedTargetsOrStaleStages(t *testing.T) {
	manifest := &bundlemanifest.Manifest{DesktopLayoutSHA256: strings.Repeat("1", 64)}
	p := NewPackager()
	root, stage := t.TempDir(), t.TempDir()
	if _, err := p.prepareApplicationCatalog(manifest, []string{"linux-amd64", "windows-amd64"}, root, stage); err == nil || !strings.Contains(err.Error(), "one target") {
		t.Fatal("accepted multiple target selection")
	}
	if _, err := p.prepareApplicationCatalog(manifest, []string{"windows-amd64"}, root, stage); err == nil || !strings.Contains(err.Error(), "verify application") {
		t.Fatal("accepted missing catalog")
	}
	if err := os.WriteFile(filepath.Join(stage, "stale.txt"), []byte("prior build"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.prepareApplicationCatalog(manifest, []string{"windows-amd64"}, root, stage); err == nil || !strings.Contains(err.Error(), "clean staging") {
		t.Fatal("accepted stale content")
	}
}

func TestDesktopLanguagesPreserveApplicationAndInstaller(t *testing.T) {
	for _, tc := range []struct {
		title   string
		locales []string
		reject  bool
	}{
		{"builder default", nil, false},
		{"languages from selected applications", []string{"ar", "en-US", "ja"}, false},
		{"invalid locale", []string{"../en-US"}, true},
	} {
		t.Run(tc.title, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "bundle"), 0700); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(bundlemanifest.Manifest{ElectronLanguages: tc.locales})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "bundle", "bundle.json"), raw, 0600); err != nil {
				t.Fatal(err)
			}
			pkg := filepath.Join(dir, "package.json")
			if err := os.WriteFile(pkg, []byte("{\"build\":{\"nsis\":{\"license\":\"assets/license.txt\"}}}"), 0600); err != nil {
				t.Fatal(err)
			}
			err = ConfigureBundlePackage(dir)
			if (err != nil) != tc.reject {
				t.Fatalf("unexpected builder result: %v", err)
			}
			if err != nil {
				return
			}
			var got struct {
				Build struct {
					ElectronLanguages []string
					NSIS              map[string]string
				}
			}
			data, err := os.ReadFile(pkg)
			if err != nil || json.Unmarshal(data, &got) != nil {
				t.Fatal("invalid package")
			}
			if !slices.Equal(got.Build.ElectronLanguages, tc.locales) || len(got.Build.NSIS) != 1 || got.Build.NSIS["license"] != "assets/license.txt" {
				t.Fatalf("unexpected builder policy: %+v", got.Build)
			}
		})
	}
}
