package contractscan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	repocontract "github.com/vrooli/repo-contract-go"
	repocontracttest "github.com/vrooli/repo-contract-go/repocontracttest"
	"os"
	"path/filepath"
	"testing"
)

func fixtureProgramRuntimeExport(t *testing.T, root string) {
	t.Helper()
	source := []byte("manifest fixture")
	if err := os.MkdirAll(filepath.Join(root, "scenarios/program-runtime/.vrooli/generated"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios/program-runtime/manifest.json"), source, 0644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(source)
	sources := map[string]string{"scenarios/program-runtime/manifest.json": "sha256:" + hex.EncodeToString(sum[:]), "scenarios/program-runtime/optional-manifest.json": "missing"}
	sourceBytes, _ := json.Marshal(sources)
	sourceSum := sha256.Sum256(sourceBytes)
	rows := []admittedBoundary{{ID: "bind-a", Provenance: "program-runtime-admitted-capability", Caller: "program-runtime", Target: "peer", Service: "peer.v1.Service", Method: "Read", RequestType: "peer.v1.ReadRequest", ResponseType: "peer.v1.ReadResponse"}, {ID: "bind-b", Provenance: "program-runtime-admitted-capability", Caller: "program-runtime", Target: "peer", Service: "peer.v1.Service", Method: "Read", RequestType: "peer.v1.ReadRequest", ResponseType: "peer.v1.ReadResponse"}}
	rowsBytes, _ := json.Marshal(rows)
	rowSum := sha256.Sum256(rowsBytes)
	targets := []admittedTarget{{Kind: "scenario", ID: "peer", Root: "scenarios/peer", RuntimeName: "peer"}}
	targetBytes, _ := json.Marshal(targets)
	targetSum := sha256.Sum256(targetBytes)
	doc := admittedExport{Version: 1, Provenance: "program-runtime-admitted-capability", InputDigest: "sha256:" + hex.EncodeToString(sourceSum[:]), RowsDigest: "sha256:" + hex.EncodeToString(rowSum[:]), SourceDigests: sources, Rows: rows, Targets: targets, ContractDigest: "sha256:fixture", TargetDigest: "sha256:" + hex.EncodeToString(targetSum[:])}
	data, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(programRuntimeExportPath)), data, 0644); err != nil {
		t.Fatal(err)
	}
}

