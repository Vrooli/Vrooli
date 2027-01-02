package factgraph

import (
	"fmt"
	"os"
	"testing"

	facts "github.com/vrooli/vrooli/packages/proto/gen/go/code-facts/v1/facts"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestNewIndexProjectsFilesAcrossParseUnitRoots(t *testing.T) {
	report := &facts.CodeFactsReport{
		Target: &facts.TargetContext{RootPath: "/repo"},
		Graphs: []*facts.LanguageGraph{{
			ParseUnit:          &facts.ParseUnit{Id: "ui", Language: "typescript", RootPath: "/repo/ui"},
			ExtractionProfile:  "structural",
			ExtractionMs:       11,
			OmittedInformation: []*facts.GraphInformationOmission{{Capability: "resolved_usage_facts", Reason: "structural profile"}},
			Graph: &commonv1.CodeGraph{
				Nodes: []*commonv1.CodeGraphNode{
					{Id: "module", Path: "src/app.ts", Attributes: map[string]string{"kind": "TS_NODE_KIND_MODULE", "language": "typescript"}},
					{Id: "function", Name: "run", Path: "src/app.ts", Attributes: map[string]string{"language": "typescript", "body_hash": "body"}},
					{Id: "package", Kind: commonv1.NodeKind_NODE_KIND_PACKAGE, Attributes: map[string]string{"kind": "package", "import_path": "ui"}},
				},
				Edges: []*commonv1.CodeGraphEdge{
					{FromNodeId: "module", ToNodeId: "other", Kind: commonv1.EdgeKind_EDGE_KIND_IMPORT, Attributes: map[string]string{"test_only": "true"}},
					{FromNodeId: "function", ToNodeId: "package", Kind: commonv1.EdgeKind_EDGE_KIND_INTRA_PACKAGE_REF},
				},
			},
		}},
	}

	index := NewIndex(report)
	file, ok := index.File("ui/src/app.ts", "typescript")
	nodes := file.Nodes()
	if !ok || file.Imports() != 1 || len(nodes) != 2 || nodes[1].Attribute("body_hash") != "body" {
		t.Fatalf("indexed file = %+v, found=%v", file, ok)
	}
	nodes[1].id = "mutated"
	again, _ := index.File("ui/src/app.ts", "typescript")
	if again.Nodes()[1].ID() != "function" {
		t.Fatal("File accessor leaked mutable node state")
	}
	if files := index.Files(); len(files) != 1 || files[0].Path() != "ui/src/app.ts" {
		t.Fatalf("indexed files = %+v", files)
	}
	units := index.Units()
	if len(units) != 1 || units[0].Root() != "ui" || units[0].Language() != "typescript" || units[0].Profile() != "structural" || units[0].ExtractionMS() != 11 {
		t.Fatalf("unit metadata = %+v", units)
	}
	unitNodes, unitEdges, omissions := units[0].Nodes(), units[0].Edges(), units[0].Omissions()
	if len(unitNodes) != 3 || !unitNodes[0].HasTargetPath() || unitNodes[2].HasTargetPath() || unitNodes[2].Kind() != commonv1.NodeKind_NODE_KIND_PACKAGE.String() || unitNodes[2].Path() != "" || len(unitEdges) != 2 || unitEdges[0].Attribute("test_only") != "true" || unitEdges[1].Kind() != commonv1.EdgeKind_EDGE_KIND_INTRA_PACKAGE_REF.String() || len(omissions) != 1 || omissions[0].Capability != "resolved_usage_facts" {
		t.Fatalf("unit projection lost graph facts: nodes=%+v edges=%+v omissions=%+v", unitNodes, unitEdges, omissions)
	}
	importsOnly := NewImportIndex(report)
	importUnits := importsOnly.Units()
	importEdges := importUnits[0].Edges()
	if len(importsOnly.Files()) != 0 || len(importUnits) != 1 || len(importUnits[0].Nodes()) != 3 || len(importEdges) != 1 || importEdges[0].Kind() != commonv1.EdgeKind_EDGE_KIND_IMPORT.String() || importEdges[0].From() != "module" || importEdges[0].To() != "other" {
		t.Fatalf("import-only projection lost facts or retained other edges: files=%+v units=%+v", importsOnly.Files(), importUnits)
	}

	fileOnly := NewFileIndex(report)
	fileNodes := fileOnly.Files()[0].Nodes()
	if len(fileOnly.Units()) != 0 || len(fileNodes) != 2 || fileNodes[1].Attribute("body_hash") != "body" {
		t.Fatalf("file-only projection lost file facts or retained units: files=%+v units=%+v", fileOnly.Files(), fileOnly.Units())
	}
	// File-only indexes own their attributes just like the combined index.
	report.GetGraphs()[0].GetGraph().GetNodes()[1].GetAttributes()["body_hash"] = "changed"
	if fileOnly.Files()[0].Nodes()[1].Attribute("body_hash") != "body" {
		t.Fatal("file-only projection aliases source report attributes")
	}

	unitOnly := NewUnitIndex(report)
	unitOnlyUnits := unitOnly.Units()
	unitOnlyNodes := unitOnlyUnits[0].Nodes()
	if len(unitOnly.Files()) != 0 || len(unitOnlyUnits) != 1 || len(unitOnlyNodes) != 3 || unitOnlyNodes[2].HasTargetPath() || unitOnlyNodes[2].Attribute("import_path") != "ui" || len(unitOnlyUnits[0].Edges()) != 2 {
		t.Fatalf("unit-only projection lost graph facts or retained files: files=%+v units=%+v", unitOnly.Files(), unitOnlyUnits)
	}
	unitOnlyNodes[2].id = "mutated"
	if unitOnly.Units()[0].Nodes()[2].ID() != "package" {
		t.Fatal("unit accessor leaked mutable node state")
	}
}

func TestNewIndexRejectsEscapingPathsAndParseUnits(t *testing.T) {
	report := &facts.CodeFactsReport{
		Target: &facts.TargetContext{RootPath: "/repo"},
		Graphs: []*facts.LanguageGraph{
			{ParseUnit: &facts.ParseUnit{Language: "go", RootPath: "/outside"}, Graph: &commonv1.CodeGraph{}},
			{ParseUnit: &facts.ParseUnit{Language: "go", RootPath: "/repo"}, Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
				{Id: "escape", Path: "../../outside.go", Attributes: map[string]string{"language": "go"}},
			}}},
		},
	}
	index := NewIndex(report)
	if len(index.Files()) != 0 || len(index.Warnings()) != 2 {
		t.Fatalf("files=%+v warnings=%v", index.Files(), index.Warnings())
	}
	units := index.Units()
	if len(units) != 1 || len(units[0].Nodes()) != 1 || units[0].Nodes()[0].HasTargetPath() {
		t.Fatalf("out-of-target source was not marked: %+v", units)
	}
}

