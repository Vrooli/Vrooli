package validation

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/vrooli/maturity-go/assessment"
	"google.golang.org/protobuf/encoding/protojson"

	"unit-health/internal/adapters/gotest"
	"unit-health/internal/discovery"
	internalvalidation "unit-health/internal/validation"

	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/unit-health/v1/validation"
)

// commonStage aliases the generated stage proto so the stage-name helpers read
// cleanly.
type commonStage = commonv1.Stage

// fakeDiscoverer returns a canned inventory so handler tests never touch Code
// Facts. A single Go surface is enough to drive the validation through the
// planner and (when execution is requested) the executor.
type fakeDiscoverer struct {
	inv discovery.Inventory
}

func (f fakeDiscoverer) Discover(context.Context, string, string, string, bool) (discovery.Inventory, error) {
	return f.inv, nil
}

func goSurfaceInventory(t *testing.T) discovery.Inventory {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatalf("mkdir api: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "api", "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	return discovery.Inventory{
		Scenario: "demo", TargetKind: "scenario", RootPath: root,
		Surfaces: []discovery.Surface{{ID: "api", Kind: "api", Language: "go", RootPath: filepath.Join(root, "api"), Status: "known"}},
	}
}

func testSpec(t *testing.T) *assessment.Spec {
	t.Helper()
	spec, err := assessment.LoadSpecFromScenario(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatalf("load descriptor maturity: %v", err)
	}
	return spec
}

// [REQ:UH-CORE-004]
func TestResponseToProtoMapsFields(t *testing.T) {
	spec := testSpec(t)
	out, err := responseToProto(protoMappingFixture(), spec)
	if err != nil {
		t.Fatalf("responseToProto: %v", err)
	}

	assertResponseScalars(t, out)
	assertResponseCollections(t, out)
	assertResponseProjectionChecks(t, out)
	assertResponseFindingDetails(t, out)
	assertResponseArtifacts(t, out)
}

func TestResponseToProtoSanitizesDiagnosticEvidenceForProtoTransport(t *testing.T) {
	fixture := protoMappingFixture()
	fixture.Findings[0].Evidence = "test output: " + string([]byte{0xff, 0xfe})
	out, err := responseToProto(fixture, testSpec(t))
	if err != nil {
		t.Fatalf("responseToProto: %v", err)
	}
	got := out.GetAssessment().GetFindings()[0].GetEvidence()[0].GetSummary()
	if !utf8.ValidString(got) || !strings.Contains(got, "�") {
		t.Fatalf("diagnostic evidence was not safely normalized: %q", got)
	}
}

func TestGoFailureWitnessSurvivesSharedAssessmentTransport(t *testing.T) {
	diagnostics := (gotest.Analyzer{}).NewExecutionDiagnostics()
	diagnostics.Write([]byte("{\"Action\":\"fail\",\"Package\":\"example/api\",\"Test\":\"TestEarly/subtest\"}\n"))
	fixture := protoMappingFixture()
	fixture.Findings[0].Evidence = "exit status 1\n" + diagnostics.Summary() + "\n--- stdout tail ---\nlater passing output"
	out, err := responseToProto(fixture, testSpec(t))
	if err != nil {
		t.Fatal(err)
	}
	data, err := protojson.Marshal(out)
	if err != nil {
		t.Fatal(err)
	}
	var retained validationv1.ValidateScenarioResponse
	if err := protojson.Unmarshal(data, &retained); err != nil {
		t.Fatal(err)
	}
	evidence := retained.GetAssessment().GetFindings()[0].GetEvidence()[0]
	if evidence.GetKind() != "command.output" || evidence.GetLocator() != "go test ./..." || evidence.GetSummary() != fixture.Findings[0].Evidence || !strings.Contains(evidence.GetSummary(), `package="example/api" test="TestEarly/subtest"`) {
		t.Fatalf("bounded witness dropped in shared assessment: %v", evidence)
	}
}

func protoMappingFixture() internalvalidation.Response {
	return internalvalidation.Response{
		RunID:      "uh-123",
		Status:     "passed",
		Scenario:   "demo",
		TargetKind: "scenario",
		TargetPath: "/x",
		Summary:    "ok",
		Surfaces:   []internalvalidation.Surface{{ID: "api", Kind: "api", Language: "go"}},
		Workspaces: []internalvalidation.Workspace{{ID: "api", Language: "go"}},
		Coverage:   []internalvalidation.CoverageTarget{{ID: "api:a.go", FilePath: "a.go", CoveragePercent: 80}},
		ProjectionChecks: []internalvalidation.ProjectionCheck{{
			ID:          "api:testutil.production_import_ban",
			WorkspaceID: "api",
			SurfaceID:   "api",
			Key:         "testutil.production_import_ban",
			Owner:       "go test native guard",
			FilePath:    "api/internal/testutil/no_prod_import_test.go",
			PolicyValue: "true",
			NativeValue: "false",
			Status:      "missing",
			Remediation: "Add the import-ban meta-test.",
			FindingCode: "UNIT_POLICY_PROJECTION_DRIFT",
		}},
		Findings: []internalvalidation.Finding{
			{Code: "TEST_SKIPPED_OR_ONLY", Severity: "warning", Message: "m", Evidence: "role=ui policy_class=react_vite_ui", Expected: "coverage thresholds >= 85", Observed: "coverage thresholds below policy", Remediation: "Restore the template policy projection.", SourceCommand: "go test ./..."},
			{Code: "LOW_COVERAGE", Severity: "warning", Message: "c"},
		},
		Maturity: internalvalidation.Maturity{Rung: 5, Label: "L5"},
		Artifacts: []internalvalidation.Artifact{
			{Label: "Validation run", Kind: "run", Reference: "uh-123"},
			{Label: "Coverage (api)", Kind: "coverage", Reference: "/x/api"},
		},
	}
}

func assertResponseScalars(t *testing.T, out *validationv1.ValidateScenarioResponse) {
	t.Helper()
	if out.GetRunId() != "uh-123" || out.GetStatus() != "passed" || out.GetScenario() != "demo" {
		t.Errorf("scalar fields not mapped: %+v", out)
	}
	if out.GetCounts().GetWarnings() != 2 || out.GetCounts().GetSurfaces() != 1 || out.GetCounts().GetCoverageTargets() != 1 {
		t.Errorf("counts wrong: %+v", out.GetCounts())
	}
	if out.GetAssessment() == nil {
		t.Error("maturity assessment must be built")
	}
	if out.GetMaturity().GetRung() != 5 {
		t.Errorf("maturity rung = %d, want 5", out.GetMaturity().GetRung())
	}
}

func assertResponseCollections(t *testing.T, out *validationv1.ValidateScenarioResponse) {
	t.Helper()
	if len(out.GetFindings()) != 2 || len(out.GetSurfaces()) != 1 || len(out.GetWorkspaces()) != 1 {
		t.Errorf("collections not mapped: findings=%d surfaces=%d", len(out.GetFindings()), len(out.GetSurfaces()))
	}
}

func assertResponseProjectionChecks(t *testing.T, out *validationv1.ValidateScenarioResponse) {
	t.Helper()
	if len(out.GetProjectionChecks()) != 1 {
		t.Fatalf("projection checks not mapped: got %d, want 1", len(out.GetProjectionChecks()))
	}
	got := out.GetProjectionChecks()[0]
	if got.GetPolicyValue() != "true" || got.GetNativeValue() != "false" || got.GetStatus() != "missing" {
		t.Fatalf("projection check fields not mapped: %+v", got)
	}
}

func assertResponseFindingDetails(t *testing.T, out *validationv1.ValidateScenarioResponse) {
	t.Helper()
	firstFinding := out.GetFindings()[0]
	if firstFinding.GetEvidence() != "role=ui policy_class=react_vite_ui" ||
		firstFinding.GetExpected() != "coverage thresholds >= 85" ||
		firstFinding.GetObserved() != "coverage thresholds below policy" ||
		firstFinding.GetRemediation() != "Restore the template policy projection." {
		t.Fatalf("rich finding fields not mapped: %+v", firstFinding)
	}
	shared := out.GetAssessment().GetFindings()[0].GetEvidence()
	if len(shared) != 1 || shared[0].GetKind() != "command.output" || shared[0].GetSummary() != firstFinding.GetEvidence() || shared[0].GetLocator() != "go test ./..." {
		t.Fatalf("shared assessment dropped diagnostic evidence: %+v", shared)
	}
}

func assertResponseArtifacts(t *testing.T, out *validationv1.ValidateScenarioResponse) {
	t.Helper()
	if len(out.GetArtifacts()) != 2 {
		t.Fatalf("artifacts not mapped: got %d, want 2", len(out.GetArtifacts()))
	}
	if got := out.GetArtifacts()[0]; got.GetKind() != "run" || got.GetReference() != "uh-123" {
		t.Errorf("first artifact = %+v, want run/uh-123", got)
	}
	if got := out.GetArtifacts()[1]; got.GetLabel() != "Coverage (api)" || got.GetReference() != "/x/api" {
		t.Errorf("second artifact = %+v, want Coverage (api)//x/api", got)
	}
}

func TestResponseToProtoRequiresSpec(t *testing.T) {
	_, err := responseToProto(internalvalidation.Response{Scenario: "demo"}, nil)
	if err == nil {
		t.Error("responseToProto must error when the maturity spec is nil")
	}
}

func TestValidateScenarioRejectsEmptyTarget(t *testing.T) {
	h := NewHandlerWithDeps(Deps{MaturitySpec: testSpec(t)})
	_, err := h.ValidateScenario(context.Background(), connect.NewRequest(&validationv1.ValidateScenarioRequest{}))
	if err == nil {
		t.Fatal("expected an error for empty scenario+path")
	}
	if connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Errorf("error code = %v, want InvalidArgument", connect.CodeOf(err))
	}
}

