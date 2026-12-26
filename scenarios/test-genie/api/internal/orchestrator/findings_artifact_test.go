package orchestrator

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"test-genie/internal/executionevidence"
	"test-genie/internal/orchestrator/phasepolicy"
	"test-genie/internal/orchestrator/phases"

	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"

	sharedartifacts "test-genie/internal/shared/artifacts"
)

// TestWriteFindingsArtifact verifies the combined findings document is written
// once to the immutable per-run path, that zero-finding phases are INCLUDED
// (with their findingSource so reaudit can derive coverage), and that the shape
// matches the `--from-audit` ingest contract.
func TestWriteFindingsArtifact(t *testing.T) {
	dir := t.TempDir()
	runID := "run-abc"
	completed := time.Date(2026, 6, 13, 12, 0, 0, 0, time.UTC)
	gateApplied, gateNotApplied := true, false

	results := []PhaseExecutionResult{
		{
			Name:                   "structure",
			Status:                 "failed",
			FindingSource:          "structure",
			ProviderGateApplied:    &gateApplied,
			ProviderGateFindingIDs: []string{"afid:missing-field"},
			Findings: []*architecturev1.ArchitectureFinding{
				{Scenario: "web-search", Source: architecturev1.FindingSource_FINDING_SOURCE_STRUCTURE, Code: "missing_field", StableId: "afid:missing-field", Severity: architecturev1.FindingSeverity_FINDING_SEVERITY_ERROR, Locations: []string{".vrooli/endpoints.json"}, Evidence: []*architecturev1.Evidence{{Kind: "command.output", Summary: "--- FAIL: TestAPI", Locator: "go test ./..."}}},
			},
		},
		{
			// A zero-finding phase that ran (passed) — must still appear, with
			// its source, so reaudit knows the source was covered.
			Name:                "quality",
			Status:              "passed",
			FindingSource:       "standards",
			Findings:            nil,
			ProviderGateApplied: &gateNotApplied,
			NativeDetail:        &anypb.Any{TypeUrl: "type.googleapis.com/future.provider.Report", Value: []byte{10, 3, 'r', 'u', 'n'}},
		},
		{
			// A non-producing phase carries no findingSource.
			Name:   "unit",
			Status: "passed",
		},
	}

	o := &SuiteOrchestrator{}
	if err := o.writeFindingsArtifact(dir, "web-search", runID, SuiteVerdictFail, completed, buildPhaseResultViews("", results)); err != nil {
		t.Fatalf("writeFindingsArtifact: %v", err)
	}

	for _, path := range []string{sharedartifacts.RunFindingsArtifactPath(dir, runID)} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		var art findingsArtifact
		if err := json.Unmarshal(raw, &art); err != nil {
			t.Fatalf("unmarshal %s: %v", path, err)
		}
		if art.Scenario != "web-search" || art.RunID != runID || art.Verdict != SuiteVerdictFail {
			t.Errorf("%s: header wrong: %+v", path, art)
		}
		if len(art.Phases) != 3 {
			t.Fatalf("%s: want 3 phases (zero-finding included), got %d", path, len(art.Phases))
		}
		if art.Phases[1].Name != "quality" || art.Phases[1].FindingSource != "standards" {
			t.Errorf("%s: zero-finding quality phase missing or unsourced: %+v", path, art.Phases[1])
		}
		if len(art.Phases[1].Findings) != 0 {
			t.Errorf("%s: quality phase should have empty findings, got %d", path, len(art.Phases[1].Findings))
		}
		if len(art.Phases[0].ProviderGateFindingIDs) != 1 || art.Phases[0].ProviderGateFindingIDs[0] != "afid:missing-field" {
			t.Fatal("findings artifact lost exact gate occurrence")
		}
		if art.Phases[1].ProviderGateApplied == nil || *art.Phases[1].ProviderGateApplied || art.Phases[2].ProviderGateApplied != nil {
			t.Fatal("findings artifact conflated an unapplied gate and missing gate evidence")
		}
		if art.Phases[2].FindingSource != "" {
			t.Errorf("%s: non-producing unit phase should have no findingSource, got %q", path, art.Phases[2].FindingSource)
		}
		if len(art.Phases[0].Findings) != 1 || art.Phases[0].Findings[0].GetCode() != "missing_field" {
			t.Errorf("%s: structure findings not round-tripped: %+v", path, art.Phases[0].Findings)
		}
		if evidence := art.Phases[0].Findings[0].GetEvidence(); len(evidence) != 1 || evidence[0].GetSummary() != "--- FAIL: TestAPI" || evidence[0].GetLocator() != "go test ./..." {
			t.Errorf("%s: diagnostic evidence not persisted: %+v", path, evidence)
		}
	}
	if _, err := os.Stat(filepath.Join(sharedartifacts.LatestDirPath(dir), sharedartifacts.FindingsArtifactFile)); !os.IsNotExist(err) {
		t.Fatalf("latest findings duplicate exists: %v", err)
	}
	if err := writeEvidenceManifest(dir, runID, "web-search", SuiteVerdictFail, completed, buildPhaseResultViews("", results)); err != nil {
		t.Fatalf("writeEvidenceManifest: %v", err)
	}
	manifestData, err := os.ReadFile(filepath.Join(sharedartifacts.RunDir(dir, runID), executionevidence.ManifestFile))
	if err != nil {
		t.Fatalf("read evidence manifest: %v", err)
	}
	var manifest executionevidence.Manifest
	if err := json.Unmarshal(manifestData, &manifest); err != nil {
		t.Fatalf("decode evidence manifest: %v", err)
	}
	if err := manifest.Validate(); err != nil {
		t.Fatalf("validate evidence manifest: %v", err)
	}
	if manifest.Phases[0].Findings == nil || manifest.Phases[1].Findings == nil || manifest.Phases[2].Findings != nil {
		t.Fatalf("manifest findings references = %+v", manifest.Phases)
	}
}

