package uimanifest

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// writeFile is a tiny helper that fails the test on error.
func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

const validManifest = `{
  "contract": {
    "kind": "scenario-ui",
    "schema": "scenario-ui-manifest/v1",
    "template": "react-vite"
  },
  "slots": {
    "layout-nav": {
      "dir": "ui/src/layout",
      "pathPattern": "{dir}/{ComponentName}.tsx"
    },
    "shared-component": {
      "dir": "ui/src/components"
    }
  },
  "defaults": {"slot": "shared-component"},
  "routes": ["/", "/reports/:id"]
}`

const validServiceJSON = `{
  "service": {"id": "demo"},
  "generation": {"template": {"id": "react-vite", "version": "0.1.0"}}
}`

func setupRepo(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "templates", "scenarios", "react-vite", "ui", "manifest.json"), validManifest)
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), validServiceJSON)
	return root
}

func TestLoad_Happy(t *testing.T) {
	root := setupRepo(t)
	l := NewFSLoader(root)
	mf, err := l.Load("demo")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if mf.Contract.Kind != "scenario-ui" || mf.Contract.Schema != "scenario-ui-manifest/v1" {
		t.Fatalf("unexpected contract: %+v", mf.Contract)
	}
	if len(mf.Slots) != 2 {
		t.Fatalf("expected 2 slots, got %d", len(mf.Slots))
	}
	slot, ok := mf.LookupSlot("layout-nav")
	if !ok {
		t.Fatal("layout-nav slot missing")
	}
	if slot.Dir != "ui/src/layout" {
		t.Fatalf("unexpected dir: %q", slot.Dir)
	}
	if mf.Defaults.Slot != "shared-component" {
		t.Fatalf("unexpected default slot: %q", mf.Defaults.Slot)
	}
	if got := mf.Routes; len(got) != 2 || got[0] != "/" || got[1] != "/reports/:id" {
		t.Fatalf("routes = %#v, want declared application paths", got)
	}
}

func TestLoad_TemplateScenarioPath(t *testing.T) {
	root := setupRepo(t)
	mf, err := NewFSLoader(root).Load("../templates/scenarios/react-vite")
	if err != nil {
		t.Fatalf("Load template scenario path: %v", err)
	}
	if mf.Contract.Template != "react-vite" {
		t.Fatalf("unexpected template contract: %+v", mf.Contract)
	}
}

func TestLoad_ScenarioMissing(t *testing.T) {
	root := setupRepo(t)
	l := NewFSLoader(root)
	_, err := l.Load("does-not-exist")
	var notFound ErrScenarioNotFound
	if !errors.As(err, &notFound) {
		t.Fatalf("expected ErrScenarioNotFound, got %T: %v", err, err)
	}
}

func TestLoad_TemplateNotDeclared(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), `{"service":{"id":"demo"}}`)
	l := NewFSLoader(root)
	_, err := l.Load("demo")
	var notDeclared ErrTemplateNotDeclared
	if !errors.As(err, &notDeclared) {
		t.Fatalf("expected ErrTemplateNotDeclared, got %T: %v", err, err)
	}
}

func TestLoad_TemplateManifestMissing(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), validServiceJSON)
	// No templates/scenarios/react-vite/ui/manifest.json
	l := NewFSLoader(root)
	_, err := l.Load("demo")
	var missing ErrTemplateManifestMissing
	if !errors.As(err, &missing) {
		t.Fatalf("expected ErrTemplateManifestMissing, got %T: %v", err, err)
	}
}

func TestLoad_InvalidContract(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), validServiceJSON)
	writeFile(t, filepath.Join(root, "templates", "scenarios", "react-vite", "ui", "manifest.json"), `{
		"contract": {"kind": "wrong", "schema": "scenario-ui-manifest/v1"},
		"slots": {"x": {"dir": "ui"}}
	}`)
	l := NewFSLoader(root)
	_, err := l.Load("demo")
	var invalid ErrInvalidManifest
	if !errors.As(err, &invalid) {
		t.Fatalf("expected ErrInvalidManifest, got %T: %v", err, err)
	}
}

func TestLoad_NoSlots(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), validServiceJSON)
	writeFile(t, filepath.Join(root, "templates", "scenarios", "react-vite", "ui", "manifest.json"), `{
		"contract": {"kind": "scenario-ui", "schema": "scenario-ui-manifest/v1"},
		"slots": {}
	}`)
	l := NewFSLoader(root)
	_, err := l.Load("demo")
	var invalid ErrInvalidManifest
	if !errors.As(err, &invalid) {
		t.Fatalf("expected ErrInvalidManifest, got %T: %v", err, err)
	}
}