func TestExternalInputDeclarationsPreserveRepositoryRelativeSelections(t *testing.T) {
	got := externalInputsFromProto([]*scenariovalidationv1.ExternalInputRoot{{
		Name: "gateway-api", Path: "scenarios/ai-gateway/api", Inputs: []string{"go.mod", "**/*.go"}, Files: []string{"go.sum", "main.go"},
	}})
	if len(got) != 1 || got[0].Name != "gateway-api" || got[0].Path != "scenarios/ai-gateway/api" {
		t.Fatalf("external inputs = %#v", got)
	}
	if !reflect.DeepEqual(got[0].Inputs, []string{"go.mod", "**/*.go"}) {
		t.Fatalf("input globs = %v", got[0].Inputs)
	}
	if !reflect.DeepEqual(got[0].Files, []string{"go.sum", "main.go"}) {
		t.Fatalf("exact input files = %v", got[0].Files)
	}
}

type handlerLocator struct {
	root string
	err  error
}

func (l handlerLocator) Locate(context.Context, string, string) (string, string, string, error) {
	if l.err != nil {
		return "", "", "", l.err
	}
	return "demo", "scenario", l.root, nil
}

func TestReadTestBodyReturnsBoundedRedactedExcerpt(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "api")
	if err := os.MkdirAll(workspace, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "handler_test.go"), []byte("package api\nfunc TestBody(t *testing.T) { token = \"secret-value\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := internalvalidation.New()
	svc.Locator = handlerLocator{root: root}
	h := NewHandlerWithDeps(Deps{Service: svc})
	resp, err := h.ReadTestBody(context.Background(), connect.NewRequest(&validationv1.ReadTestBodyRequest{Scenario: "demo", Workspace: "api", File: "handler_test.go", TestId: "TestBody", MaxBytes: 256}))
	if err != nil {
		t.Fatalf("ReadTestBody: %v", err)
	}
	if resp.Msg.GetTestIdentity() != "api:handler_test.go:TestBody" || resp.Msg.GetRedactions() != 1 || strings.Contains(resp.Msg.GetBodyExcerpt(), "secret-value") {
		t.Fatalf("body response = %+v", resp.Msg)
	}
}