func TestProgramRuntimeExportValidatesDigestsAndDistinctBindingIDs(t *testing.T) {
	root := t.TempDir()
	fixtureProgramRuntimeExport(t, root)
	edges, err := extractProgramRuntimeCapabilities(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 2 || edges[0].ID == edges[1].ID || edges[0].BindingID == edges[1].BindingID {
		t.Fatalf("edges fail to preserve distinct binding identity: %+v", edges)
	}
	if edges[0].Provenance != "program-runtime-admitted-capability" || edges[0].Transport != "unknown" {
		t.Fatalf("incorrect capability semantics: %+v", edges[0])
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios/program-runtime/manifest.json"), []byte("changed"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractProgramRuntimeCapabilities(root); err == nil {
		t.Fatal("source mutation was not rejected")
	}
	fixtureProgramRuntimeExport(t, root)
	if err := os.WriteFile(filepath.Join(root, "scenarios/program-runtime/optional-manifest.json"), []byte("now present"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractProgramRuntimeCapabilities(root); err == nil {
		t.Fatal("missing-to-present source drift was accepted")
	}
}

func TestProgramRuntimeExportMissingMalformedAndRowTamperingFailClosed(t *testing.T) {
	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "scenarios/program-runtime/.vrooli"), 0755)
	if _, err := extractProgramRuntimeCapabilities(root); err == nil {
		t.Fatal("missing export accepted")
	}
	fixtureProgramRuntimeExport(t, root)
	path := filepath.Join(root, filepath.FromSlash(programRuntimeExportPath))
	if err := os.WriteFile(path, []byte("{"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractProgramRuntimeCapabilities(root); err == nil {
		t.Fatal("malformed export accepted")
	}
	fixtureProgramRuntimeExport(t, root)
	data, _ := os.ReadFile(path)
	var doc admittedExport
	_ = json.Unmarshal(data, &doc)
	doc.Rows[0].Target = "tampered"
	data, _ = json.Marshal(doc)
	_ = os.WriteFile(path, data, 0644)
	if _, err := extractProgramRuntimeCapabilities(root); err == nil {
		t.Fatal("row tampering accepted")
	}
}

func TestProgramRuntimeExportRejectsRowTargetOutsideInventoryEvenWithValidDigest(t *testing.T) {
	root := t.TempDir()
	fixtureProgramRuntimeExport(t, root)
	path := filepath.Join(root, filepath.FromSlash(programRuntimeExportPath))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc admittedExport
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Rows[0].Target = "undeclared-peer"
	rowsBytes, err := json.Marshal(doc.Rows)
	if err != nil {
		t.Fatal(err)
	}
	rowsDigest := sha256.Sum256(rowsBytes)
	doc.RowsDigest = "sha256:" + hex.EncodeToString(rowsDigest[:])
	data, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := extractProgramRuntimeCapabilities(root); err == nil {
		t.Fatal("self-consistent capability row to an undeclared peer was accepted")
	}
}

func TestProgramRuntimeExportPreservesDeclaredProjectTargetKind(t *testing.T) {
	root := t.TempDir()
	fixtureProgramRuntimeExport(t, root)
	path := filepath.Join(root, filepath.FromSlash(programRuntimeExportPath))
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc admittedExport
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	doc.Rows[0].Target = "vrooli"
	doc.Targets = append(doc.Targets, admittedTarget{Kind: string(repocontract.TargetKindProject), ID: "repo", Root: ".", RuntimeName: "vrooli"})
	rowsBytes, err := json.Marshal(doc.Rows)
	if err != nil {
		t.Fatal(err)
	}
	rowsDigest := sha256.Sum256(rowsBytes)
	doc.RowsDigest = "sha256:" + hex.EncodeToString(rowsDigest[:])
	targetBytes, err := json.Marshal(doc.Targets)
	if err != nil {
		t.Fatal(err)
	}
	targetDigest := sha256.Sum256(targetBytes)
	doc.TargetDigest = "sha256:" + hex.EncodeToString(targetDigest[:])
	data, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0644); err != nil {
		t.Fatal(err)
	}
	edges, err := extractProgramRuntimeCapabilities(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, edge := range edges {
		if edge.BindingID == "bind-a" {
			if edge.TargetKind != string(repocontract.TargetKindProject) {
				t.Fatalf("project boundary target kind = %q", edge.TargetKind)
			}
			return
		}
	}
	t.Fatal("project boundary row was not emitted")
}

func TestProgramRuntimeExportRejectsWindowsTraversalAndAbsolutePaths(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(root, 0755); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`..\outside\manifest.json`, `C:\outside\manifest.json`, `\\server\share\manifest.json`, `/outside/manifest.json`} {
		if _, err := resolveExportInput(root, bad); err == nil {
			t.Errorf("unsafe source path accepted: %q", bad)
		}
	}
}

func TestProgramRuntimeTargetInventoryDetectsAddedAndRemovedTargets(t *testing.T) {
	want := []admittedTarget{{Kind: "scenario", ID: "one", Root: "scenarios/one", RuntimeName: "one"}, {Kind: "scenario", ID: "two", Root: "scenarios/two", RuntimeName: "two"}}
	if !sameAdmittedTargets(want, append([]admittedTarget(nil), want...)) {
		t.Fatal("identical target inventory differed")
	}
	for _, changed := range [][]admittedTarget{{{Kind: "scenario", ID: "one", Root: "scenarios/one", RuntimeName: "one"}}, {{Kind: "scenario", ID: "one", Root: "scenarios/one", RuntimeName: "one"}, {Kind: "scenario", ID: "two", Root: "scenarios/two", RuntimeName: "two"}, {Kind: "scenario", ID: "three", Root: "scenarios/three", RuntimeName: "three"}}} {
		if sameAdmittedTargets(want, changed) {
			t.Fatalf("target addition/removal was accepted: %+v", changed)
		}
	}
}

func TestProgramRuntimeSourceRejectsLeafSymlinkOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.json")
	if err := os.WriteFile(outside, []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "leaf.json")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := resolveExportInput(root, "leaf.json"); err == nil {
		t.Fatal("leaf symlink outside repository was accepted")
	}
}

func TestCurrentProgramRuntimeTargetsDetectAddedAndRemovedScenario(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "alpha")
	initial, err := currentProgramRuntimeTargets(fixture.Root)
	if err != nil {
		t.Fatal(err)
	}
	fixture.WriteScenarioStub(t, "beta")
	added, err := currentProgramRuntimeTargets(fixture.Root)
	if err != nil {
		t.Fatal(err)
	}
	if sameAdmittedTargets(initial, added) {
		t.Fatal("new scenario target did not change inventory")
	}
	if err := os.RemoveAll(filepath.Join(fixture.Root, "scenarios", "beta")); err != nil {
		t.Fatal(err)
	}
	removed, err := currentProgramRuntimeTargets(fixture.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !sameAdmittedTargets(initial, removed) {
		t.Fatalf("removed target did not restore inventory")
	}
}

func TestProgramRuntimeInputSetRequiresDescriptorAndMeasurePair(t *testing.T) {
	fixture := repocontracttest.NewRepoFixture(t)
	fixture.WriteRepoContract(t)
	fixture.WriteScenarioStub(t, "program-runtime")
	targets, err := currentProgramRuntimeTargets(fixture.Root)
	if err != nil {
		t.Fatal(err)
	}
	expected, err := expectedProgramRuntimeInputs(fixture.Root, targets)
	if err != nil {
		t.Fatal(err)
	}
	actual := map[string]string{}
	for path := range expected {
		actual[path] = "sha256:fixture"
	}
	if err := validateProgramRuntimeInputSet(expected, actual); err != nil {
		t.Fatal(err)
	}
	delete(actual, "packages/proto/gen/descriptor/image.binpb")
	if err := validateProgramRuntimeInputSet(expected, actual); err == nil {
		t.Fatal("descriptor omission accepted")
	}
	projection := filepath.Join(fixture.Root, "scenarios/program-runtime/.vrooli/generated/runtime-measures.json")
	if err := os.MkdirAll(filepath.Dir(projection), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(projection, []byte("{}"), 0644); err != nil {
		t.Fatal(err)
	}
	expected, err = expectedProgramRuntimeInputs(fixture.Root, targets)
	if err != nil {
		t.Fatal(err)
	}
	actual = map[string]string{}
	for path := range expected {
		actual[path] = "sha256:fixture"
	}
	delete(actual, "scenarios/program-runtime/.vrooli/generated/runtime-measures.json")
	delete(actual, "scenarios/program-runtime/api/internal/measures/measures.go")
	if err := validateProgramRuntimeInputSet(expected, actual); err == nil {
		t.Fatal("runtime measure projection/source omission accepted")
	}
}
