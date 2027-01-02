package phases

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliutil"
)

func TestRunListJSONUsesAPIPayload(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/phases" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"items":[{"name":"unit","provider":"unit-health","source":"validation-provider"}],"count":1}`)
	})

	var out bytes.Buffer
	if err := run(api, []string{"list", "--json"}, &out); err != nil {
		t.Fatalf("run list: %v", err)
	}
	if !strings.Contains(out.String(), `"provider":"unit-health"`) {
		t.Fatalf("expected raw JSON payload, got %s", out.String())
	}
}

func TestRunListHumanRendersDisplayNameWithPhaseKey(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/phases" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"items":[{"name":"experience","displayName":"Experience","provider":"ui-health","source":"validation-provider","description":"Evaluates the served UI experience."}],"count":1}`)
	})

	var out bytes.Buffer
	if err := run(api, []string{"list"}, &out); err != nil {
		t.Fatalf("run list: %v", err)
	}
	if !strings.Contains(out.String(), "Experience (experience)") {
		t.Fatalf("expected display name with phase key, got %s", out.String())
	}
}

func TestRunInspectHumanRendersDescriptorMetadata(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/phases/search" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"phase":{"name":"search","displayName":"Search","provider":"search-hub","source":"validation-provider","description":"Validates search registration.","findingSource":"search","freshnessRequirement":"never","phaseClass":"quality","runtimeClass":"static","profileMembership":["architecture-audit"],"dimensions":["operational-targets"],"docPath":"scenarios/test-genie/docs/phases/search/README.md","descriptorPath":"scenarios/search-hub/.vrooli/test-genie.json"}}`)
	})

	var out bytes.Buffer
	if err := run(api, []string{"inspect", "search"}, &out); err != nil {
		t.Fatalf("run inspect: %v", err)
	}
	text := out.String()
	for _, want := range []string{
		"Search (search)",
		"provider: search-hub",
		"freshnessRequirement: never",
		"class: phase=quality runtime=static",
		"profiles: architecture-audit",
		"dimensions: operational-targets",
		"docs: scenarios/test-genie/docs/phases/search/README.md",
		"descriptor: scenarios/search-hub/.vrooli/test-genie.json",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected output to contain %q, got %s", want, text)
		}
	}
}

func TestRunPlanHumanRendersDisplayNameWithPhaseKey(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/executions/plan" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{"scenarioName":"demo","phases":[{"name":"experience","displayName":"Experience","optional":false,"selectionStatus":"selected","provider":"ui-health","phaseClass":"runtime","runtimeClass":"execution","policy":{"selection":"default_when_applicable","resultGating":"gating","unavailable":"fail","providerLifecycle":"observe_only"}}]}`)
	})

	var out bytes.Buffer
	if err := run(api, []string{"plan", "demo"}, &out); err != nil {
		t.Fatalf("run plan: %v", err)
	}
	if !strings.Contains(out.String(), "Experience (experience)") {
		t.Fatalf("expected planned phase display name with key, got %s", out.String())
	}
	if !strings.Contains(out.String(), "provider=ui-health") || !strings.Contains(out.String(), "class=runtime/execution") {
		t.Fatalf("expected planned phase provider and class metadata, got %s", out.String())
	}
	for _, want := range []string{"selected descriptor=required", "selection=default_when_applicable", "findings=gating", "unavailable=fail", "provider lifecycle=observe_only"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q in effective policy, got %s", want, out.String())
		}
	}
}

func TestRunPlanHumanRendersAdaptiveProfileAndOmissions(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/executions/plan" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		fmt.Fprint(w, `{
			"scenarioName":"demo",
			"presetUsed":"quick",
			"phaseSetDigest":"phase-set:fixture",
			"descriptorSnapshotDigest":"descriptor:fixture",
			"configurationFingerprint":"configuration:fixture",
			"warnings":["performance omitted under fleet policy"],
			"profile":{"name":"quick","strategy":"budget_fast_feedback","budgetSeconds":180},
			"summary":{"estimatedDurationSeconds":70},
			"phases":[{"name":"structure","displayName":"Structure","selectionStatus":"selected","estimatedDurationSeconds":20,"estimateSource":"unknown","estimateUnknown":true,"selectionReasons":["selected_required"]}],
			"omittedPhases":[{"name":"performance","displayName":"Performance","selectionStatus":"omitted","estimatedDurationSeconds":200,"estimateSource":"scenario_history","omissionReasons":["omitted_budget_exceeded"]}]
		}`)
	})

	var out bytes.Buffer
	if err := run(api, []string{"plan", "demo", "--preset", "quick"}, &out); err != nil {
		t.Fatalf("run plan: %v", err)
	}
	text := out.String()
	for _, want := range []string{
		"profile: quick strategy=budget_fast_feedback budget=180s estimated=70s",
		"coverage: 1 selected, 1 omitted, 0 not applicable",
		"phase set: phase-set:fixture",
		"descriptor snapshot: descriptor:fixture",
		"execution configuration: configuration:fixture",
		"warning: performance omitted under fleet policy",
		"Structure (structure)",
		"selected: selected_required",
		"Performance (performance)",
		"omitted: omitted_budget_exceeded",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("expected output to contain %q, got %s", want, text)
		}
	}
}

func TestRunApplicabilityShowsOmittedPhaseAndReason(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"scenarioName":"demo","omittedPhases":[{"name":"performance","applicabilityStatus":"applies","selectionStatus":"omitted","omissionReasons":["fleet_default_disabled"]}]}`)
	})
	var out bytes.Buffer
	if err := run(api, []string{"applicability", "demo"}, &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"performance", "selection=omitted", "fleet_default_disabled"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("expected %q in %s", want, out.String())
		}
	}
}

func TestRunApplicabilityJSONPassesTargetAndPhase(t *testing.T) {
	api := testAPIClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/phases/applicability" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("target"); got != "demo" {
			t.Fatalf("target query = %q, want demo", got)
		}
		if got := r.URL.Query().Get("phase"); got != "search" {
			t.Fatalf("phase query = %q, want search", got)
		}
		fmt.Fprint(w, `{"scenarioName":"demo","phase":{"name":"search","applicabilityStatus":"not_applicable"}}`)
	})

	var out bytes.Buffer
	if err := run(api, []string{"applicability", "demo", "--phase", "search", "--json"}, &out); err != nil {
		t.Fatalf("run applicability: %v", err)
	}
	if !strings.Contains(out.String(), `"applicabilityStatus":"not_applicable"`) {
		t.Fatalf("expected applicability JSON, got %s", out.String())
	}
}

func testAPIClient(t *testing.T, handler http.HandlerFunc) *cliutil.APIClient {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{}), func() cliutil.APIBaseOptions {
		return cliutil.APIBaseOptions{DefaultBase: server.URL}
	}, nil)
}
