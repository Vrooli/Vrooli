package execution

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	readinessv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/readiness"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
	validationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/validation"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"test-genie/internal/orchestrator"
)

const lpbsScenario = "landing-page-business-suite"

type readinessRoundTripper struct{ authorization string }

func (rt *readinessRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	rt.authorization = req.Header.Get("Authorization")
	body, err := proto.Marshal(&readinessv1.ReportEvidenceResponse{Accepted: true})
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/proto"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
		Request:    req,
	}, nil
}

func TestReadinessReporterDoesNotMutateInjectedHTTPClient(t *testing.T) {
	transport := &readinessRoundTripper{}
	client := &http.Client{Transport: transport}
	reporter, err := NewDeploymentManagerReadinessReporter("https://deployment-manager.example", "secret-token", client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reporter.client.ReportEvidence(context.Background(), connect.NewRequest(&readinessv1.ReportEvidenceRequest{})); err != nil {
		t.Fatalf("ReportEvidence: %v", err)
	}
	if client.Transport != transport {
		t.Fatal("constructor replaced the caller's HTTP transport")
	}
	if transport.authorization != "Bearer secret-token" {
		t.Fatalf("reporter authorization = %q, want its bearer token", transport.authorization)
	}
}

type recordingReadinessClient struct {
	request  *readinessv1.ReportEvidenceRequest
	requests []*readinessv1.ReportEvidenceRequest
	err      error
	rejected bool
}

type recordingReleaseComparator struct {
	target, predecessor, current string
	result                       ReleaseComparison
}

func (c *recordingReleaseComparator) CompareRelease(_ context.Context, target, predecessor, current string) (ReleaseComparison, error) {
	c.target, c.predecessor, c.current = target, predecessor, current
	return c.result, nil
}

func (c *recordingReadinessClient) ReportEvidence(_ context.Context, req *connect.Request[readinessv1.ReportEvidenceRequest]) (*connect.Response[readinessv1.ReportEvidenceResponse], error) {
	c.request = req.Msg
	c.requests = append(c.requests, req.Msg)
	if c.err != nil {
		return nil, c.err
	}
	return connect.NewResponse(&readinessv1.ReportEvidenceResponse{Accepted: !c.rejected, CriterionId: req.Msg.CriterionId, ProducerBinding: req.Msg.ProducerBinding, IdentityKey: "review"}), nil
}

func TestReadinessReporterReportsOnlyTerminalLPBSEvidenceProduction(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client}
	qualification := &validationv1.ReleaseQualificationIdentity{Scenario: lpbsScenario, ProfileId: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 3, CandidateId: "candidate-1", DestinationRevisionId: "destination-1", AuthorizationEpoch: 8}
	intent := &validationv1.ValidationIntent{Purpose: validationv1.ValidationPurpose_VALIDATION_PURPOSE_EVIDENCE_PRODUCTION, Targets: []*commonv1.ValidationTarget{{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SCENARIO, Id: lpbsScenario}}, ExpectedIdentity: &validationv1.SourceIdentity{Commit: qualification.GetCandidateCommit()}, ReleaseQualification: proto.Clone(qualification).(*validationv1.ReleaseQualificationIdentity), PinnedEvidenceProducer: &validationv1.PinnedEvidenceProducer{Provider: "owner", Producer: "journey"}}
	terminalAt := time.Unix(300, 0).UTC()
	receipt := &validationv1.ValidationReceipt{ReceiptId: "validation-123", State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, TerminalAt: timestamppb.New(terminalAt), ReleaseQualification: qualification, AdmittedIdentity: &validationv1.SourceIdentity{Identity: "ci:v1:lpbs"}, Children: []*validationv1.ChildOperation{{ChildId: "scenario:owner:evidence:journey", Owner: "test-genie", OperationId: "run-456", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED}}, ProducedEvidenceSet: &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: "validation-123", Producer: "journey", Target: lpbsScenario, RunId: "run-456", CandidateIdentity: "ci:v1:lpbs", CatalogDigest: "sha256:catalog"}}
	bindTestPackage(intent, receipt)
	if err := reporter.ReportEvidenceProduction(context.Background(), receipt, intent); err != nil {
		t.Fatalf("ReportEvidenceProduction() error = %v", err)
	}
	got := client.request
	if got == nil || got.GetCriterionId() != "desktop-package-qualified" || got.GetProducerBinding() != "test-genie.desktop.package-qualification" || got.GetStatus() != "passed" {
		t.Fatalf("reported LPBS observation = %#v", got)
	}
	if got.GetScenario() != lpbsScenario || got.GetCandidateId() != "candidate-1" || got.GetDestinationRevisionId() != "destination-1" || got.GetAuthorizationEpoch() != 8 || got.GetCandidateCommit() != "commit-1" || got.GetArtifactDigest() != "sha256:artifact" {
		t.Fatalf("reported identity = %#v", got)
	}
	if got.GetEvidenceReference() != "test-genie:validation-receipt:validation-123:run:run-456" || !got.GetObservedAt().AsTime().Equal(terminalAt) {
		t.Fatalf("reported receipt reference/time = %q %s", got.GetEvidenceReference(), got.GetObservedAt().AsTime())
	}
	if err := reporter.ReportEvidenceProduction(context.Background(), receipt, intent); err != nil || len(client.requests) != 2 || client.requests[0].GetEvidenceReference() != client.requests[1].GetEvidenceReference() {
		t.Fatalf("terminal retry was not stable: err=%v requests=%#v", err, client.requests)
	}
	client.rejected = true
	if err := reporter.ReportEvidenceProduction(context.Background(), receipt, intent); err == nil || !strings.Contains(err.Error(), "did not accept the evidence") {
		t.Fatalf("LPBS evidence rejection = %v, want surfaced owner refusal", err)
	}
}