func TestReadTestBodyRejectsInvalidAndUnavailableInputs(t *testing.T) {
	h := NewHandlerWithDeps(Deps{})
	if _, err := h.ReadTestBody(context.Background(), connect.NewRequest(&validationv1.ReadTestBodyRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty request code = %v", connect.CodeOf(err))
	}
	svc := internalvalidation.New()
	svc.Locator = handlerLocator{err: errors.New("not found")}
	h = NewHandlerWithDeps(Deps{Service: svc})
	_, err := h.ReadTestBody(context.Background(), connect.NewRequest(&validationv1.ReadTestBodyRequest{Scenario: "demo", Workspace: "api", File: "x.go", TestId: "TestX"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("missing scenario code = %v", connect.CodeOf(err))
	}
	if got, err := workspacePath("/tmp/scenario", "../escape"); err == nil || got != "" {
		t.Fatalf("workspace escape = %q, %v", got, err)
	}
	if got, err := workspacePath("/tmp/scenario", "/absolute"); err == nil || got != "" {
		t.Fatalf("absolute workspace = %q, %v", got, err)
	}
}

func TestReadTestBodyRejectsWorkspaceEscape(t *testing.T) {
	base := t.TempDir()
	scenarioRoot := filepath.Join(base, "scenario")
	outside := filepath.Join(base, "outside")
	api := filepath.Join(scenarioRoot, "api")
	if err := os.MkdirAll(api, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "probe_test.go"), []byte("package outside\nfunc TestProbe() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	workspaceLink := filepath.Join(scenarioRoot, "linked-api")
	workspaceLinkErr := os.Symlink(outside, workspaceLink)
	fileLink := filepath.Join(api, "linked_test.go")
	fileLinkErr := os.Symlink(filepath.Join(outside, "probe_test.go"), fileLink)

	cases := []struct {
		name, workspace, file string
		skip                  error
	}{
		{name: "parent traversal", workspace: "../outside", file: "probe_test.go"},
		{name: "workspace symlink", workspace: "linked-api", file: "probe_test.go", skip: workspaceLinkErr},
		{name: "file symlink", workspace: "api", file: "linked_test.go", skip: fileLinkErr},
	}
	svc := internalvalidation.New()
	svc.Locator = handlerLocator{root: scenarioRoot}
	h := NewHandlerWithDeps(Deps{Service: svc})
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.skip != nil {
				t.Skipf("symlink unavailable: %v", tc.skip)
			}
			resp, err := h.ReadTestBody(context.Background(), connect.NewRequest(&validationv1.ReadTestBodyRequest{
				Scenario: "demo", Workspace: tc.workspace, File: tc.file, TestId: "TestProbe",
			}))
			if err == nil {
				t.Fatalf("escape returned body %q; want InvalidArgument", resp.Msg.GetBodyExcerpt())
			}
			if connect.CodeOf(err) != connect.CodeInvalidArgument {
				t.Fatalf("escape code = %v, want InvalidArgument", connect.CodeOf(err))
			}
		})
	}
}

func TestRunMutationPilotValidatesOwnerBoundaryBeforeRunning(t *testing.T) {
	h := NewHandlerWithDeps(Deps{})
	if _, err := h.RunMutationPilot(context.Background(), connect.NewRequest(&validationv1.RunMutationPilotRequest{})); connect.CodeOf(err) != connect.CodeInvalidArgument {
		t.Fatalf("empty mutation request code = %v", connect.CodeOf(err))
	}

	svc := internalvalidation.New()
	svc.Locator = handlerLocator{err: errors.New("scenario unavailable")}
	h = NewHandlerWithDeps(Deps{Service: svc})
	req := &validationv1.RunMutationPilotRequest{Scenario: "demo", Workspace: "api", Package: "./internal/testquality/...", Seed: "seed"}
	if _, err := h.RunMutationPilot(context.Background(), connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("locator failure code = %v", connect.CodeOf(err))
	}

	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	svc.Locator = handlerLocator{root: root}
	for _, workspace := range []string{"../escape", "/absolute", "missing"} {
		req.Workspace = workspace
		if _, err := h.RunMutationPilot(context.Background(), connect.NewRequest(req)); connect.CodeOf(err) != connect.CodeInvalidArgument && connect.CodeOf(err) != connect.CodeNotFound {
			t.Fatalf("workspace %q code = %v", workspace, connect.CodeOf(err))
		}
	}
}

func TestRunCalibrationDevelopmentReportsImplementedCases(t *testing.T) {
	h := NewHandlerWithDeps(Deps{CalibrationRoot: filepath.Join("..", "..", "internal", "testquality", "testdata")})
	resp, err := h.RunCalibration(context.Background(), connect.NewRequest(&validationv1.RunCalibrationRequest{Partition: "development"}))
	if err != nil {
		t.Fatalf("RunCalibration development: %v", err)
	}
	if resp.Msg.GetCorpus().GetImplemented() != 42 || resp.Msg.GetCorpus().GetSpecified() != 81 {
		t.Fatalf("unexpected corpus inventory: %+v", resp.Msg.GetCorpus())
	}
	if len(resp.Msg.GetCases()) != int(resp.Msg.GetCorpus().GetImplemented()) {
		t.Fatalf("case outcomes = %d, implemented = %d", len(resp.Msg.GetCases()), resp.Msg.GetCorpus().GetImplemented())
	}
	for _, row := range resp.Msg.GetCases() {
		if !row.GetMatched() {
			t.Fatalf("development case %s did not match: %v", row.GetId(), row.GetDifferences())
		}
	}
}

func TestRunCalibrationInventoryIncludesDevelopmentOutcomes(t *testing.T) {
	h := NewHandlerWithDeps(Deps{CalibrationRoot: filepath.Join("..", "..", "internal", "testquality", "testdata")})
	resp, err := h.RunCalibration(context.Background(), connect.NewRequest(&validationv1.RunCalibrationRequest{Partition: "inventory"}))
	if err != nil {
		t.Fatalf("RunCalibration inventory: %v", err)
	}
	if resp.Msg.GetPartition() != "inventory" || len(resp.Msg.GetCases()) != int(resp.Msg.GetCorpus().GetImplemented()) {
		t.Fatalf("inventory response = partition %q cases=%d implemented=%d", resp.Msg.GetPartition(), len(resp.Msg.GetCases()), resp.Msg.GetCorpus().GetImplemented())
	}
}

func TestRunCalibrationUnknownHoldoutIsNotFound(t *testing.T) {
	h := NewHandlerWithDeps(Deps{CalibrationRoot: t.TempDir()})
	_, err := h.RunCalibration(context.Background(), connect.NewRequest(&validationv1.RunCalibrationRequest{Partition: "reviewed-holdout", HoldoutId: "missing"}))
	if connect.CodeOf(err) != connect.CodeNotFound {
		t.Fatalf("code = %v, want not found (err=%v)", connect.CodeOf(err), err)
	}
}

func TestRunCalibrationRefusesHoldoutLabelsAfterObservation(t *testing.T) {
	root := t.TempDir()
	holdout := filepath.Join(root, "holdouts", "h001")
	if err := os.MkdirAll(holdout, 0o755); err != nil {
		t.Fatal(err)
	}
	labels := []byte(`{"labelled_at":"2026-09-09T12:00:00Z","labels":[]}`)
	if err := os.WriteFile(filepath.Join(holdout, "labels.json"), labels, 0o644); err != nil {
		t.Fatal(err)
	}
	observations := []byte(`{"observed_at":"2026-09-09T11:00:00Z","observations":[]}`)
	if err := os.WriteFile(filepath.Join(holdout, "observations.json"), observations, 0o644); err != nil {
		t.Fatal(err)
	}
	h := NewHandlerWithDeps(Deps{CalibrationRoot: root})
	resp, err := h.RunCalibration(context.Background(), connect.NewRequest(&validationv1.RunCalibrationRequest{Partition: "reviewed-holdout", HoldoutId: "h001"}))
	if err != nil {
		t.Fatalf("RunCalibration late labels: %v", err)
	}
	if len(resp.Msg.GetHoldout()) != 0 || len(resp.Msg.GetLimitations()) != 1 || resp.Msg.GetLimitations()[0] != "holdout_labels_after_observation" {
		t.Fatalf("late-label response = %+v", resp.Msg)
	}
}

func TestFindingSourceFromDimension(t *testing.T) {
	spec := testSpec(t)
	if got := findingSource("LOW_COVERAGE", spec); got.String() != "FINDING_SOURCE_COVERAGE" {
		t.Errorf("LOW_COVERAGE source = %v, want coverage", got)
	}
	if got := findingSource("TEST_SKIPPED_OR_ONLY", spec); got.String() != "FINDING_SOURCE_STANDARDS" {
		t.Errorf("TEST_SKIPPED_OR_ONLY source = %v, want standards", got)
	}
}

// sharedHandlerWith builds a SharedHandler whose engine uses the fake
// discoverer, so ValidateScenario runs end-to-end without Code Facts.
func sharedHandlerWith(t *testing.T) *SharedHandler {
	t.Helper()
	svc := internalvalidation.New()
	svc.Spec = testSpec(t)
	svc.Discoverer = fakeDiscoverer{inv: goSurfaceInventory(t)}
	return NewSharedHandler(NewHandlerWithDeps(Deps{Service: svc, MaturitySpec: testSpec(t)}))
}

func stageNames(stages []*commonStage) []string {
	names := make([]string, 0, len(stages))
	for _, s := range stages {
		names = append(names, s.GetName())
	}
	return names
}

func hasStage(stages []*commonStage, name string) bool {
	for _, n := range stageNames(stages) {
		if n == name {
			return true
		}
	}
	return false
}

func TestValidateScenarioAttachesMetrics(t *testing.T) {
	h := sharedHandlerWith(t)
	resp, err := h.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo"}))
	if err != nil {
		t.Fatalf("ValidateScenario: %v", err)
	}
	m := resp.Msg.GetMetrics()
	if m == nil {
		t.Fatal("metrics must be attached to the shared validation response")
	}
	if m.GetWallClockMs() < 0 {
		t.Fatalf("wall clock must be non-negative, got %d", m.GetWallClockMs())
	}
	env := m.GetEnvironment()
	if env == nil {
		t.Fatal("metrics environment must be populated with the stdlib baseline")
	}
	if env.GetOs() != runtime.GOOS {
		t.Fatalf("env os = %q, want %q", env.GetOs(), runtime.GOOS)
	}
	if env.GetArch() != runtime.GOARCH {
		t.Fatalf("env arch = %q, want %q", env.GetArch(), runtime.GOARCH)
	}
	if env.GetNumCpu() != int32(runtime.NumCPU()) {
		t.Fatalf("env num_cpu = %d, want %d", env.GetNumCpu(), runtime.NumCPU())
	}
}

func TestValidateScenarioPacksNativeDetail(t *testing.T) {
	h := sharedHandlerWith(t)
	resp, err := h.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo"}))
	if err != nil {
		t.Fatalf("ValidateScenario: %v", err)
	}
	detail := resp.Msg.GetNativeDetail()
	if detail == nil {
		t.Fatal("native_detail must be packed in the shared response")
	}
	native := &validationv1.ValidateScenarioResponse{}
	if err := detail.UnmarshalTo(native); err != nil {
		t.Fatalf("native_detail unmarshal failed: %v", err)
	}
	if native.GetScenario() != "demo" {
		t.Fatalf("native scenario = %q, want demo", native.GetScenario())
	}
	if native.GetAssessment() == nil {
		t.Fatal("native assessment must remain available beside rich findings")
	}
	stages := native.GetEvidenceStages()
	if stages == nil || stages.GetExecuted() != "not_requested" || stages.GetReviewed() != "not_supplied" || stages.GetSourceRunId() == "" {
		t.Fatalf("shared static response lost evidence limits: %v", stages)
	}
	if native.GetTestQuality() == nil || native.GetTraceability() == nil {
		t.Fatal("shared response dropped quality or requirement evidence")
	}
	if len(native.GetFindings()) != 0 {
		t.Fatalf("expected clean fake scenario to have no native findings, got %d", len(native.GetFindings()))
	}
}

func TestFindingProjectionPreservesSuppressionReasons(t *testing.T) {
	got := findingToProto(internalvalidation.Finding{Severity: "error", Evidence: "original evidence", Suppressed: true, SuppressionReasons: []internalvalidation.SuppressionReason{{Reason: "migration", Owner: "team", Evidence: "record-1", ExpiresAt: "2027-01-01", Revisit: "release"}}})
	if got.GetSeverity() != "error" || got.GetEvidence() != "original evidence" {
		t.Fatal("suppression replaced original finding")
	}
	if len(got.GetSuppressionReasons()) != 1 {
		t.Fatalf("exception metadata lost: %v", got)
	}
	r := got.GetSuppressionReasons()[0]
	if r.GetReason() != "migration" || r.GetOwner() != "team" || r.GetEvidence() != "record-1" || r.GetExpiresAt() != "2027-01-01" || r.GetRevisit() != "release" {
		t.Fatalf("exception metadata changed: %v", r)
	}
}

func TestValidateTargetPreservesPackageKind(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.test/package\n\ngo 1.25\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	svc := internalvalidation.New()
	svc.Spec = testSpec(t)
	svc.Discoverer = fakeDiscoverer{inv: discovery.Inventory{Scenario: "api-core", TargetKind: "package", RootPath: root, Surfaces: []discovery.Surface{{ID: "package", Language: "go", RootPath: root, Status: "known"}}}}
	h := NewSharedHandler(NewHandlerWithDeps(Deps{Service: svc, MaturitySpec: svc.Spec}))
	resp, err := h.ValidateTarget(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateTargetRequest{Target: &commonv1.ValidationTarget{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PACKAGE, Id: "api-core"}, Path: root}))
	if err != nil {
		t.Fatalf("ValidateTarget: %v", err)
	}
	if resp.Msg.GetTarget().GetKind() != commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_PACKAGE {
		t.Fatalf("returned target = %v, want package", resp.Msg.GetTarget().GetKind())
	}
	if resp.Msg.GetStatus() == scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_UNSPECIFIED {
		t.Fatal("ValidateTarget returned unspecified status")
	}
	if resp.Msg.GetAssessment() == nil {
		t.Fatal("ValidateTarget must return an assessment")
	}
}

