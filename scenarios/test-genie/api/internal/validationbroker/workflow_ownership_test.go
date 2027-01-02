package validationbroker

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/vrooli/api-core/workflows"
)

// Existing bas/ sources and the browser protobuf package name are stable.
// Runnable scenarios, qualification commands and phase dependencies must
// reference the installed owner.
func TestBrowserWorkflowOwnership(t *testing.T) {
	root := repoRootForEvidenceProducerTest(t)
	read := func(rel string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(root, "scenarios", rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	const retired = "browser-automation-studio"
	for _, consumer := range []string{"workflow-health", "program-runtime", "ui-health", "performance-health"} {
		var manifest struct {
			Dependencies struct{ Scenarios map[string]json.RawMessage }
		}
		if err := json.Unmarshal([]byte(read(consumer+"/.vrooli/service.json")), &manifest); err != nil {
			t.Fatal(err)
		}
		if manifest.Dependencies.Scenarios["device-control"] == nil || manifest.Dependencies.Scenarios[retired] != nil {
			t.Errorf("browser dependency in %s must point to device-control", consumer)
		}
	}
	descriptors, err := filepath.Glob(filepath.Join(root, "scenarios", "*", ".vrooli", "test-genie.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range descriptors {
		name := filepath.Base(filepath.Dir(filepath.Dir(file)))
		if strings.HasPrefix(name, ".") {
			continue
		}
		body := read(name + "/.vrooli/test-genie.json")
		if strings.Contains(body, "\""+retired+"\"") {
			t.Errorf("retired provider in %s", file)
		}
	}
	stale := regexp.MustCompile(`(?m)(?:vrooli scenario (?:start|wait|restart|status) browser-automation-studio\b|--phases(?:=|\s+)(?:playbooks?|e2e)\b|workflow-runner\.sh\b|Vrooli Ascension|\bBAS (?:API|UI|CLI|server)\b)`)
	for _, source := range []string{
		"test-genie/README.md", "test-genie/api/README.md", "test-genie/docs/QUICKSTART.md", "test-genie/docs/phases/workflow/README.md", "test-genie/docs/reference/workflow-runner.md", "test-genie/docs/guides/troubleshooting.md",
		"test-genie/docs/phases/experience/README.md", "test-genie/docs/phases/structure/ui-smoke.md",
		"workflow-health/README.md", "workflow-health/docs/QUICKSTART.md", "workflow-health/skills/workflow-health/SKILL.md", "program-runtime/docs/START-HERE.md",
	} {
		if old := stale.FindString(read(source)); old != "" {
			t.Errorf("retired workflow instruction %q in %s", old, source)
		}
	}
}

func TestPublishedBrowserWorkflowExamplesDecodeAsAuthored(t *testing.T) {
	root := repoRootForEvidenceProducerTest(t)
	for name, wantMode := range map[string]string{"bas/README.md": "EXECUTION_MODE_OBSERVER", "docs/guides/end-to-end-example.md": "EXECUTION_MODE_MUTATING"} {
		raw, err := os.ReadFile(filepath.Join(root, "scenarios/test-genie", name))
		if err != nil {
			t.Fatal(err)
		}
		checked := 0
		for _, block := range strings.Split(string(raw), "```json\n")[1:] {
			body, _, _ := strings.Cut(block, "\n```")
			if !strings.Contains(body, "\"nodes\"") {
				continue
			}
			def, err := workflows.DecodeDefinitionJSON([]byte(body))
			if err != nil {
				t.Fatalf("workflow example in %s: %v", name, err)
			}
			if def.GetMetadata().GetExecutionMode().String() != wantMode || len(def.GetNodes()) < 2 {
				t.Fatalf("missing intent or steps in %s", name)
			}
			if wantMode == "EXECUTION_MODE_OBSERVER" {
				if err := workflows.CheckObserverDefinition(def); err != nil {
					t.Fatalf("unsafe observer in %s: %v", name, err)
				}
			} else if labels := def.GetMetadata().GetLabels(); labels["requires_confirmation"] != "true" || labels["routed_isolation"] != "true" {
				t.Errorf("missing mutation safety in %s", name)
			}
			checked++
		}
		if checked == 0 {
			t.Fatalf("no typed browser workflow example found in %s", name)
		}
	}
}