func TestReadinessReporterReportsFailedLPBSEvidenceProductionAndFailsClosed(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client}
	qualification := &validationv1.ReleaseQualificationIdentity{Scenario: lpbsScenario, ProfileId: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 3, CandidateId: "candidate-1", DestinationRevisionId: "destination-1", AuthorizationEpoch: 8}
	intent := &validationv1.ValidationIntent{Purpose: validationv1.ValidationPurpose_VALIDATION_PURPOSE_EVIDENCE_PRODUCTION, Targets: []*commonv1.ValidationTarget{{Kind: commonv1.ValidationTargetKind_VALIDATION_TARGET_KIND_SCENARIO, Id: lpbsScenario}}, ExpectedIdentity: &validationv1.SourceIdentity{Commit: qualification.GetCandidateCommit()}, ReleaseQualification: proto.Clone(qualification).(*validationv1.ReleaseQualificationIdentity), PinnedEvidenceProducer: &validationv1.PinnedEvidenceProducer{Provider: "owner", Producer: "journey"}}
	receipt := &validationv1.ValidationReceipt{ReceiptId: "validation-failed", State: validationv1.ReceiptState_RECEIPT_STATE_FAILED, TerminalAt: timestamppb.New(time.Unix(301, 0).UTC()), ReleaseQualification: qualification, Children: []*validationv1.ChildOperation{{ChildId: "scenario:owner:evidence:journey", Owner: "test-genie", OperationId: "run-failed", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_FAILED}}}
	bindTestPackage(intent, receipt)
	if err := reporter.ReportEvidenceProduction(context.Background(), receipt, intent); err != nil || client.request.GetStatus() != "failed" {
		t.Fatalf("failed terminal evidence report = %#v err=%v", client.request, err)
	}
	client.err = errors.New("DM unavailable")
	if err := reporter.ReportEvidenceProduction(context.Background(), receipt, intent); err == nil {
		t.Fatal("reporting failure was accepted")
	}
}

func TestReadinessReporterDoesNotPromoteNormalSuiteToLPBSQualification(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client}
	receipt := &validationv1.ValidationReceipt{ReceiptId: "normal-suite", State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, TerminalAt: timestamppb.New(time.Now()), ReleaseQualification: &validationv1.ReleaseQualificationIdentity{Scenario: "demo"}}
	if err := reporter.ReportEvidenceProduction(context.Background(), receipt, &validationv1.ValidationIntent{}); err != nil || len(client.requests) != 0 {
		t.Fatalf("normal suite was reported as LPBS qualification: err=%v requests=%#v", err, client.requests)
	}
}

