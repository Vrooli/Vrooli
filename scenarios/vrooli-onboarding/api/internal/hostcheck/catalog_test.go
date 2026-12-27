package hostcheck

import (
	"runtime"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
)

func TestHostManifestCatalogReadsDirectoryOnceAndPreservesFirstMatch(t *testing.T) {
	root := t.TempDir()
	directory := filepath.Join(root, "internal", "tools")
	for name, body := range map[string]string{
		"a-first":  `{"name":"shared","description":"first"}`,
		"b-second": `{"name":"shared","description":"second"}`,
		"c-other":  `{"name":"other","description":"other tool"}`,
	} {
		path := filepath.Join(directory, name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(path, "tool.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	readDirs := 0
	readFiles := 0
	items, err := hostItemsWithIO(root, "tools", map[string]Requirement{
		"other":  {Name: "other", Required: true},
		"shared": {Name: "shared", Required: false},
	}, map[string]installation.OptInChoice{"shared": {OptedIn: boolPointer(true)}}, func(path string) ([]os.DirEntry, error) {
		readDirs++
		return os.ReadDir(path)
	}, func(path string) ([]byte, error) {
		readFiles++
		return os.ReadFile(path)
	})
	if err != nil {
		t.Fatal(err)
	}
	if readDirs != 1 {
		t.Fatalf("catalog directory reads = %d, want one", readDirs)
	}
	if readFiles != 3 {
		t.Fatalf("manifest reads = %d, want one per scanned catalog entry", readFiles)
	}

	if len(items) != 2 || items[0].Name != "other" || items[1].Name != "shared" {
		t.Fatalf("items = %+v, want sorted catalog projection", items)
	}
	if items[1].Description != "first" || items[1].Status != "opted_in" {
		t.Fatalf("duplicate catalog identity projection = %+v, want first manifest with opted-in state", items[1])
	}
}

func boolPointer(value bool) *bool { return &value }

func TestHostItemsDoNotRequireCatalogForEmptyRequirementSet(t *testing.T) {
	called := false
	items, err := hostItemsWithIO("/absent", "safeguards", nil, nil, func(string) ([]os.DirEntry, error) {
		called = true
		return nil, os.ErrNotExist
	}, os.ReadFile)
	if err != nil {
		t.Fatalf("empty requirement projection error = %v", err)
	}
	if called || len(items) != 0 {
		t.Fatalf("empty projection read catalog=%v items=%v, want no read and empty result", called, items)
	}
}

func TestUnreadableToolFileNamesItsReason(t *testing.T) {
	root := t.TempDir()
	testutil.Write(t, filepath.Join(root, "internal", "tools", "good", "tool.json"), `{"name":"good","commands":["sh"]}`)
	testutil.Write(t, filepath.Join(root, "internal", "tools", "bad-one", "tool.json"), `{"name":`)
	items, err := hostItems(root, "tools", map[string]Requirement{
		"good":    {Name: "good", Required: true},
		"bad_one": {Name: "bad_one", Required: true},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Status != NotKnown || items[0].NotKnown != "its file is not valid" || items[1].Status != "required" {
		t.Fatalf("items = %+v", items)
	}
}

func TestSafeguardListingCarriesItsPlainWords(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "internal", "safeguards", "made-up")
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"name":"made_up","description":"technical","plain":{"name":"A quiet night","line":"You sleep without being woken."}}`
	if err := os.WriteFile(filepath.Join(path, "safeguard.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	items, err := hostItems(root, "safeguards", map[string]Requirement{"made_up": {Name: "made_up", Required: true}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, listed, err := hostRequirementsToDomain(root, Requirements{Safeguards: items})
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].PlainName != "A quiet night" || listed[0].PlainLine != "You sleep without being woken." {
		t.Fatalf("listing = %+v, want the safeguard's plain name and line", listed)
	}
}

func TestInspectHostReadinessBranches(t *testing.T) {
	if got := InspectTool(testItem("optional", "optional")); got.Status != "deferred" {
		t.Fatalf("unselected tool = %#v", got)
	}
	unsupported := testItem("unsupported", "opted_in")
	unsupported.Platforms = []string{"not-this-platform"}
	if got := InspectTool(unsupported); got.Status != "not_applicable" {
		t.Fatalf("unsupported tool = %#v", got)
	}
	noCommand := testItem("no-command", "required")
	noCommand.Platforms = []string{runtime.GOOS}
	if got := InspectTool(noCommand); got.Status != "unsupported" {
		t.Fatalf("commandless tool = %#v", got)
	}
	missing := testItem("missing", "required")
	missing.Commands = []string{"vrooli-test-missing"}
	if got := InspectTool(missing); got.Status != "missing" {
		t.Fatalf("missing tool = %#v", got)
	}
	ready := testItem("ready", "required")
	ready.Commands = []string{"true"}
	if got := InspectTool(ready); got.Status != "ready" {
		t.Fatalf("ready tool = %#v", got)
	}

	root := t.TempDir()
	if got := InspectSafeguard(root, testItem("optional", "optional")); got.Status != "deferred" {
		t.Fatalf("unselected safeguard = %#v", got)
	}
	unsupportedSafeguard := testItem("unsupported", "required")
	unsupportedSafeguard.Platforms = []string{"not-this-platform"}
	if got := InspectSafeguard(root, unsupportedSafeguard); got.Status != "not_applicable" {
		t.Fatalf("unsupported safeguard = %#v", got)
	}
	missingSafeguard := testItem("missing", "required")
	missingSafeguard.Platforms = []string{runtime.GOOS}
	if got := InspectSafeguard(root, missingSafeguard); got.Status != NotKnown {
		t.Fatalf("missing manifest safeguard = %#v", got)
	}
	manifestDir := filepath.Join(root, "internal", "safeguards", "safe")
	if err := os.MkdirAll(manifestDir, 0o755); err != nil {
		t.Fatal(err)
	}
	verified := filepath.Join(root, "verified")
	manifest := `{"name":"safe","verificationCheck":{"files":["` + verified + `"]}}`
	if err := os.WriteFile(filepath.Join(manifestDir, "safeguard.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	safe := testItem("safe", "required")
	safe.Platforms = []string{runtime.GOOS}
	if got := InspectSafeguard(root, safe); got.Status != "missing" {
		t.Fatalf("unapplied safeguard = %#v", got)
	}
	if err := os.WriteFile(verified, []byte("ok"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := InspectSafeguard(root, safe); got.Status != "ready" {
		t.Fatalf("verified safeguard = %#v", got)
	}
	if err := os.WriteFile(filepath.Join(manifestDir, "safeguard.json"), []byte(`{"name":"safe","verificationCheck":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := InspectSafeguard(root, safe); got.Status != "unsupported" {
		t.Fatalf("probe-less safeguard = %#v", got)
	}
}

func testItem(name, status string) Item {
	return Item{Requirement: Requirement{Name: name}, Status: status}
}
