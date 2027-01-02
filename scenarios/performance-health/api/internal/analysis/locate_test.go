package analysis

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// [REQ:PH-ANALYSIS-002] SourceLocator resolves component names to file:line
// across the common React declaration forms, anchored on word boundaries.
func TestSourceLocatorResolvesComponents(t *testing.T) {
	abs, err := filepath.Abs("testdata/fixture-scenario")
	if err != nil {
		t.Fatal(err)
	}
	loc := SourceLocator{ScenarioRoot: abs}

	cases := map[string]string{
		// export const Foo = memo(function ...)
		"ProjectList": "ui/src/features/list/ProjectList.tsx:9",
		// export function Foo()
		"App": "ui/src/App.tsx:1",
	}
	for component, want := range cases {
		got, ok := locateOne(loc, component)
		if !ok {
			t.Errorf("%s: expected to locate, got miss", component)
			continue
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", component, got, want)
		}
	}
}

// A component that does not exist in the source tree returns a miss (so the
// finding still emits, with a "definition not located" note).
func TestSourceLocatorMissesUnknown(t *testing.T) {
	abs, _ := filepath.Abs("testdata/fixture-scenario")
	loc := SourceLocator{ScenarioRoot: abs}
	if def, ok := locateOne(loc, "DoesNotExist"); ok {
		t.Fatalf("expected miss for unknown component, got %q", def)
	}
}

// Word-boundary anchoring: "List" must not match "ProjectList".
func TestSourceLocatorWordBoundary(t *testing.T) {
	abs, _ := filepath.Abs("testdata/fixture-scenario")
	loc := SourceLocator{ScenarioRoot: abs}
	if def, ok := locateOne(loc, "List"); ok {
		t.Fatalf("'List' must not match 'ProjectList', got %q", def)
	}
}

func locateOne(loc SourceLocator, name string) (string, bool) {
	components := []ComponentTiming{{Component: name}}
	loc.Resolve("fixture-scenario", components)
	def := components[0].Definition
	return def, def != ""
}

func TestOpaqueTraceSymbolsResolveFromLocalDeclarations(t *testing.T) {
	trace := filepath.Join(t.TempDir(), "performance.json")
	const ref = "component-29799a85ca0f5ec70d89fd1c1b675dbe"
	raw := "{\"traceEvents\":[" +
		"{\"cat\":\"blink.user_timing\",\"name\":\"⚛ " + ref + "\",\"ph\":\"b\",\"ts\":1,\"id2\":{\"local\":\"0x1\"}}," +
		"{\"cat\":\"blink.user_timing\",\"name\":\"⚛ " + ref + "\",\"ph\":\"e\",\"ts\":21101,\"id2\":{\"local\":\"0x1\"}}]}"
	if err := os.WriteFile(trace, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	loc := SourceLocator{ScenarioRoot: "testdata/fixture-scenario"}
	res, err := (FileTraceLoader{BudgetMs: 8, Locator: loc}).Load(context.Background(), "fixture-scenario", trace)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Components) != 1 || res.Components[0].Component != "ProjectList" || res.Components[0].AvgMs != 21.1 ||
		res.Components[0].Definition != "ui/src/features/list/ProjectList.tsx:9" || len(res.Findings) == 0 {
		t.Fatalf("opaque timing lost: %+v", res)
	}
	untrusted := []ComponentTiming{{Component: "component-7c4762a634b1245bc3ca93176af5420e"}}
	loc.Resolve("fixture-scenario", untrusted)
	if untrusted[0].Definition != "" || untrusted[0].Component != "component-7c4762a634b1245bc3ca93176af5420e" {
		t.Fatal("invented unknown symbol")
	}
}