func TestDeploymentManagerReadinessReporterReportsPerformanceOnlyWhenMeasured(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: time.Now}
	request := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", ReleaseIdentity: &orchestrator.ReleaseIdentity{
		ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
	}}
	result := &orchestrator.SuiteExecutionResult{RunID: "run-performance", Verdict: orchestrator.SuiteVerdictPass, CompletedAt: time.Unix(200, 0).UTC(), Phases: []orchestrator.PhaseExecutionResult{{Name: "performance", Status: "passed"}}}
	if err := reporter.Report(context.Background(), request, result); err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if len(client.requests) != 2 || client.requests[1].GetCriterionId() != performanceCriterion || client.requests[1].GetProducerBinding() != performanceBinding || client.requests[1].GetStatus() != "passed" {
		t.Fatalf("reported evidence = %#v", client.requests)
	}
}

func TestDeploymentManagerReadinessReporterReportsOnlyAttributedTerminalSuite(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: func() time.Time { return time.Unix(100, 0).UTC() }}
	completed := time.Unix(200, 0).UTC()
	err := reporter.Report(context.Background(), orchestrator.SuiteExecutionRequest{
		ScenarioName: "demo",
		ReleaseIdentity: &orchestrator.ReleaseIdentity{
			ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact",
			Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 2,
			CandidateID: "candidate-1", DestinationRevisionID: "destination-1", AuthorizationEpoch: 4,
		},
	}, &orchestrator.SuiteExecutionResult{RunID: "run-1", Verdict: orchestrator.SuiteVerdictPass, CompletedAt: completed})
	if err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if client.request == nil {
		t.Fatal("ReportEvidence was not called")
	}
	if client.request.GetScenario() != "demo" || client.request.GetCriterionId() != suiteStateCriterion || client.request.GetProducerBinding() != suiteStateBinding {
		t.Fatalf("request routing = scenario %q criterion %q binding %q", client.request.GetScenario(), client.request.GetCriterionId(), client.request.GetProducerBinding())
	}
	if client.request.GetStatus() != "passed" || client.request.GetEvidenceReference() != "test-genie:run:run-1" || client.request.GetArtifactDigest() != "sha256:artifact" {
		t.Fatalf("request attribution = %#v", client.request)
	}
	if got := client.request.GetObservedAt().AsTime(); !got.Equal(completed) {
		t.Fatalf("observed_at = %s, want %s", got, completed)
	}
}

func TestDeploymentManagerReadinessReporterReportsReleaseComparison(t *testing.T) {
	client := &recordingReadinessClient{}
	comparator := &recordingReleaseComparator{result: ReleaseComparison{
		Verdict: "clean", Behavior: "clean", Coverage: "measured", Compatibility: "compatible", Provenance: "strict",
	}}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: time.Now, comparator: comparator}
	request := orchestrator.SuiteExecutionRequest{ScenarioName: "scenario:demo", ReleaseIdentity: &orchestrator.ReleaseIdentity{
		ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2, PredecessorRunID: "run-before",
	}}
	if err := reporter.Report(context.Background(), request, &orchestrator.SuiteExecutionResult{RunID: "run-current", Verdict: orchestrator.SuiteVerdictPass}); err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if comparator.target != "demo" || comparator.predecessor != "run-before" || comparator.current != "run-current" {
		t.Fatalf("comparison inputs = %#v", comparator)
	}
	if len(client.requests) != 2 || client.requests[1].GetCriterionId() != regressionCriterion || client.requests[1].GetProducerBinding() != regressionBinding || client.requests[1].GetStatus() != "passed" {
		t.Fatalf("reported comparison evidence = %#v", client.requests)
	}
}

func TestDeploymentManagerReadinessReporterReportsPerformanceAndComparison(t *testing.T) {
	client := &recordingReadinessClient{}
	comparator := &recordingReleaseComparator{result: ReleaseComparison{
		Verdict: "clean", Behavior: "clean", Coverage: "measured", Compatibility: "compatible", Provenance: "strict",
	}}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: time.Now, comparator: comparator}
	request := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", ReleaseIdentity: &orchestrator.ReleaseIdentity{
		ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2, PredecessorRunID: "run-before",
	}}
	result := &orchestrator.SuiteExecutionResult{RunID: "run-current", Verdict: orchestrator.SuiteVerdictPass, Phases: []orchestrator.PhaseExecutionResult{{Name: "performance", Status: "passed"}}}
	if err := reporter.Report(context.Background(), request, result); err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if len(client.requests) != 3 {
		t.Fatalf("reported evidence count = %d, want suite, performance, and comparison", len(client.requests))
	}
	if client.requests[1].GetCriterionId() != performanceCriterion || client.requests[2].GetCriterionId() != regressionCriterion {
		t.Fatalf("reported criteria = %q, %q, %q", client.requests[0].GetCriterionId(), client.requests[1].GetCriterionId(), client.requests[2].GetCriterionId())
	}
}