func TestMissingPlannedPhaseRemainsVisibleInRetainedEvidence(t *testing.T) {
	dir := t.TempDir()
	const runID = "missing-planned-phase"
	defs := []phases.Definition{{Name: "structure"}, {Name: "unit"}}
	results := recordMissingPhaseResults([]PhaseExecutionResult{{Name: "structure", Status: phaseStatusPassed}}, defs)
	verdict := computeSuiteVerdict(results, defs)
	views := buildPhaseResultViews("", results)
	if summary := summarizePhaseViews(views); verdict != SuiteVerdictPartial || summary.Total != 2 || summary.Skipped != 1 {
		t.Fatalf("missing phase not counted: verdict=%s summary=%+v", verdict, summary)
	}
	completed := time.Now()
	if err := (&SuiteOrchestrator{}).writeFindingsArtifact(dir, "demo", runID, verdict, completed, views); err != nil {
		t.Fatal(err)
	}
	if err := writeEvidenceManifest(dir, runID, "demo", verdict, completed, views); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(sharedartifacts.RunDir(dir, runID), executionevidence.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var manifest executionevidence.Manifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if len(manifest.Phases) != 2 {
		t.Fatalf("manifest phase count = %d, want 2", len(manifest.Phases))
	}
	missing := manifest.Phases[1]
	if missing.Name != "unit" || missing.Status != phaseStatusMissing || missing.Findings != nil || missing.ObservationCount != nil {
		t.Fatalf("missing phase read as observed evidence: %+v", missing)
	}
}

func TestTerminalProjectionFailsWhenAnyPhaseFails(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status string
		want   string
	}{
		{name: "failed phase", status: phaseStatusFailed, want: SuiteVerdictFail},
		{name: "clean phase", status: phaseStatusPassed, want: SuiteVerdictPass},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			const runID = "terminal-projection"
			completed := time.Now().UTC()
			definition := phases.Definition{Name: "measures", Policy: phasepolicy.AdvisoryProviderPolicy()}
			phaseResults := []PhaseExecutionResult{{Name: "measures", Status: tc.status}}
			views := buildPhaseResultViews("", phaseResults)
			summary := summarizePhaseViews(views)
			verdict := projectTerminalVerdict(computeSuiteVerdict(phaseResults, []phases.Definition{definition}), summary)
			result := &SuiteExecutionResult{
				RunID: runID, ScenarioName: "fixture", CompletedAt: completed,
				Verdict: verdict, Success: suiteVerdictIsSuccessful(verdict, false),
				Phases: phaseResults, PhaseSummary: summary,
			}
			if summary.Failed > 0 && (result.Verdict == SuiteVerdictPass || result.Success) {
				t.Fatalf("failed phase projected as passing terminal response: %+v", result)
			}
			if summary.Failed == 0 && result.Verdict != SuiteVerdictPass {
				t.Fatalf("clean phase lost PASS: %+v", result)
			}
			if result.Verdict != tc.want {
				t.Fatalf("terminal verdict = %q, want %q", result.Verdict, tc.want)
			}
			output, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			var response SuiteExecutionResult
			if err := json.Unmarshal(output, &response); err != nil {
				t.Fatal(err)
			}
			if response.Verdict != tc.want || response.Success != (tc.want == SuiteVerdictPass) {
				t.Fatalf("execute output verdict/success = %q/%t, want %q/%t", response.Verdict, response.Success, tc.want, tc.want == SuiteVerdictPass)
			}
			if err := (&SuiteOrchestrator{}).writeFindingsArtifact(dir, "fixture", runID, result.Verdict, completed, views); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(sharedartifacts.RunFindingsArtifactPath(dir, runID))
			if err != nil {
				t.Fatal(err)
			}
			var artifact findingsArtifact
			if err := json.Unmarshal(data, &artifact); err != nil {
				t.Fatal(err)
			}
			if artifact.Verdict != tc.want {
				t.Fatalf("saved findings verdict = %q, want %q", artifact.Verdict, tc.want)
			}
		})
	}
}

