package scenario

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	repocontract "github.com/vrooli/repo-contract-go"
	testkitgo "github.com/vrooli/repo-contract-go/repocontracttest"
)

func writeApp(t *testing.T, dir, description string, packaged bool) {
	t.Helper()
	config := filepath.Join(dir, ".vrooli")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"service":{"name":"alpha","description":"` + description + `"}}`
	if err := os.WriteFile(filepath.Join(config, "service.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if packaged {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(repocontract.AppPackageMarker)), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func pointAt(t *testing.T, appDir, app, current, previous string) {
	t.Helper()
	data, err := json.Marshal(repocontract.NewAppPointer(app, current, previous))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, repocontract.AppPointerFile), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWhichCopyOfAnAppRuns(t *testing.T) {
	const bundled, added, own = "came with Vrooli", "added", "made here"
	cases := []struct {
		name        string
		arrange     func(t *testing.T, root, appDir string)
		origin      repocontract.AppOrigin
		description string
		packaged    bool
		shadows     bool
		missing     bool
	}{
		{name: "only the bundled copy", origin: repocontract.AppBundled, description: bundled,
			arrange: func(t *testing.T, root, _ string) {
				writeApp(t, filepath.Join(root, "scenarios", "alpha"), bundled, false)
			}},
		{name: "only an added package", origin: repocontract.AppAdded, description: added, packaged: true,
			arrange: func(t *testing.T, _, appDir string) {
				writeApp(t, filepath.Join(appDir, "1.0.0"), added, true)
				pointAt(t, appDir, "alpha", "1.0.0", "")
			}},
		{name: "an added package wins over the bundled copy", origin: repocontract.AppAdded, description: added, packaged: true, shadows: true,
			arrange: func(t *testing.T, root, appDir string) {
				writeApp(t, filepath.Join(root, "scenarios", "alpha"), bundled, false)
				writeApp(t, filepath.Join(appDir, "1.0.0"), added, true)
				pointAt(t, appDir, "alpha", "1.0.0", "")
			}},
		{name: "a folder a person made", origin: repocontract.AppOwn, description: own,
			arrange: func(t *testing.T, _, appDir string) { writeApp(t, appDir, own, false) }},
		{name: "an own folder never replaces a bundled app", origin: repocontract.AppBundled, description: bundled,
			arrange: func(t *testing.T, root, appDir string) {
				writeApp(t, filepath.Join(root, "scenarios", "alpha"), bundled, false)
				writeApp(t, appDir, own, false)
			}},
		{name: "a release nobody switched to is not used", missing: true,
			arrange: func(t *testing.T, _, appDir string) { writeApp(t, filepath.Join(appDir, "2.0.0"), added, true) }},
		{name: "a damaged pointer falls back to the bundled copy", origin: repocontract.AppBundled, description: bundled,
			arrange: func(t *testing.T, root, appDir string) {
				writeApp(t, filepath.Join(root, "scenarios", "alpha"), bundled, false)
				writeApp(t, filepath.Join(appDir, "1.0.0"), added, true)
				pointAt(t, appDir, "alpha", "../../elsewhere", "")
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root, home := newScenarioRepoFixture(t), t.TempDir()
			appDir := filepath.Join(home, ".vrooli", "apps", "alpha")
			if err := os.MkdirAll(appDir, 0o755); err != nil {
				t.Fatal(err)
			}
			tc.arrange(t, root, appDir)

			item, err := LoadFrom(root, home, "alpha", SandboxEnv{})
			report, reportErr := DiscoverReportFrom(root, home, SandboxEnv{})
			if reportErr != nil {
				t.Fatal(reportErr)
			}
			if tc.missing {
				if !errors.Is(err, ErrNotFound) || len(report.Items) != 0 {
					t.Fatalf("load = %+v, %v; listed %d; want nothing", item, err, len(report.Items))
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if item.Origin != tc.origin || item.Manifest.Service.Description != tc.description || item.Packaged != tc.packaged || (item.Shadowed != "") != tc.shadows {
				t.Fatalf("got origin %q, %q, packaged %v, shadows %q", item.Origin, item.Manifest.Service.Description, item.Packaged, item.Shadowed)
			}
			if len(report.Items) != 1 || report.Items[0].Path != item.Path {
				t.Fatalf("the list and the loader disagree: %+v", report)
			}
		})
	}
}

func TestAnAddedAppSurvivesAVrooliUpdate(t *testing.T) {
	home := t.TempDir()
	appDir := filepath.Join(home, ".vrooli", "apps", "alpha")
	writeApp(t, filepath.Join(appDir, "1.0.0"), "added", true)
	pointAt(t, appDir, "alpha", "1.0.0", "")

	before := newScenarioRepoFixture(t)
	after := newScenarioRepoFixture(t) // Vrooli's own folder is replaced whole.
	for _, root := range []string{before, after} {
		item, err := LoadFrom(root, home, "alpha", SandboxEnv{})
		if err != nil || item.Path != filepath.Join(appDir, "1.0.0") {
			t.Fatalf("added app at %s: %+v, %v", root, item.Path, err)
		}
	}
}

func TestOneDamagedAppCostsOneRow(t *testing.T) {
	root, home := newScenarioRepoFixture(t), t.TempDir()
	testkitgo.WriteScenarioStub(t, root, "scenarios", "beta")
	appDir := filepath.Join(home, ".vrooli", "apps", "alpha")
	writeApp(t, filepath.Join(appDir, "1.0.0"), "added", true)
	pointAt(t, appDir, "alpha", "missing-release", "")

	report, err := DiscoverReportFrom(root, home, SandboxEnv{})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Items) != 1 || report.Items[0].Slug != "beta" || len(report.Failures) != 1 || report.Failures[0].Name != "alpha" {
		t.Fatalf("items %+v, failures %+v", report.Items, report.Failures)
	}
}
