package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeManifest(t *testing.T, root, kind, name, manifest string) {
	t.Helper()
	dir := filepath.Join(root, "scenarios", "react-component-library", "library", kind, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "component.json"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestManifestUniquenessNamesEveryOwnerOfASharedIdentity(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "components", "FullPageDrawer", `{"libraryId":"react-component-library:FullPageDrawer","catalogId":"overlays.full-page-drawer","displayName":"FullPageDrawer","latest":"1.0.0"}`)
	writeManifest(t, root, "components", "DrawerShell", `{"libraryId":"react-component-library:DrawerShell","catalogId":"overlays.full-page-drawer","displayName":"FullPageDrawer","latest":"1.0.0"}`)
	writeManifest(t, root, "components", "Card", `{"libraryId":"react-component-library:Card","catalogId":"primitives.card","displayName":"Card","latest":"1.0.0"}`)
	result, err := ValidateManifestUniqueness(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	// Two owners, two shared fields: four findings, none for Card.
	if len(result.Findings) != 4 {
		t.Fatalf("expected 4 findings, got %+v", result.Findings)
	}
	for _, finding := range result.Findings {
		if finding.Code != "catalog.manifest_identity_duplicate" || strings.Contains(finding.File, "/Card/") {
			t.Fatalf("unexpected finding %+v", finding)
		}
		if !strings.Contains(finding.Message, "DrawerShell") || !strings.Contains(finding.Message, "FullPageDrawer") {
			t.Fatalf("finding must name every owner: %s", finding.Message)
		}
	}
}

func TestManifestUniquenessScopesFindingsButNotTheSearch(t *testing.T) {
	root := t.TempDir()
	writeManifest(t, root, "components", "One", `{"libraryId":"react-component-library:One","catalogId":"controls.one","displayName":"Same","latest":"1.0.0"}`)
	writeManifest(t, root, "components", "Two", `{"libraryId":"react-component-library:Two","catalogId":"controls.two","displayName":"Same","latest":"1.0.0"}`)
	result, err := ValidateManifestUniqueness(Scope{Root: root, Assets: []string{"controls.two"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Findings) != 1 || !strings.Contains(result.Findings[0].File, "/Two/") {
		t.Fatalf("a one-asset check must still see the other owner but report only its own manifest: %+v", result.Findings)
	}
}