func TestLoad_SlotMissingDir(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), validServiceJSON)
	writeFile(t, filepath.Join(root, "templates", "scenarios", "react-vite", "ui", "manifest.json"), `{
		"contract": {"kind": "scenario-ui", "schema": "scenario-ui-manifest/v1"},
		"slots": {"broken": {"description": "no dir"}}
	}`)
	l := NewFSLoader(root)
	_, err := l.Load("demo")
	var invalid ErrInvalidManifest
	if !errors.As(err, &invalid) {
		t.Fatalf("expected ErrInvalidManifest, got %T: %v", err, err)
	}
}

func TestLoadV2MergesScenarioOverlay(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "templates", "scenarios", "react-vite", "ui", "manifest.json"), `{"contract":{"kind":"scenario-ui","schema":"scenario-ui-manifest/v2","template":"react-vite"},"targets":["react-vite"],"slotCoverage":"full","slots":{"shared-component":{"dir":"ui/src/components"},"service":{"dir":"ui/src/services"}},"defaults":{"slot":"shared-component"}}`)
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "service.json"), validServiceJSON)
	writeFile(t, filepath.Join(root, "scenarios", "demo", ".vrooli", "ui-manifest.json"), `{"contract":{"kind":"scenario-ui","schema":"scenario-ui-manifest/v2"},"slots":{"service":{"dir":"ui/src/domain-services"}}}`)
	mf, err := LoadAt(filepath.Join(root, "scenarios", "demo"))
	if err != nil {
		t.Fatal(err)
	}
	if mf.Contract.Schema != "scenario-ui-manifest/v2" || mf.SlotCoverage != "full" {
		t.Fatalf("manifest = %+v", mf)
	}
	service, ok := mf.LookupSlot("service")
	if !ok || service.Dir != "ui/src/domain-services" {
		t.Fatalf("overlay did not win: %+v", service)
	}
}

func TestLoadMergesShellDeclarationFromScenarioOverlay(t *testing.T) {
	root := t.TempDir()
	template := `{"contract":{"kind":"scenario-ui","schema":"scenario-ui-manifest/v2","template":"react-vite"},"slots":{"page":{"dir":"ui/pages"}},"shell":{"archetype":"console","asset":"BaseShell","entry":"ui/BaseShell.tsx","export":"BaseShell"}}`
	writeFile(t, filepath.Join(root, "templates/scenarios/react-vite/ui/manifest.json"), template)
	writeFile(t, filepath.Join(root, "scenarios/demo/.vrooli/service.json"), validServiceJSON)
	writeFile(t, filepath.Join(root, "scenarios/demo/.vrooli/ui-manifest.json"), `{"shell":{"entry":"ui/ScenarioShell.tsx"}}`)
	mf, err := LoadAt(filepath.Join(root, "scenarios", "demo"))
	if err != nil {
		t.Fatal(err)
	}
	want := ShellDeclaration{Archetype: "console", Asset: "BaseShell", Entry: "ui/ScenarioShell.tsx", Export: "BaseShell"}
	if mf.Shell != want {
		t.Fatalf("shell = %+v, want %+v", mf.Shell, want)
	}
}

func TestLoadScenarioManifestCarriesShell(t *testing.T) {
	root := setupRepo(t)
	writeFile(t, filepath.Join(root, "scenarios/demo/ui/manifest.json"), `{"contract":{"kind":"scenario-ui","schema":"scenario-ui-manifest/v2"},"slots":{"page":{"dir":"ui/pages"}},"shell":{"asset":"AppShell","entry":"ui/AppShell.tsx","export":"ScenarioShell"}}`)
	mf, err := NewFSLoader(root).Load("demo")
	if err != nil {
		t.Fatal(err)
	}
	if mf.Shell.Asset != "AppShell" || mf.Shell.Entry != "ui/AppShell.tsx" || mf.Shell.Export != "ScenarioShell" {
		t.Fatalf("shell = %+v", mf.Shell)
	}
	writeFile(t, filepath.Join(root, "scenarios/demo/ui/manifest.json"), `{"contract":{"kind":"scenario-ui","schema":"scenario-ui-manifest/v2"},"slots":{"page":{"dir":"ui/pages"}},"shell":{"entry":"../outside.tsx"}}`)
	if _, err := NewFSLoader(root).Load("demo"); err == nil {
		t.Fatal("expected unsafe shell entry to be rejected")
	}
}
