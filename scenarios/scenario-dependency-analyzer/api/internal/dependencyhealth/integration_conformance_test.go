package dependencyhealth

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	cliv1 "github.com/vrooli/vrooli/packages/proto/gen/go/cli/v1"
)

func TestIntegrationConformanceUsesServiceManifestAsDependencySource(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "consumer")
	dependency := filepath.Join(root, "audio-tools")
	if err := os.MkdirAll(filepath.Join(target, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "api", "internal", "capabilities"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dependency, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"dependencies":{"scenarios":{"audio-tools":{"required":false,"degraded_behavior":"Voice controls remain unavailable until audio-tools recovers."}}}}`)
	if err := os.WriteFile(filepath.Join(target, ".vrooli", "service.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	registry := []byte(`package capabilities
type Def struct { Description string; DependencySlug string; ActionKind string }
var Known = []Def{{Description: "owned capability", ActionKind: "scenario_start"}}
var audioTools = "audio-tools"
`)
	if err := os.WriteFile(filepath.Join(target, "api", "internal", "capabilities", "registry.go"), registry, 0o644); err != nil {
		t.Fatal(err)
	}

	h := &connectHandler{scenariosDir: func() string { return root }}
	section, findings, _ := h.evaluateIntegrationConformance(withScenarioPath(context.Background(), target), "consumer")
	if len(findings) != 0 {
		t.Fatalf("expected conformance pass, got %v", findings)
	}
	if section.GetStatus() != "pass" {
		t.Fatalf("expected pass section, got %q", section.GetStatus())
	}
}

func TestIntegrationConformanceDoesNotRequireManifestDependencyInRegistry(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "consumer")
	dependency := filepath.Join(root, "audio-tools")
	if err := os.MkdirAll(filepath.Join(target, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "api", "internal", "capabilities"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dependency, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"dependencies":{"scenarios":{"audio-tools":{"required":false,"degraded_behavior":"Voice controls remain unavailable until audio-tools recovers."}}}}`)
	if err := os.WriteFile(filepath.Join(target, ".vrooli", "service.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "api", "internal", "capabilities", "registry.go"), []byte("package capabilities\n// audio-tools is intentionally absent from this registry.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	h := &connectHandler{scenariosDir: func() string { return root }}
	section, findings, _ := h.evaluateIntegrationConformance(withScenarioPath(context.Background(), target), "consumer")
	if len(findings) != 0 || section.GetStatus() != "pass" {
		t.Fatalf("expected manifest-only conformance pass, got section=%v findings=%v", section, findings)
	}
}

func TestIntegrationConformanceRejectsRegistryDependencyDuplicate(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "consumer")
	dependency := filepath.Join(root, "audio-tools")
	if err := os.MkdirAll(filepath.Join(target, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(target, "api", "internal", "capabilities"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dependency, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"dependencies":{"scenarios":{"audio-tools":{"required":false,"degraded_behavior":"Voice controls remain unavailable until audio-tools recovers."}}}}`)
	if err := os.WriteFile(filepath.Join(target, ".vrooli", "service.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	registry := []byte(`package capabilities
type Def struct { DependencyKind string; DependencySlug string }
var Known = []Def{{DependencyKind: "scenario", DependencySlug: "audio-tools"}}
`)
	if err := os.WriteFile(filepath.Join(target, "api", "internal", "capabilities", "registry.go"), registry, 0o644); err != nil {
		t.Fatal(err)
	}

	h := &connectHandler{scenariosDir: func() string { return root }}
	_, findings, _ := h.evaluateIntegrationConformance(withScenarioPath(context.Background(), target), "consumer")
	if len(findings) != 1 || findings[0].GetRuleId() != "INTEGRATION_REGISTRY_DUPLICATES_MANIFEST" {
		t.Fatalf("expected duplicate-entry finding, got %v", findings)
	}
}

func TestIntegrationConformanceIsNotApplicableWithoutScenarioDependencies(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "standalone")
	if err := os.MkdirAll(filepath.Join(target, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, ".vrooli", "service.json"), []byte(`{"dependencies":{"scenarios":{}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	h := &connectHandler{scenariosDir: func() string { return root }}
	section, findings, degraded := h.evaluateIntegrationConformance(withScenarioPath(context.Background(), target), "standalone")
	if len(findings) != 0 || len(degraded) != 0 {
		t.Fatalf("expected no findings or degraded dependencies, got findings=%v degraded=%v", findings, degraded)
	}
	if section.GetStatus() != "not_applicable" {
		t.Fatalf("status = %q, want not_applicable", section.GetStatus())
	}
}

// A running app lists its service.json dependencies itself. Only the ones it
// took from there are the same dependency; one written by hand is a second.
func TestIntegrationConformanceReadsWhereARunningEntryCameFrom(t *testing.T) {
	const entry = `{"id":%q,"origin":%q,"dependencyKind":%q,"dependencySlug":%q}`
	projected := fmt.Sprintf(entry, "audio-tools", "manifest", "scenario", "audio-tools") + "," + fmt.Sprintf(entry, "postgres", "manifest", "resource", "postgres")
	for name, tc := range map[string]struct {
		definitions string
		duplicates  int
	}{
		"taken from service.json":          {projected, 0},
		"written by hand":                  {fmt.Sprintf(entry, "voice", "", "scenario", "audio-tools"), 1},
		"written by hand beside its own":   {projected + "," + fmt.Sprintf(entry, "voice", "", "scenario", "audio-tools"), 1},
		"says it is from somewhere else":   {fmt.Sprintf(entry, "voice", "overlay", "scenario", "audio-tools"), 1},
		"by hand, and not in service.json": {fmt.Sprintf(entry, "voice", "", "scenario", "video-tools"), 0},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			for _, dir := range []string{"consumer/.vrooli", "audio-tools"} {
				if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
					t.Fatal(err)
				}
			}
			manifest := `{"dependencies":{"resources":{"postgres":{"required":true}},"scenarios":{"audio-tools":{"required":false,"degraded_behavior":"Voice controls stay off until audio-tools is back."}}}}`
			if err := os.WriteFile(filepath.Join(root, "consumer", ".vrooli", "service.json"), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v1/capabilities/describe" {
					http.NotFound(w, r)
					return
				}
				_, _ = fmt.Fprintf(w, `{"definitions":[%s],"states":[]}`, tc.definitions)
			}))
			defer api.Close()
			at, err := url.Parse(api.URL)
			if err != nil {
				t.Fatal(err)
			}
			port, err := strconv.ParseInt(at.Port(), 10, 32)
			if err != nil {
				t.Fatal(err)
			}
			h := &connectHandler{
				scenariosDir: func() string { return root },
				statusFetcher: &fakeRuntimeStatusFetcher{scenarios: map[string]*cliv1.ScenarioStatusSingle{
					"consumer": {Success: true, Scenario: &cliv1.ScenarioStatusItem{Name: "consumer", Ports: map[string]int32{"API_PORT": int32(port)}}},
				}},
			}
			_, findings, _ := h.evaluateIntegrationConformance(context.Background(), "consumer")
			if len(findings) != tc.duplicates {
				t.Fatalf("got %v, want %d", findings, tc.duplicates)
			}
			for _, finding := range findings {
				if finding.GetRuleId() != "INTEGRATION_REGISTRY_DUPLICATES_MANIFEST" || finding.GetObserved() != "audio-tools" {
					t.Fatalf("got %v", finding)
				}
			}
		})
	}
}