func TestWriteFindingsArtifactPreservesSanitizedRuntimeFailureStage(t *testing.T) {
	dir := t.TempDir()
	runID := "run-ex6-runtime-stage"
	payload := []byte(`{"schemaVersion":1,"stage":"get_execution_timeline","correlationId":"2d6ae1c9-36ab-4e02-b6a7-8382f8f7c09d","executionId":"78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1","transportKind":"connect_error","connectCode":"unavailable"}`)
	capture := []byte(`{"executionId":"78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1","profile":"mobile","requestedWidth":390,"requestedHeight":844,"observedWidth":390,"observedHeight":844,"screenshotSha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`)
	const captureLocator = "bas-execution:78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1"
	results := []PhaseExecutionResult{{
		Name:          "experience",
		Status:        "not_evaluated",
		FindingSource: "ui",
		Findings: []*architecturev1.ArchitectureFinding{{
			Scenario: "web-console",
			Source:   architecturev1.FindingSource_FINDING_SOURCE_UI,
			Code:     "runtime_skipped_bas_unavailable",
			Evidence: []*architecturev1.Evidence{{
				Kind:    "ui_health_runtime_unavailable.v1",
				Summary: "Device Control runtime collection stopped at get_execution_timeline",
				Payload: payload,
			}},
		}},
	}}
	results[0].Findings = append(results[0].Findings, &architecturev1.ArchitectureFinding{
		Scenario: "web-console",
		Source:   architecturev1.FindingSource_FINDING_SOURCE_UI,
		Code:     "runtime_render_broken",
		Evidence: []*architecturev1.Evidence{{
			Kind: "ui_health_runtime_capture.v1", Locator: captureLocator, Payload: capture,
		}},
	})
	views := buildPhaseResultViews("", results)
	o := &SuiteOrchestrator{}
	completed := time.Date(2026, 11, 23, 21, 0, 0, 0, time.UTC)
	if err := o.writeFindingsArtifact(dir, "web-console", runID, SuiteVerdictFail, completed, views); err != nil {
		t.Fatalf("writeFindingsArtifact: %v", err)
	}
	raw, err := os.ReadFile(sharedartifacts.RunFindingsArtifactPath(dir, runID))
	if err != nil {
		t.Fatal(err)
	}
	var artifact findingsArtifact
	if err := json.Unmarshal(raw, &artifact); err != nil {
		t.Fatal(err)
	}
	if len(artifact.Phases) != 1 || len(artifact.Phases[0].Findings) != 2 || len(artifact.Phases[0].Findings[0].GetEvidence()) != 1 {
		t.Fatalf("runtime failure evidence shape = %+v", artifact.Phases)
	}
	evidence := artifact.Phases[0].Findings[0].GetEvidence()[0]
	if evidence.GetKind() != "ui_health_runtime_unavailable.v1" || !reflect.DeepEqual(evidence.GetPayload(), payload) {
		t.Fatalf("typed runtime failure evidence changed: %+v", evidence)
	}
	evidence = artifact.Phases[0].Findings[1].GetEvidence()[0]
	if evidence.GetKind() != "ui_health_runtime_capture.v1" || evidence.GetLocator() != captureLocator || !reflect.DeepEqual(evidence.GetPayload(), capture) {
		t.Fatalf("typed runtime capture evidence changed: %+v", evidence)
	}
	for _, secret := range []string{"private.example", "secret=", "token="} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("runtime evidence artifact contains secret marker %q", secret)
		}
	}
	if err := writeEvidenceManifest(dir, runID, "web-console", SuiteVerdictFail, completed, views); err != nil {
		t.Fatalf("writeEvidenceManifest: %v", err)
	}
	manifestRaw, err := os.ReadFile(filepath.Join(sharedartifacts.RunDir(dir, runID), executionevidence.ManifestFile))
	if err != nil {
		t.Fatal(err)
	}
	var manifest executionevidence.Manifest
	if err := json.Unmarshal(manifestRaw, &manifest); err != nil {
		t.Fatal(err)
	}
	if err := manifest.Validate(); err != nil {
		t.Fatalf("validate runtime evidence manifest: %v", err)
	}
	captures := manifest.Phases[0].RuntimeCaptures
	if len(captures) != 1 || captures[0].GetExecutionId() != "78fffc0f-a6c4-4f46-9f0e-1a1c3a630ac1" ||
		captures[0].GetViewportProfile() != "mobile" || captures[0].GetObservedWidth() != 390 ||
		!reflect.DeepEqual(captures[0].GetFindingCodes(), []string{"runtime_render_broken"}) {
		t.Fatalf("manifest capture summary = %+v", captures)
	}
	if manifest.Findings.RelativePath != sharedartifacts.FindingsArtifactFile {
		t.Fatalf("findings manifest reference = %+v", manifest.Findings)
	}
}