func TestDeploymentManagerReadinessReporterFailsComparisonClosed(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: time.Now}
	err := reporter.Report(context.Background(), orchestrator.SuiteExecutionRequest{ScenarioName: "demo", ReleaseIdentity: &orchestrator.ReleaseIdentity{
		ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2, PredecessorRunID: "run-before",
	}}, &orchestrator.SuiteExecutionResult{RunID: "run-current", Verdict: orchestrator.SuiteVerdictPass})
	if err == nil || !strings.Contains(err.Error(), "predecessor comparison") {
		t.Fatalf("Report() error = %v, want closed comparison error", err)
	}
	if len(client.requests) != 1 || client.requests[0].GetCriterionId() != suiteStateCriterion {
		t.Fatalf("comparison should not be reported without a comparator: %#v", client.requests)
	}
}

func TestDeploymentManagerReadinessReporterRejectsIncompleteIdentity(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: time.Now}
	err := reporter.Report(context.Background(), orchestrator.SuiteExecutionRequest{
		ScenarioName:    "demo",
		ReleaseIdentity: &orchestrator.ReleaseIdentity{ProfileID: "profile-1"},
	}, &orchestrator.SuiteExecutionResult{RunID: "run-1", Verdict: orchestrator.SuiteVerdictPass})
	if err == nil {
		t.Fatal("Report() accepted incomplete release identity")
	}
	if client.request != nil {
		t.Fatal("ReportEvidence was called for incomplete identity")
	}
}

func TestDeploymentManagerReadinessReporterRequiresOwnerAcceptance(t *testing.T) {
	client := &recordingReadinessClient{rejected: true}
	reporter := &DeploymentManagerReadinessReporter{client: client, now: time.Now}
	request := orchestrator.SuiteExecutionRequest{ScenarioName: "demo", ReleaseIdentity: &orchestrator.ReleaseIdentity{
		ProfileID: "profile-1", CandidateCommit: "commit-1", ArtifactDigest: "sha256:artifact", Targets: []string{"linux"}, Channel: "stable", PolicyVersion: 2,
	}}
	err := reporter.Report(context.Background(), request, &orchestrator.SuiteExecutionResult{RunID: "run-rejected", Verdict: orchestrator.SuiteVerdictPass})
	if err == nil || !strings.Contains(err.Error(), "did not accept suite-state-known evidence") {
		t.Fatalf("Report() error = %v, want owner rejection", err)
	}
}

