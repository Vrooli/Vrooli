package graphreconcile

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
)

func TestCompareVerdictPrecedenceAndDeterminism(t *testing.T) {
	ids := []string{"z", "a", "empty", "phantom", "missing"}
	built := map[string]bool{"z": true, "a": true, "empty": true, "phantom": true, "missing": true}
	got := Compare(ids,
		map[string][]string{"a": {"dep"}, "empty": {"dep"}, "phantom": {"dep"}, "missing": {"dep"}},
		map[string][]string{"a": {"dep"}, "phantom": {"dep"}, "missing": {"other"}},
		map[string][]string{"a": {"dep"}, "empty": {"dep"}, "phantom": {}, "missing": {}}, built, true)
	if got.Assets[0].AssetID != "a" || got.Assets[0].Verdict != Reconciled {
		t.Fatalf("unexpected sorted result: %#v", got.Assets)
	}
	want := map[string]Verdict{"a": Reconciled, "empty": ManifestEmpty, "phantom": PhantomEdge, "missing": UndeclaredInManifest, "z": Reconciled}
	for _, row := range got.Assets {
		if row.Verdict != want[row.AssetID] {
			t.Errorf("%s: got %s want %s", row.AssetID, row.Verdict, want[row.AssetID])
		}
	}
	if Compare([]string{"a"}, nil, nil, nil, map[string]bool{"a": true}, false).Assets[0].Verdict != ImportsUnavailable {
		t.Fatal("unavailable import source must be typed")
	}
}

// An asset the catalog declares but nobody has built has one dependency view,
// not three. It must not be reported as manifest drift, and that must hold
// even when the import graph is missing, because it is knowable without it.
func TestCompareSeparatesUnbuiltAssetsFromManifestDrift(t *testing.T) {
	catalog := map[string][]string{"built": {"dep"}, "unbuilt": {"dep"}}
	for _, importsAvailable := range []bool{true, false} {
		got := Compare([]string{"built", "unbuilt"}, catalog, nil, nil, map[string]bool{"built": true}, importsAvailable)
		verdicts := map[string]Verdict{}
		for _, row := range got.Assets {
			verdicts[row.AssetID] = row.Verdict
		}
		if verdicts["unbuilt"] != NotImplemented {
			t.Errorf("importsAvailable=%v: unbuilt asset verdict=%s", importsAvailable, verdicts["unbuilt"])
		}
		if verdicts["built"] == NotImplemented {
			t.Errorf("importsAvailable=%v: built asset must not report not-implemented", importsAvailable)
		}
	}
}

func TestCompareUnpinnedImport(t *testing.T) {
	got := Compare([]string{"asset"}, map[string][]string{"asset": {"catalog"}}, map[string][]string{"asset": {"manifest"}}, map[string][]string{"asset": {"import"}}, map[string]bool{"asset": true}, true)
	if got.Assets[0].Verdict != UnpinnedImport {
		t.Fatalf("got %#v", got.Assets[0])
	}
}

