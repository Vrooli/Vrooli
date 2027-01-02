package workflows

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, root, name, data string) string {
	t.Helper()
	target := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return target
}

const observerDoc = `{"metadata":{"execution_mode":"observer"},"nodes":[{"id":"wait","action":{"type":"ACTION_TYPE_WAIT","wait":{"duration_ms":50}}}]}`

func TestReadSourceRequiresSameRegularFileContents(t *testing.T) {
	root := t.TempDir()
	name := put(t, root, "bas/cases/check.json", observerDoc)
	catalog, err := ScanScenario(root)
	if err != nil {
		t.Fatal(err)
	}
	asset := catalog.Cases[0]
	if data, err := asset.ReadSource(root, len(observerDoc)); err != nil || string(data) != observerDoc {
		t.Fatalf("read edited source: %q %v", data, err)
	}
	if _, err := asset.ReadSource(root, len(observerDoc)-1); err == nil {
		t.Fatal("read beyond byte limit")
	}
	put(t, root, asset.Path, observerDoc+" ")
	if _, err = asset.ReadSource(root, 0); !errors.Is(err, ErrSourceChanged) {
		t.Fatalf("expected source change, got %v", err)
	}
	if err := os.Remove(name); err != nil {
		t.Fatal(err)
	}
	target := put(t, root, "bas/elsewhere", observerDoc)
	if err := os.Symlink(target, name); err != nil {
		t.Skip(err)
	}
	if _, err = asset.ReadSource(root, 0); err == nil {
		t.Fatal("reopened a symlink")
	}
	if _, err = ScanScenario(root); err == nil {
		t.Fatal("catalog accepted a symlink")
	}
}

func TestScanBoundsOnlyCatalogInputs(t *testing.T) {
	root := t.TempDir()
	put(t, root, "bas/flows/check.json", observerDoc)
	put(t, root, "requirements/index.json", `{"imports":["core.json"]}`)
	put(t, root, "requirements/core.json", `{"requirements":[{"id":"A","validation":["free text",{"ref":"bas/flows/check.json"}]}]}`)
	fixture := put(t, root, "bas/fixtures/large.wav", "")
	if err := os.Truncate(fixture, maxCatalogBytes+1); err != nil {
		t.Fatal(err)
	}
	catalog, err := ScanScenario(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(catalog.Flows) != 1 || len(catalog.Flows[0].Requirements) != 1 || catalog.Flows[0].Requirements[0].ID != "A" {
		t.Fatal("missing structured requirement reference")
	}
	put(t, root, "requirements/index.json", `{"imports":["../bas/flows/check.json"]}`)
	if _, err := ScanScenario(root); err == nil {
		t.Fatal("admitted an escaped import")
	}
	put(t, root, "requirements/index.json", "{}")
	if err := os.Rename(fixture, filepath.Join(root, "bas/flows/large.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := ScanScenario(root); err == nil {
		t.Fatal("admitted an unbounded workflow")
	}
}

func TestEligibilityChecksPayloadAndBothMetadataLayers(t *testing.T) {
	for name, doc := range map[string]string{
		"mismatch":  strings.Replace(observerDoc, `"wait":{"duration_ms":50}`, `"click":{"selector":"button"}`, 1),
		"duplicate": strings.Replace(observerDoc, `"type":`, `"type":"ACTION_TYPE_CLICK","type":`, 1),
		"ambiguous": `{"flow_definition":` + observerDoc + `,"definition_v2":` + observerDoc + `}`,
		"mode":      `{"metadata":{"execution_mode":"observer"},"flowDefinition":` + strings.Replace(observerDoc, `"execution_mode":"observer"`, `"executionMode":"EXECUTION_MODE_MUTATING"`, 1) + `}`,
		"seed":      `{"metadata":{"execution_mode":"observer"},"flow_definition":` + strings.Replace(observerDoc, `"execution_mode":"observer"`, `"execution_mode":"observer","labels":{"seed":"sample"}`, 1) + `}`,
		"hidden":    `{"metadata":{"execution_mode":"observer","labels":{"routed_isolation":"false"}},"definition_v2":` + strings.Replace(observerDoc, `"execution_mode":"observer"`, `"execution_mode":"observer","labels":{"routed_isolation":"true"}`, 1) + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root, "bas/cases/unsafe.json", doc)
			put(t, root, "bas/cases/control.json", observerDoc)
			catalog, _, err := ScanForValidation(root)
			if err != nil {
				t.Fatal(err)
			}
			assessments := catalog.ObserverAssessments()
			if assessments["bas/cases/unsafe.json"].Eligible || !assessments["bas/cases/control.json"].Eligible {
				t.Fatalf("unsafe or lost eligibility: %+v", assessments)
			}
		})
	}
}

func TestDecodePreservesSubflowIntegerAndRejectsAmbiguity(t *testing.T) {
	data := []byte(`{"nodes":[{"id":"sub","action":{"type":"ACTION_TYPE_SUBFLOW","subflow":{"workflow_path":"actions/load.json","args":{"key":9007199254740993}}}}]}`)
	def, err := DecodeDefinitionJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	if v := def.GetNodes()[0].GetAction().GetSubflow().GetArgs()["key"].GetIntValue(); v != 9007199254740993 {
		t.Fatalf("argument changed to %d", v)
	}
	for _, doc := range []string{`null`, `{}{}`, `{"nodes":[],"nodes":[]}`, `{"nodes":[],"flow_definition":{"nodes":[]}}`} {
		if _, err := DecodeDefinitionJSON([]byte(doc)); err == nil {
			t.Fatalf("admitted ambiguous workflow: %s", doc)
		}
	}
}