func TestWebConsoleDownloadQualification(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client}
	const app = "web-console"
	q := &validationv1.ReleaseQualificationIdentity{Scenario: app, ProfileId: "desktop", CandidateCommit: "revision", ArtifactDigest: "manifest", Targets: []string{"linux-x64"}, Channel: "stable", PolicyVersion: 5, CandidateId: "candidate", DestinationRevisionId: "destination", AuthorizationEpoch: 1}
	artifact := &validationv1.S2DCandidateArtifactBinding{ObjectId: "custody"}
	intent := &validationv1.ValidationIntent{
		Purpose: validationv1.ValidationPurpose_VALIDATION_PURPOSE_EVIDENCE_PRODUCTION, Targets: []*commonv1.ValidationTarget{{Id: app}}, ExpectedIdentity: &validationv1.SourceIdentity{Commit: q.CandidateCommit}, ReleaseQualification: q, S2DCandidateArtifact: artifact,
		PinnedEvidenceProducer: &validationv1.PinnedEvidenceProducer{Provider: app, Producer: "journey-qualification"},
	}
	receipt := &validationv1.ValidationReceipt{ReceiptId: "receipt", State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, TerminalAt: timestamppb.Now(), ReleaseQualification: q, S2DCandidateArtifact: artifact, AdmittedIdentity: &validationv1.SourceIdentity{Identity: "source"},
		Children:            []*validationv1.ChildOperation{{Owner: "test-genie", ChildId: "scenario:web-console:evidence:journey-qualification", OperationId: "run", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED}},
		ProducedEvidenceSet: &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: "receipt", Producer: "journey-qualification", Target: app, RunId: "run", CandidateIdentity: "source"}}
	bindTestPackage(intent, receipt)
	if err := reporter.ReportEvidenceProduction(t.Context(), receipt, intent); err != nil {
		t.Fatal(err)
	}
	if client.request.GetCriterionId() != "desktop-package-qualified" || client.request.GetProducerBinding() != "test-genie.desktop.package-qualification" || client.request.GetStatus() != "passed" {
		t.Fatal(client.request)
	}
	receipt.S2DCandidateArtifact = &validationv1.S2DCandidateArtifactBinding{ObjectId: "wrong"}
	if err := reporter.ReportEvidenceProduction(t.Context(), receipt, intent); err == nil {
		t.Fatal("accepted evidence for other custody object")
	}
	receipt.S2DCandidateArtifact = artifact
	intent.PinnedEvidenceProducer.Producer = "cloud-journey-qualification"
	if err := reporter.ReportEvidenceProduction(t.Context(), receipt, intent); err == nil {
		t.Fatal("accepted legacy cloud evidence")
	}
}

func bindTestPackage(intent *validationv1.ValidationIntent, receipt *validationv1.ValidationReceipt) {
	q := receipt.ReleaseQualification
	provider := q.Scenario
	intent.PinnedEvidenceProducer = &validationv1.PinnedEvidenceProducer{Provider: provider, Producer: "journey-qualification"}
	pkg := &validationv1.S2DCandidateArtifactBinding{
		ObjectId: "custody", Platform: "linux", Architecture: "x64", Format: "appimage", SizeBytes: 1024, SignerRef: "gpg:" + strings.Repeat("A", 40), SignatureDigest: "sha512:" + strings.Repeat("c", 128),
		Target: q.Targets[0], TargetArtifactDigest: "sha256:" + strings.Repeat("1", 64), SourceReleaseDigest: strings.Repeat("b", 64),
		Qualification: &validationv1.S2DQualificationIdentity{Scenario: provider, ProfileId: q.ProfileId, CandidateCommit: q.CandidateCommit, ArtifactManifestDigest: q.ArtifactDigest,
			Target: q.Targets[0], Channel: q.Channel, PolicyVersion: q.PolicyVersion, CandidateId: q.CandidateId, DestinationRevisionId: q.DestinationRevisionId, AuthorizationEpoch: q.AuthorizationEpoch}}
	if q.Targets[0] == "win-x64" {
		pkg.Platform = "windows"
		pkg.Format = "nsis"
		pkg.SignerRef = "authenticode:" + strings.Repeat("A", 40)
		pkg.InstallationScopes = []string{"all-users", "current-user"}
		pkg.PayloadDigest = "sha256:" + strings.Repeat("c", 64)
		pkg.InventoryDigest = "sha256:" + strings.Repeat("e", 64)
	}
	intent.S2DCandidateArtifact = pkg
	receipt.S2DCandidateArtifact = proto.Clone(pkg).(*validationv1.S2DCandidateArtifactBinding)
	if len(receipt.GetChildren()) > 0 {
		receipt.Children[0].ChildId = "scenario:" + provider + ":evidence:journey-qualification"
	}
	if receipt.GetState() != validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED {
		return
	}
	receipt.AdmittedIdentity.Commit = q.CandidateCommit
	receipt.ObservedIdentity = proto.Clone(receipt.AdmittedIdentity).(*validationv1.SourceIdentity)
	set := receipt.ProducedEvidenceSet
	set.Producer = "journey-qualification"
	set.CatalogDigest = "ac:sha256:" + strings.Repeat("1", 64)
	set.Artifacts = []*commonv1.EvidenceRef{{Producer: provider, ArtifactId: "package-output", Checksum: strings.Repeat("a", 64), Kind: "json", CreatedAt: receipt.TerminalAt, SizeBytes: 9}}
	if pkg.Platform == "windows" {
		raw, err := deliveryramp.WindowsPackageReport(deliveryramp.QualificationCoordinate(pkg))
		if err != nil {
			panic(err)
		}
		set.Artifacts[0].SizeBytes = int64(len(raw))
		set.Artifacts[0].Checksum = fmt.Sprintf("%x", sha256.Sum256(raw))
	}
}