func TestNewIndexCountsGoImportSpecs(t *testing.T) {
	report := &facts.CodeFactsReport{
		Target: &facts.TargetContext{RootPath: "/repo"},
		Graphs: []*facts.LanguageGraph{{
			ParseUnit: &facts.ParseUnit{Language: "go", RootPath: "/repo"},
			Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
				{Id: "fmt", Path: "main.go", Attributes: map[string]string{"kind": "go_import_spec"}},
				{Id: "strings", Path: "main.go", Attributes: map[string]string{"kind": "go_import_spec"}},
			}},
		}},
	}
	file, found := NewIndex(report).File("main.go", "go")
	if !found || file.Imports() != 2 {
		t.Fatalf("Go import projection = %+v, found=%v", file, found)
	}
}

func TestNewIndexProjectsAncestorParseUnitOntoRequestedTarget(t *testing.T) {
	// A caller can request a directory inside a module. The Go unit still owns
	// the module root, so the index must project only the requested subtree and
	// make its paths target-relative rather than reject the unit.
	report := &facts.CodeFactsReport{
		Target: &facts.TargetContext{RootPath: "/repo/internal"},
		Graphs: []*facts.LanguageGraph{{
			ParseUnit: &facts.ParseUnit{Id: "go:/repo", Language: "go", RootPath: "/repo"},
			Graph: &commonv1.CodeGraph{Nodes: []*commonv1.CodeGraphNode{
				{Id: "inside", Path: "internal/app/service.go", Attributes: map[string]string{"language": "go", "kind": "go_func"}},
				{Id: "outside", Path: "packages/shared/code.go", Attributes: map[string]string{"language": "go", "kind": "go_func"}},
			}},
		}},
	}
	index := NewIndex(report)
	if warnings := index.Warnings(); len(warnings) != 0 {
		t.Fatalf("ancestor unit produced warnings: %v", warnings)
	}
	file, ok := index.File("app/service.go", "go")
	if !ok || file.Path() != "app/service.go" || len(file.Nodes()) != 1 {
		t.Fatalf("projected file = %+v, found=%v", file, ok)
	}
	if _, found := index.File("packages/shared/code.go", "go"); found {
		t.Fatal("node outside the requested target must not be indexed")
	}
	units := index.Units()
	if len(units) != 1 || units[0].Root() != "." || len(units[0].Nodes()) != 2 {
		t.Fatalf("unit projection = %+v", units)
	}
	if !units[0].Nodes()[0].HasTargetPath() || units[0].Nodes()[1].HasTargetPath() {
		t.Fatalf("target membership not marked: %+v", units[0].Nodes())
	}
}

