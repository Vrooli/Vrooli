package gates

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setManifest rewrites an asset's manifest.
func setManifest(t *testing.T, root, name, manifest string) {
	t.Helper()
	path := filepath.Join(root, "scenarios", "react-component-library", "library", "components", name, "component.json")
	if err := os.WriteFile(path, []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestStoryGatesTakeRenderabilityFromTheCatalogKind(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root) // catalog: components.card is a component
	writeStoryAsset(t, root, "Card", map[string]string{"Card.tsx": lazyPanelSource, "story.json": storyContractJSON("", anatomyStory)})
	// The manifest states no assetKind; the catalog does.
	setManifest(t, root, "Card", `{"catalogId":"components.card","latest":"1.0.0"}`)
	coverage, err := ValidateStoryCoverage(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if coverage.Inspected != 1 || len(coverage.Findings) == 0 {
		t.Fatalf("a manifest without assetKind is measured through the catalog's kind: inspected=%d findings=%d", coverage.Inspected, len(coverage.Findings))
	}
	if _, err := ValidateStoryArgsFields(Scope{Root: root}); err != nil {
		t.Fatal(err)
	}
}

func TestStoryGrammarReportsAnAssetWhoseKindNobodyStates(t *testing.T) {
	root := t.TempDir()
	writeStoryAsset(t, root, "Orphan", map[string]string{"story.json": storyContractJSON("", anatomyStory)})
	setManifest(t, root, "Orphan", `{"catalogId":"react-component-library:Orphan","latest":"1.0.0","draft":"1.0.1-draft.1"}`)
	for _, version := range []string{"1.0.1-draft.1"} {
		dir := filepath.Join(root, "scenarios", "react-component-library", "library", "components", "Orphan", "versions", version)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "story.json"), []byte(storyContractJSON("", anatomyStory)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	result, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	blocking := findingMessages(result.Findings)
	if !strings.Contains(blocking, "no kind") {
		t.Fatalf("an unclassified asset's open draft blocks (it would otherwise be silently unmeasured): %+v", result)
	}
	if !strings.Contains(findingMessages(result.InformationalFindings), "no kind") {
		t.Fatalf("its released version is routed: %+v", result.InformationalFindings)
	}
	supplemental := t.TempDir()
	writeStoryAsset(t, supplemental, "Helper", map[string]string{"story.json": storyContractJSON("", anatomyStory)})
	setManifest(t, supplemental, "Helper", `{"supplemental":true,"latest":"1.0.0"}`)
	skipped, err := ValidateStoryGrammar(Scope{Root: supplemental})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(findingMessages(skipped.Findings)+findingMessages(skipped.InformationalFindings), "no kind") {
		t.Fatalf("a supplemental implementation is not a catalog asset and needs no kind: %+v", skipped)
	}
}

func TestInvalidContractsAreReportedOnceNotMisreportedAsARunnerFault(t *testing.T) {
	root := t.TempDir()
	writeStoryGateAsset(t, root)
	broken := storyContractJSON("", `{"id":"Not A Slug","name":"Bad","role":"anatomy","args":{}}`)
	writeStoryAsset(t, root, "Card", map[string]string{"Card.tsx": lazyPanelSource, "story.json": broken})
	grammar, err := ValidateStoryGrammar(Scope{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(findingMessages(append(append([]Finding{}, grammar.Findings...), grammar.InformationalFindings...)), "story_id") {
		t.Fatalf("story-grammar relays the parser's error: %+v", grammar)
	}
	for name, run := range map[string]func(Scope) (Result, error){"coverage": ValidateStoryCoverage, "args-fields": ValidateStoryArgsFields, "distinctness": ValidateStoryDistinctness} {
		result, err := run(Scope{Root: root})
		if err != nil {
			t.Fatal(err)
		}
		if result.Inspected != 1 || len(result.Findings) != 0 {
			t.Errorf("%s: an invalid contract was read and is story-grammar's finding, not this gate's: inspected=%d findings=%+v", name, result.Inspected, result.Findings)
		}
	}
}