func TestWindowsPackageQualificationDoesNotReportNativeDelivery(t *testing.T) {
	client := &recordingReadinessClient{}
	reporter := &DeploymentManagerReadinessReporter{client: client}
	q := &validationv1.ReleaseQualificationIdentity{Scenario: "field-notes", ProfileId: "field-notes/desktop", CandidateCommit: "revision", ArtifactDigest: "manifest", Targets: []string{"win-x64"}, Channel: "stable", PolicyVersion: 6, CandidateId: "candidate", DestinationRevisionId: "destination", AuthorizationEpoch: 1}
	intent := &validationv1.ValidationIntent{Purpose: validationv1.ValidationPurpose_VALIDATION_PURPOSE_EVIDENCE_PRODUCTION, Targets: []*commonv1.ValidationTarget{{Id: q.Scenario}}, ReleaseQualification: q, ExpectedIdentity: &validationv1.SourceIdentity{Commit: q.CandidateCommit}}
	receipt := &validationv1.ValidationReceipt{ReceiptId: "receipt", State: validationv1.ReceiptState_RECEIPT_STATE_SUCCEEDED, TerminalAt: timestamppb.Now(), ReleaseQualification: q, AdmittedIdentity: &validationv1.SourceIdentity{Identity: "source"},
		Children:            []*validationv1.ChildOperation{{Owner: "test-genie", OperationId: "run", State: validationv1.ChildOperationState_CHILD_OPERATION_STATE_SUCCEEDED}},
		ProducedEvidenceSet: &scenariovalidationv1.RetainedEvidenceSet{ProducerReceiptId: "receipt", Target: q.Scenario, RunId: "run", CandidateIdentity: "source"}}
	bindTestPackage(intent, receipt)
	if err := reporter.ReportEvidenceProduction(t.Context(), receipt, intent); err != nil {
		t.Fatal(err)
	}
	if len(client.requests) != 1 || client.request.CriterionId != "desktop-package-qualified" || client.request.Status != "passed" || client.request.Targets[0] != "win-x64" {
		t.Fatal(client.request)
	}
	for _, change := range []func(*validationv1.ValidationReceipt){
		func(r *validationv1.ValidationReceipt) { r.S2DCandidateArtifact.Format = "appimage" },
		func(r *validationv1.ValidationReceipt) {
			r.S2DCandidateArtifact.InstallationScopes = []string{"all-users"}
		},
		func(r *validationv1.ValidationReceipt) { r.ProducedEvidenceSet.Artifacts = nil },
		func(r *validationv1.ValidationReceipt) {
			launch := []byte("{\"launch\":\"passed\"}\n")
			r.ProducedEvidenceSet.Artifacts[0].ArtifactId = "desktop-package.json"
			r.ProducedEvidenceSet.Artifacts[0].SizeBytes = int64(len(launch))
			r.ProducedEvidenceSet.Artifacts[0].Checksum = fmt.Sprintf("%x", sha256.Sum256(launch))
		},
		func(r *validationv1.ValidationReceipt) {
			r.ProducedEvidenceSet.Artifacts[0].Checksum = strings.Repeat("1", 64)
		},
		func(r *validationv1.ValidationReceipt) { r.ProducedEvidenceSet.Artifacts[0].SizeBytes++ },
		func(r *validationv1.ValidationReceipt) { r.ProducedEvidenceSet.CatalogDigest = "launch" },
		func(r *validationv1.ValidationReceipt) { r.ObservedIdentity.Identity = "changed" },
		func(r *validationv1.ValidationReceipt) { r.Children[0].OperationId = "other" },
		func(r *validationv1.ValidationReceipt) { r.Children = nil },
	} {
		invalid := proto.Clone(receipt).(*validationv1.ValidationReceipt)
		change(invalid)
		if err := reporter.ReportEvidenceProduction(t.Context(), invalid, intent); err == nil || len(client.requests) != 1 {
			t.Fatal("a different receipt reached readiness")
		}
	}
}