func TestLoadImplementationsIncludesLatestAndDraftDependencyLocks(t *testing.T) {
	libraryDir := t.TempDir()
	assetDir := filepath.Join(libraryDir, "components", "CollapsibleRegion")
	for _, version := range []string{"1.0.4", "1.0.5-draft.1"} {
		if err := os.MkdirAll(filepath.Join(assetDir, "versions", version), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	manifest := `{"catalogId":"motion.collapsible-region","libraryId":"react-component-library:CollapsibleRegion","latest":"1.0.4","draft":"1.0.5-draft.1"}`
	if err := os.WriteFile(filepath.Join(assetDir, "component.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	locks := map[string]string{
		"1.0.4":         `{"dependencies":[{"libraryId":"react-component-library:ClassMerge"}]}`,
		"1.0.5-draft.1": `{"dependencies":[{"libraryId":"react-component-library:ClassMerge"},{"libraryId":"react-component-library:Presence"}]}`,
	}
	for version, body := range locks {
		if err := os.WriteFile(filepath.Join(assetDir, "versions", version, "dependencies.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	implementations, err := loadImplementations(libraryDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(implementations) != 1 {
		t.Fatalf("implementation count = %d, want 1", len(implementations))
	}
	got := map[string]bool{}
	for _, dependency := range implementations[0].Dependencies {
		got[dependency] = true
	}
	for _, dependency := range []string{"react-component-library:ClassMerge", "react-component-library:Presence"} {
		if !got[dependency] {
			t.Errorf("dependency %q missing from release+draft pins: %#v", dependency, implementations[0].Dependencies)
		}
	}
}

func TestImportEdgesByAssetUsesSharedGraphProjection(t *testing.T) {
	report := &facts.CodeFactsReport{
		Target: &facts.TargetContext{RootPath: "/repo/ui/.graph-project"},
		Graphs: []*facts.LanguageGraph{
			{ParseUnit: &facts.ParseUnit{Id: "a", Language: "typescript", RootPath: "/repo/ui/.graph-project"}, Graph: &commonv1.CodeGraph{
				Nodes: []*commonv1.CodeGraphNode{{Id: "module", Path: "../../../library/components/a/versions/v1/index.ts"}, {Id: "dep", Path: "../../../library/components/b/versions/v2/index.ts"}},
				Edges: []*commonv1.CodeGraphEdge{{Kind: commonv1.EdgeKind_EDGE_KIND_IMPORT, FromNodeId: "module", ToNodeId: "dep"}},
			}},
			{ParseUnit: &facts.ParseUnit{Id: "b", Language: "typescript", RootPath: "/repo/ui/.graph-project"}, Graph: &commonv1.CodeGraph{
				Nodes: []*commonv1.CodeGraphNode{{Id: "module", Path: "../../../library/components/b/versions/v2/index.ts"}, {Id: "dep", Path: "../../../library/components/a/versions/v1/index.ts"}},
				Edges: []*commonv1.CodeGraphEdge{{Kind: commonv1.EdgeKind_EDGE_KIND_IMPORT, FromNodeId: "module", ToNodeId: "dep"}},
			}},
		},
	}
	assetForPath := func(source string) string {
		for strings.HasPrefix(source, "../") {
			source = strings.TrimPrefix(source, "../")
		}
		if strings.HasPrefix(source, "library/components/a/") {
			return "asset-a"
		}
		if strings.HasPrefix(source, "library/components/b/") {
			return "asset-b"
		}
		return ""
	}
	got := importEdgesByAsset(report, assetForPath)
	if len(got["asset-a"]) != 1 || got["asset-a"][0] != "asset-b" || len(got["asset-b"]) != 1 || got["asset-b"][0] != "asset-a" {
		t.Fatalf("projected import edges = %#v", got)
	}
}

// The extraction project is what makes the third dependency view exist at all.
// It regressed silently once by pointing at a directory with no tsconfig, so
// this asserts the two properties that made the old graph useless: it must
// reach the library corpus, and it must carry only published versions, because
// every version of an asset collapses onto one catalog ID.
func TestGraphSourceFilesCoverPublishedVersionsOnly(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	scenarioDir := filepath.Join(root, "scenarios", "react-component-library")
	libraryDir := filepath.Join(scenarioDir, "library")
	impls, err := loadImplementations(libraryDir)
	if err != nil {
		t.Fatal(err)
	}
	files, err := graphSourceFiles(libraryDir, filepath.Join(scenarioDir, "ui"), impls)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < len(impls) {
		t.Fatalf("resolved %d sources for %d implementations", len(files), len(impls))
	}
	published := map[string]bool{}
	for _, impl := range impls {
		for _, version := range []string{impl.Latest, impl.Draft} {
			if version = strings.TrimSpace(version); version != "" {
				published[path.Join("library", impl.Root, impl.Name, "versions", version)] = true
			}
		}
	}
	for _, file := range files {
		if !strings.HasPrefix(file, "../library/") {
			t.Fatalf("source escapes the library corpus: %s", file)
		}
		dir := path.Dir(strings.TrimPrefix(file, "../"))
		if !published[dir] {
			t.Fatalf("retired version entered the extraction project: %s", file)
		}
	}
}

func TestLiveReconcileReportsEveryCatalogAsset(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Reconcile(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := loadCatalog(filepath.Join(root, "scenarios", "react-component-library", "catalog"))
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Assets) != len(catalog) {
		t.Fatalf("assets=%d want catalog assets=%d", len(report.Assets), len(catalog))
	}
	if len(report.Distribution) == 0 {
		t.Fatal("empty verdict distribution")
	}
	for _, row := range report.Assets {
		if row.AssetID == "data-display.data-table" {
			found := false
			for _, edge := range row.CatalogEdges {
				if edge == "services.selection-store" {
					found = true
				}
			}
			if !found {
				t.Fatal("data table oracle edge missing")
			}
			if row.Verdict == ImportsUnavailable {
				return
			}
			// Any real verdict is acceptable here; which drift shape an asset
			// currently shows is corpus state, not gate behaviour. What must
			// never happen is ManifestEmpty, which is the vacuous answer this
			// gate returned for every asset while it still read the retired
			// `component.json.dependencies[]` field.
			if row.Verdict == ManifestEmpty {
				t.Fatalf("data table verdict=%s: the reconciler is reading a dependency record that no longer exists", row.Verdict)
			}
			return
		}
	}
	t.Fatal("data table row missing")
}

// The reconciler reads per-version locks. If it ever falls back to the retired
// manifest field again, every asset collapses to ManifestEmpty and the gate
// silently stops measuring anything — a green report that proves nothing.
func TestLiveReconcileIsNotUniformlyManifestEmpty(t *testing.T) {
	// The import view comes from the running code-facts scenario,
	// so this is a live check: without it every asset reads imports-unavailable.
	if os.Getenv("VROOLI_RCL_GRAPH_LIVE") == "" {
		t.Skip("set VROOLI_RCL_GRAPH_LIVE=1 with code-facts running to reconcile the live corpus")
	}
	root, err := filepath.Abs(filepath.Join("..", "..", "..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	report, err := Reconcile(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	measured := 0
	empty := 0
	for _, row := range report.Assets {
		switch row.Verdict {
		case ManifestEmpty:
			empty++
		case NotImplemented, ImportsUnavailable:
		default:
			measured++
		}
	}
	if measured == 0 {
		t.Fatalf("no implemented asset produced a measured verdict (manifest-empty=%d of %d): the dependency record the reconciler reads is missing", empty, len(report.Assets))
	}
}

func TestRootedFilesystemHelpersContainSymlinkAndTraversal(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.json"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := rootedReadFile(root, filepath.Join(root, "escape", "secret.json")); err == nil {
		t.Fatal("rooted read followed an escaping symlink")
	}
	if err := rootedWriteFile(root, filepath.Join(root, "escape", "written.json"), []byte("bad"), 0o600); err == nil {
		t.Fatal("rooted write followed an escaping symlink")
	}
	if err := rootedRemoveAll(root, filepath.Join(root, "..", filepath.Base(outside))); err == nil {
		t.Fatal("rooted remove accepted a traversal path")
	}
	if _, err := rootedMkdirTemp(root, outside, "outside-"); err == nil {
		t.Fatal("rooted temporary directory accepted an outside parent")
	}
}

func TestWriteGraphProjectCreatesAndRemovesRootedProject(t *testing.T) {
	uiDir := t.TempDir()
	project, err := writeGraphProject(uiDir, []string{"../library/components/Button/versions/1.0.0/Button.tsx"})
	if err != nil {
		t.Fatal(err)
	}
	data, err := rootedReadFile(uiDir, filepath.Join(project, "tsconfig.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "../library/components/Button/versions/1.0.0/Button.tsx") {
		t.Fatalf("project config omitted source path: %s", data)
	}
	if err := rootedRemoveAll(uiDir, project); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(project); !os.IsNotExist(err) {
		t.Fatalf("project cleanup error = %v", err)
	}
}