func BenchmarkFactGraphIndexViews(b *testing.B) {
	const nodeCount = 20_000
	nodes := make([]*commonv1.CodeGraphNode, 0, nodeCount)
	for i := 0; i < nodeCount; i++ {
		nodes = append(nodes, &commonv1.CodeGraphNode{
			Id:   fmt.Sprintf("node-%d", i),
			Path: fmt.Sprintf("src/file-%d.go", i),
			Attributes: map[string]string{
				"language":  "go",
				"kind":      "go_func",
				"signature": "func Example()",
			},
		})
	}
	report := &facts.CodeFactsReport{
		Target: &facts.TargetContext{RootPath: "/repo"},
		Graphs: []*facts.LanguageGraph{{
			ParseUnit: &facts.ParseUnit{Id: "go:/repo", Language: "go", RootPath: "/repo"},
			Graph:     &commonv1.CodeGraph{Nodes: nodes},
		}},
	}

	benchmarkIndexViews(b, report)
}

// BenchmarkFactGraphIndexViewsFromReport measures constructors against one
// real Code Facts response at a time. Capture a response with
// `code-facts facts describe <target> --include parse_units --graphs --json`
// and set FACTGRAPH_REPORT_JSON to its path. Loading and protobuf decoding are
// outside the timed section; use the same report when comparing constructors.
func BenchmarkFactGraphIndexViewsFromReport(b *testing.B) {
	path := os.Getenv("FACTGRAPH_REPORT_JSON")
	if path == "" {
		b.Skip("set FACTGRAPH_REPORT_JSON to a Code Facts protobuf JSON response")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		b.Fatal(err)
	}
	var report facts.CodeFactsReport
	if err := protojson.Unmarshal(raw, &report); err != nil {
		b.Fatalf("decode Code Facts report %s: %v", path, err)
	}
	if len(report.GetGraphs()) == 0 {
		b.Fatalf("Code Facts report %s contains no graphs", path)
	}
	benchmarkIndexViews(b, &report)
}

func benchmarkIndexViews(b *testing.B, report *facts.CodeFactsReport) {
	b.Helper()
	for _, constructor := range []struct {
		name string
		new  func(*facts.CodeFactsReport) *Index
	}{
		{name: "combined", new: NewIndex},
		{name: "files", new: NewFileIndex},
		{name: "units", new: NewUnitIndex},
	} {
		name := constructor.name
		if scenario := report.GetTarget().GetScenario(); scenario != "" {
			name = scenario + "/" + name
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = constructor.new(report)
			}
		})
	}
}