// TestFindingsArtifactCarriesStandingAndStaysIngestible verifies (a) the per-phase
// maturity standing round-trips through findings.json, and (b) the additive
// standing does not break architecture-cartographer's --from-audit ingest, which
// reads only phases[].findings and ignores unknown fields.
func TestFindingsArtifactCarriesStandingAndStaysIngestible(t *testing.T) {
	dir := t.TempDir()
	runID := "run-standing"
	completed := time.Date(2026, 7, 8, 12, 0, 0, 0, time.UTC)
	// Unknown future provider types must survive too: transport must not depend
	// on Test Genie having linked the provider's native schema.
	native := &anypb.Any{TypeUrl: "type.googleapis.com/future.provider.Report", Value: []byte{10, 3, 'r', 'u', 'n'}}

	results := []PhaseExecutionResult{
		{
			Name:          "contracts",
			Status:        "passed",
			FindingSource: "cli",
			Findings: []*architecturev1.ArchitectureFinding{
				{Scenario: "cli-health", Source: architecturev1.FindingSource_FINDING_SOURCE_CLI, Code: "arch.primitive_unverified", Locations: []string{"cli/manifest.json"}},
			},
			Assessment:   &commonv1.MaturityAssessment{RecommendedSkillIds: []string{"scientific-debugging", "unit-testing-architecture-steer"}},
			NativeDetail: native,
			PhasePresentation: &commonv1.PhasePresentation{
				Provider:             "cli-health",
				Phase:                "contracts",
				CurrentLevel:         "L3",
				NextLevel:            "L4",
				CeilingLevel:         "L4",
				NorthStar:            "Verified renderer-separated primitives.",
				NextAction:           "Prove each declared primitive with cli-core evidence.",
				BlockingFindingCodes: []string{"arch.primitive_unverified"},
			},
			FindingsSummary: &runspb.PhaseFindingsSummary{Warnings: 1, Total: 1},
		},
	}

	o := &SuiteOrchestrator{}
	if err := o.writeFindingsArtifact(dir, "cli-health", runID, SuiteVerdictPass, completed, buildPhaseResultViews("", results)); err != nil {
		t.Fatalf("writeFindingsArtifact: %v", err)
	}
	raw, err := os.ReadFile(sharedartifacts.RunFindingsArtifactPath(dir, runID))
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	// (a) Standing round-trips.
	var art findingsArtifact
	if err := json.Unmarshal(raw, &art); err != nil {
		t.Fatalf("unmarshal full: %v", err)
	}
	st := art.Phases[0].PhasePresentation
	if !proto.Equal(art.Phases[0].NativeDetail, native) {
		t.Fatalf("original native envelope dropped or changed: %v", art.Phases[0].NativeDetail)
	}
	if st == nil {
		t.Fatal("maturity standing dropped from findings.json")
	}
	if st.GetCurrentLevel() != "L3" || st.GetNextLevel() != "L4" || st.GetNorthStar() == "" {
		t.Fatalf("standing fields not round-tripped: %+v", st)
	}
	if art.Phases[0].FindingsSummary.GetTotal() != 1 {
		t.Fatalf("findings summary not round-tripped: %+v", art.Phases[0].FindingsSummary)
	}
	if got, want := art.Phases[0].Assessment.GetRecommendedSkillIds(), []string{"scientific-debugging", "unit-testing-architecture-steer"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("recommended skills not round-tripped: got %#v want %#v", got, want)
	}

	// (b) Backward-compat: the cartographer ingest contract (phases[].findings)
	// still parses when the record only knows the pre-standing fields.
	var legacy struct {
		Phases []struct {
			Name     string `json:"name"`
			Status   string `json:"status"`
			Findings []struct {
				Code string `json:"code"`
			} `json:"findings"`
		} `json:"phases"`
	}
	if err := json.Unmarshal(raw, &legacy); err != nil {
		t.Fatalf("legacy ingest unmarshal broke: %v", err)
	}
	if len(legacy.Phases) != 1 || len(legacy.Phases[0].Findings) != 1 || legacy.Phases[0].Findings[0].Code != "arch.primitive_unverified" {
		t.Fatalf("cartographer ingest shape regressed: %+v", legacy)
	}
}