func TestPreviewFixReportsDeterministicCandidatesWithoutWriting(t *testing.T) {
	root := seedFixTarget(t)
	h := NewSharedHandler(NewHandlerWithDeps(Deps{MaturitySpec: testSpec(t)}))

	resp, err := h.PreviewFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: "demo",
		Path:     root,
	}))
	if err != nil {
		t.Fatalf("PreviewFix: %v", err)
	}
	if resp.Msg.GetApplied() {
		t.Fatal("preview must not mark response applied")
	}
	if len(resp.Msg.GetCandidates()) != 6 {
		t.Fatalf("candidate count = %d, want 6: %+v", len(resp.Msg.GetCandidates()), resp.Msg.GetCandidates())
	}
	vitePath := filepath.Join(root, "ui", "vite.config.ts")
	got, err := os.ReadFile(vitePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "setupFiles") || strings.Contains(string(got), "branches: 85") {
		t.Fatalf("preview wrote vite config:\n%s", got)
	}
}

func TestApplyFixWritesDeterministicCandidates(t *testing.T) {
	root := seedFixTarget(t)
	h := NewSharedHandler(NewHandlerWithDeps(Deps{MaturitySpec: testSpec(t)}))

	resp, err := h.ApplyFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: "demo",
		Path:     root,
		RuleIds:  []string{"UNIT_POLICY_PROJECTION_DRIFT"},
	}))
	if err != nil {
		t.Fatalf("ApplyFix: %v", err)
	}
	if !resp.Msg.GetApplied() {
		t.Fatal("apply must mark response applied")
	}
	if len(resp.Msg.GetCandidates()) != 5 {
		t.Fatalf("candidate count = %d, want 5", len(resp.Msg.GetCandidates()))
	}
	for _, c := range resp.Msg.GetCandidates() {
		if !c.GetApplied() {
			t.Fatalf("candidate not marked applied: %+v", c)
		}
	}
	vite, err := os.ReadFile(filepath.Join(root, "ui", "vite.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	// The native gate is untouched: without a measured baseline there is no
	// commitment to move it into.
	if !strings.Contains(string(vite), "setupFiles: ['./src/test-setup.ts']") ||
		!strings.Contains(string(vite), "branches: 70") ||
		!strings.Contains(string(vite), "reportOnFailure: true") ||
		!strings.Contains(string(vite), "include: ['src/**/*.{ts,tsx}']") ||
		!strings.Contains(string(vite), "'src/test-utils/**'") {
		t.Fatalf("vite config not repaired:\n%s", vite)
	}
	pkg, err := os.ReadFile(filepath.Join(root, "ui", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pkg), `"test": "vitest run"`) || !strings.Contains(string(pkg), `"test:coverage": "vitest run --coverage"`) {
		t.Fatalf("package scripts not repaired:\n%s", pkg)
	}
	renderHelper, err := os.ReadFile(filepath.Join(root, "ui", "src", "test-utils", "renderWithProviders.tsx"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(renderHelper), "renderWithProviders") {
		t.Fatalf("render helper not repaired:\n%s", renderHelper)
	}
	eslint, err := os.ReadFile(filepath.Join(root, "ui", "eslint.config.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(eslint), "no-restricted-imports") || !strings.Contains(string(eslint), "@/features/*/mocks/*") {
		t.Fatalf("eslint import ban not repaired:\n%s", eslint)
	}
}

// coverageGateTestingJSON is a react-vite profile whose ui role binds the ui
// workspace, with an optional coverage.committed member for the UI class.
func coverageGateTestingJSON(committed string) string {
	coverage := `{"minimum_percent": 85}`
	if committed != "" {
		coverage = `{"minimum_percent": 85, "committed": ` + committed + `}`
	}
	return `{
  "$schema": "../../../../scenarios/test-genie/schemas/testing.schema.json",
  "unit": {
    "policy_profile": {
      "version": "2.0.0",
      "template": {"id": "react-vite", "scenario_class": "react-vite"},
      "required_roles": [{"role": "ui", "policy_class": "react_vite_ui", "match": {"surface_id": "ui", "path": "ui"}}],
      "policy_classes": {
        "react_vite_ui": {
          "language": "typescript",
          "framework": "vitest",
          "coverage": ` + coverage + `
        }
      },
      "customization": {"mode": "monotonic", "waivers": []}
    }
  }
}`
}

func writeCoverageSummary(t *testing.T, root string, lines, statements, functions, branches int) {
	t.Helper()
	metric := func(covered int) string { return fmt.Sprintf(`{"total":100,"covered":%d}`, covered) }
	writeHandlerFile(t, filepath.Join(root, "ui", "coverage", "coverage-summary.json"), fmt.Sprintf(
		`{"total":{"lines":%s,"statements":%s,"functions":%s,"branches":%s},"src/App.tsx":{"lines":%s}}`,
		metric(lines), metric(statements), metric(functions), metric(branches), metric(lines)))
}

func applyFixRules(t *testing.T, root string, rules ...string) *scenariovalidationv1.FixResponse {
	t.Helper()
	h := NewSharedHandler(NewHandlerWithDeps(Deps{MaturitySpec: testSpec(t)}))
	resp, err := h.ApplyFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{Scenario: "demo", Path: root, RuleIds: rules}))
	if err != nil {
		t.Fatalf("ApplyFix: %v", err)
	}
	return resp.Msg
}

func TestApplyFixMovesNativeCoverageGateIntoCommittedFloor(t *testing.T) {
	root := seedFixTarget(t)
	writeHandlerFile(t, filepath.Join(root, ".vrooli", "testing.json"), coverageGateTestingJSON(""))
	writeCoverageSummary(t, root, 78, 79, 92, 65)

	applyFixRules(t, root, "UNIT_POLICY_PROJECTION_DRIFT")

	testing, _ := os.ReadFile(filepath.Join(root, ".vrooli", "testing.json"))
	if !strings.Contains(string(testing), `"committed": {"lines": 78, "statements": 79, "functions": 85, "branches": 65}`) {
		t.Fatalf("native gate was not adopted at the measured baseline:\n%s", testing)
	}
	vite, _ := os.ReadFile(filepath.Join(root, "ui", "vite.config.ts"))
	if strings.Contains(string(vite), "thresholds") {
		t.Fatalf("native thresholds must be removed once coverage.committed owns the gate:\n%s", vite)
	}
}

func TestApplyFixKeepsNativeGateWithoutCoverageMeasurement(t *testing.T) {
	root := seedFixTarget(t)
	writeHandlerFile(t, filepath.Join(root, ".vrooli", "testing.json"), coverageGateTestingJSON(""))

	resp := applyFixRules(t, root, "UNIT_POLICY_PROJECTION_DRIFT")

	vite, _ := os.ReadFile(filepath.Join(root, "ui", "vite.config.ts"))
	if !strings.Contains(string(vite), "branches: 70") {
		t.Fatalf("without a measured baseline the native gate must stay:\n%s", vite)
	}
	if !strings.Contains(strings.Join(resp.GetMessages(), "\n"), "no coverage artifact") {
		t.Fatalf("the fix must say why the gate was kept, messages=%v", resp.GetMessages())
	}
}

func TestApplyFixRatchetsCommittedFloorUpward(t *testing.T) {
	root := seedFixTarget(t)
	writeHandlerFile(t, filepath.Join(root, ".vrooli", "testing.json"), coverageGateTestingJSON(`{"lines": 78, "branches": 65}`))
	writeCoverageSummary(t, root, 83, 0, 0, 60)

	resp := applyFixRules(t, root, "COVERAGE_COMMITMENT_BEHIND")

	testing, _ := os.ReadFile(filepath.Join(root, ".vrooli", "testing.json"))
	if !strings.Contains(string(testing), `"committed": {"lines": 83, "branches": 65}`) {
		t.Fatalf("ratchet must raise lines and never lower branches:\n%s", testing)
	}
	if len(resp.GetCandidates()) != 1 || resp.GetCandidates()[0].GetRuleId() != "COVERAGE_COMMITMENT_BEHIND" {
		t.Fatalf("ratchet must touch only testing.json under its own rule, got %+v", resp.GetCandidates())
	}
}

func TestApplyFixRepairsVitestProjectionFieldsFromPolicy(t *testing.T) {
	root := seedFixTarget(t)
	writeHandlerFile(t, filepath.Join(root, ".vrooli", "testing.json"), `{
  "$schema": "../../../../scenarios/test-genie/schemas/testing.schema.json",
  "unit": {
    "policy_profile": {
      "version": "1.0.0",
      "template": {"id": "react-vite", "scenario_class": "react-vite"},
      "required_roles": [{"role": "ui", "policy_class": "react_vite_ui"}],
      "policy_classes": {
        "react_vite_ui": {
          "language": "typescript",
          "framework": "vitest",
          "coverage": {
            "minimum_percent": 88,
            "provider": "v8",
            "reporters": ["text", "json-summary", "json"]
          },
          "projection": {
            "settings": {
              "environment": "jsdom",
              "setup_files": ["./src/test-setup.ts"]
            }
          }
        }
      },
      "customization": {"mode": "monotonic", "waivers": []}
    }
  }
}`)
	writeHandlerFile(t, filepath.Join(root, "ui", "package.json"), `{
  "scripts": {
    "test": "vitest run",
    "test:coverage": "jest --coverage"
  },
  "devDependencies": {
    "vitest": "^3.0.0"
  }
}`)
	writeHandlerFile(t, filepath.Join(root, "ui", "vite.config.ts"), `export default {
  test: {
    environment: 'node',
    setupFiles: ['./src/legacy-setup.ts'],
    coverage: {
      provider: 'istanbul',
      reporter: ['text'],
      thresholds: {
        lines: 80,
        functions: 80,
        branches: 80,
        statements: 80,
      },
    },
  },
};
`)
	h := NewSharedHandler(NewHandlerWithDeps(Deps{MaturitySpec: testSpec(t)}))

	_, err := h.ApplyFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: "demo",
		Path:     root,
		RuleIds:  []string{"UNIT_POLICY_PROJECTION_DRIFT"},
	}))
	if err != nil {
		t.Fatalf("ApplyFix: %v", err)
	}

	pkg, err := os.ReadFile(filepath.Join(root, "ui", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(pkg), `"test:coverage": "vitest run --coverage"`) {
		t.Fatalf("package coverage script was not repaired:\n%s", pkg)
	}
	vite, err := os.ReadFile(filepath.Join(root, "ui", "vite.config.ts"))
	if err != nil {
		t.Fatal(err)
	}
	viteText := string(vite)
	for _, want := range []string{
		"environment: 'jsdom'",
		// Missing setup files are appended; scenario-specific ones survive.
		"setupFiles: ['./src/legacy-setup.ts', './src/test-setup.ts']",
		"provider: 'v8'",
		"reporter: ['text', 'json-summary', 'json']",
		"reportOnFailure: true",
		"include: ['src/**/*.{ts,tsx}']",
		"'src/test-utils/**'",
		// No measured baseline exists, so the native gate is kept as-is.
		"lines: 80",
	} {
		if !strings.Contains(viteText, want) {
			t.Fatalf("vite config missing %q after repair:\n%s", want, viteText)
		}
	}
}

func TestApplyFixDoesNotTreatCommentedImportBanAsRepaired(t *testing.T) {
	root := seedFixTarget(t)
	writeHandlerFile(t, filepath.Join(root, "ui", "eslint.config.js"), `export default [{
  rules: {
    // "no-restricted-imports" "@/test-utils/*" "@/features/*/mocks/*"
  },
}];
`)
	h := NewSharedHandler(NewHandlerWithDeps(Deps{MaturitySpec: testSpec(t)}))

	_, err := h.ApplyFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: "demo",
		Path:     root,
		RuleIds:  []string{"UNIT_POLICY_PROJECTION_DRIFT"},
	}))
	if err != nil {
		t.Fatalf("ApplyFix: %v", err)
	}
	eslint, err := os.ReadFile(filepath.Join(root, "ui", "eslint.config.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(eslint), `"no-restricted-imports": ["error"`) {
		t.Fatalf("commented import ban was not repaired:\n%s", eslint)
	}
}

func seedFixTarget(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	writeHandlerFile(t, filepath.Join(repo, "scenarios", "test-genie", "schemas", "testing.schema.json"), "{}\n")
	root := filepath.Join(repo, "scenarios", "demo")
	writeHandlerFile(t, filepath.Join(root, ".vrooli", "testing.json"), `{
  "$schema": "../../../../scripts/scenarios/testing/schemas/testing.schema.json",
  "unit": {
    "policy_profile": {
      "version": "1.0.0",
      "template": {"id": "react-vite", "scenario_class": "react-vite"},
      "required_roles": [{"role": "ui", "policy_class": "react_vite_ui"}],
      "policy_classes": {"react_vite_ui": {"language": "typescript", "framework": "vitest"}},
      "customization": {"mode": "monotonic", "waivers": []}
    }
  }
}`)
	writeHandlerFile(t, filepath.Join(root, "ui", "package.json"), `{
  "scripts": {
    "test": "jest"
  },
  "devDependencies": {
    "vitest": "^3.0.0"
  }
}`)
	writeHandlerFile(t, filepath.Join(root, "ui", "vite.config.ts"), `export default {
  test: {
    environment: 'jsdom',
    coverage: {
      thresholds: {
        lines: 85,
        functions: 85,
        branches: 70,
        statements: 85,
      },
    },
  },
};
`)
	return root
}

func writeHandlerFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestExecuteStageGatedByIncludeExecution proves the always-on stages
// (discover, static-analysis) appear regardless of the flag, while the execute
// stage appears ONLY when include_execution is set — a default validation's
// profile is never polluted by execute-path timing.
func TestExecuteStageGatedByIncludeExecution(t *testing.T) {
	t.Run("default omits execute", func(t *testing.T) {
		h := sharedHandlerWith(t)
		resp, err := h.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo"}))
		if err != nil {
			t.Fatalf("ValidateScenario: %v", err)
		}
		stages := resp.Msg.GetMetrics().GetStages()
		if !hasStage(stages, "discover") || !hasStage(stages, "static-analysis") {
			t.Fatalf("always-on stages missing: %v", stageNames(stages))
		}
		if hasStage(stages, "execute") {
			t.Fatalf("execute stage must be absent when include_execution=false: %v", stageNames(stages))
		}
	})

	t.Run("include_execution opens execute", func(t *testing.T) {
		h := sharedHandlerWith(t)
		resp, err := h.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo", IncludeExecution: true}))
		if err != nil {
			t.Fatalf("ValidateScenario: %v", err)
		}
		stages := resp.Msg.GetMetrics().GetStages()
		if !hasStage(stages, "discover") || !hasStage(stages, "static-analysis") {
			t.Fatalf("always-on stages missing: %v", stageNames(stages))
		}
		if !hasStage(stages, "execute") {
			t.Fatalf("execute stage must be present when include_execution=true: %v", stageNames(stages))
		}
	})
}

func TestSeverityToAssessment(t *testing.T) {
	cases := map[string]string{
		"error":   "FINDING_SEVERITY_ERROR",
		"warning": "FINDING_SEVERITY_WARNING",
		"info":    "FINDING_SEVERITY_INFO",
	}
	for in, want := range cases {
		if got := severityToAssessment(in); got != want {
			t.Errorf("severityToAssessment(%q) = %q, want %q", in, got, want)
		}
	}
}
