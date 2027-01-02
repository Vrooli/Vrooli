package policy

import (
	"context"
	"io"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
)

type fakeRunEvidenceClient struct {
	run       *runspb.RunInfo
	artifacts []*runspb.ArtifactRef
	metadata  *runspb.ArtifactRef
}

func (f fakeRunEvidenceClient) GetRun(_ context.Context, request *connect.Request[runspb.GetRunRequest]) (*connect.Response[runspb.GetRunResponse], error) {
	if request.Msg.GetTarget() != f.run.GetTarget() || request.Msg.GetRunId() != f.run.GetRunId() {
		return nil, connect.NewError(connect.CodeNotFound, io.EOF)
	}
	return connect.NewResponse(&runspb.GetRunResponse{Run: f.run}), nil
}

func (f fakeRunEvidenceClient) ListRunArtifacts(_ context.Context, _ *connect.Request[runspb.ListRunArtifactsRequest]) (*connect.Response[runspb.ListRunArtifactsResponse], error) {
	return connect.NewResponse(&runspb.ListRunArtifactsResponse{Artifacts: f.artifacts}), nil
}

func (f fakeRunEvidenceClient) GetRunArtifact(_ context.Context, _ *connect.Request[runspb.GetRunArtifactRequest]) (*connect.Response[runspb.GetRunArtifactResponse], error) {
	if f.metadata == nil {
		return nil, connect.NewError(connect.CodeNotFound, io.EOF)
	}
	return connect.NewResponse(&runspb.GetRunArtifactResponse{Artifact: f.metadata}), nil
}

func TestLoadRunReceiptProjectsOwningRunAndFindingsArtifact(t *testing.T) {
	run := fixtureRun()
	run.Phases[1].DurationSeconds = 1.001
	artifact := &runspb.ArtifactRef{
		Id: "opaque-findings-1", Kind: findingsArtifactKind, SizeBytes: int64(len(fixtureFindings)),
		Provenance: runspb.ArtifactProvenance_ARTIFACT_PROVENANCE_CATALOG,
	}
	metadata := *artifact
	metadata.AccessPath = findingsArtifactAccessPath("web-console", "run-142", artifact.GetId())
	metadata.AccessCapability = runspb.ArtifactAccessCapability_ARTIFACT_ACCESS_CAPABILITY_STREAM
	client := fakeRunEvidenceClient{run: run, artifacts: []*runspb.ArtifactRef{artifact}, metadata: &metadata}
	receipt, err := loadRunReceipt(context.Background(), client, func(_ string, writer io.Writer) (int64, error) {
		written, err := io.WriteString(writer, fixtureFindings)
		return int64(written), err
	}, "web-console", "run-142")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Identity.TreeDigest != run.GetTreeDigest() || receipt.Identity.GitSHA != run.GetGitSha() || receipt.Identity.PhaseSetDigest != run.GetPhaseSetDigest() || receipt.Identity.DescriptorSnapshotDigest != run.GetDescriptorSnapshotDigest() || receipt.Identity.ConfigurationFingerprint != run.GetExecutionConfigurationFingerprint() {
		t.Fatalf("source identity was not preserved: %+v", receipt.Identity)
	}
	if receipt.FindingsArtifact.State != "available" || receipt.FindingsArtifact.ArtifactID != artifact.GetId() || !strings.HasPrefix(receipt.FindingsArtifact.SHA256, "sha256:") {
		t.Fatalf("artifact identity was not retained: %+v", receipt.FindingsArtifact)
	}
	if len(receipt.Phases) != 2 || !receipt.Phases[0].Required || !receipt.Phases[1].Optional || !receipt.Phases[1].PolicyKnown {
		t.Fatalf("descriptor policy did not resolve phase disposition: %+v", receipt.Phases)
	}
	if got := receipt.Phases[1].Policy; got.ProviderReadiness != "best_effort" || got.ProviderLifecycle != "start_if_needed" || got.Freshness != "require_live_contract" {
		t.Fatalf("full frozen policy was not projected: %+v", got)
	}
	if receipt.Phases[1].DurationMS != 1001 {
		t.Fatalf("phase duration = %dms, want 1001ms", receipt.Phases[1].DurationMS)
	}
	if len(receipt.Phases[1].Findings) != 1 || receipt.Phases[1].Findings[0].RuleID != "performance.example_warning" || receipt.Phases[1].Findings[0].StableID != "afid:12345678" {
		t.Fatalf("canonical findings were not projected with identities: %+v", receipt.Phases[1].Findings)
	}
}

func TestProjectRunKeepsAnEmptyFrozenPolicyUnknown(t *testing.T) {
	run := fixtureRun()
	run.DescriptorSnapshot.Phases[1].Policy = &runspb.PhaseDescriptorPolicy{}

	receipt, err := projectRun(run)
	if err != nil {
		t.Fatal(err)
	}
	phase := receipt.Phases[1]
	if phase.PolicyKnown || phase.Required || phase.Optional {
		t.Fatalf("empty frozen policy must remain unknown and non-classified: %+v", phase)
	}
}

func TestMissingRequiredPhaseArtifactIsExplicitIncompleteEvidence(t *testing.T) {
	run := fixtureRun()
	run.Phases = nil // The plan required unit, but the retained phase result is absent.
	client := fakeRunEvidenceClient{run: run}
	receipt, err := loadRunReceipt(context.Background(), client, func(string, io.Writer) (int64, error) {
		t.Fatal("missing findings artifact must not be fetched")
		return 0, nil
	}, "web-console", "run-142")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.FindingsArtifact.State != "missing" || receipt.FindingsArtifact.ReasonCode != "findings_artifact_not_listed" {
		t.Fatalf("missing artifact was not explicit: %+v", receipt.FindingsArtifact)
	}
	if receipt.Phases[0].Status != "missing" || !receipt.Phases[0].Required {
		t.Fatalf("missing required phase disposition was not retained: %+v", receipt.Phases[0])
	}
	report, err := Replay(receipt, Proposal{Revision: "negative-control"}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if report.Baseline.Verdict != "incomplete" || len(report.Baseline.MissingRequired) != 1 || report.Baseline.MissingRequired[0] != "unit" || !report.Baseline.EvidenceUnavailable {
		t.Fatalf("synthetic missing-required control was not incomplete: %+v", report.Baseline)
	}
}

func TestArtifactIdentityMismatchIsUnavailable(t *testing.T) {
	run := fixtureRun()
	artifact := &runspb.ArtifactRef{Id: "opaque-findings-1", Kind: findingsArtifactKind, SizeBytes: int64(len(fixtureFindings))}
	metadata := *artifact
	metadata.AccessPath = "/wrong/path"
	metadata.AccessCapability = runspb.ArtifactAccessCapability_ARTIFACT_ACCESS_CAPABILITY_STREAM
	receipt, err := loadRunReceipt(context.Background(), fakeRunEvidenceClient{run: run, artifacts: []*runspb.ArtifactRef{artifact}, metadata: &metadata}, nil, "web-console", "run-142")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.FindingsArtifact.State != "unavailable" || receipt.FindingsArtifact.ReasonCode != "artifact_access_identity_mismatch" {
		t.Fatalf("artifact mismatch was hidden: %+v", receipt.FindingsArtifact)
	}
}

func TestPartialFindingsCoverageCannotProducePassingReplay(t *testing.T) {
	const body = `{"scenario":"web-console","runId":"run-142","phases":[{"name":"performance","findings":[{"code":"performance.warning","severity":2}]},{"name":"unexpected","findings":[{"code":"unattributed.blocker","severity":4}]}]}`
	artifact := &runspb.ArtifactRef{Id: "partial", Kind: findingsArtifactKind, SizeBytes: int64(len(body))}
	metadata := *artifact
	metadata.AccessPath = findingsArtifactAccessPath("web-console", "run-142", artifact.GetId())
	metadata.AccessCapability = runspb.ArtifactAccessCapability_ARTIFACT_ACCESS_CAPABILITY_STREAM
	client := fakeRunEvidenceClient{run: fixtureRun(), artifacts: []*runspb.ArtifactRef{artifact}, metadata: &metadata}
	receipt, err := loadRunReceipt(t.Context(), client, func(_ string, w io.Writer) (int64, error) {
		n, err := io.WriteString(w, body)
		return int64(n), err
	}, "web-console", "run-142")
	if err != nil {
		t.Fatal(err)
	}
	report, err := Replay(receipt, Proposal{Revision: "coverage-control"}, time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if report.FindingsArtifact.State != "partial" || report.Baseline.Verdict != "incomplete" || report.Proposed.Verdict != "incomplete" {
		t.Fatalf("partial evidence had a usable verdict: %+v", report)
	}
	if len(report.Findings) != 1 || report.Findings[0].RuleID != "performance.warning" {
		t.Fatalf("the known finding disappeared from the diagnostic report: %+v", report.Findings)
	}
}

const fixtureFindings = `{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","findings":[]},{"name":"performance","findings":[{"code":"performance.example_warning","stable_id":"afid:12345678","severity":2}]}]}`

func fixtureRun() *runspb.RunInfo {
	return &runspb.RunInfo{
		RunId: "run-142", Target: "web-console", Status: "passed", GitSha: "git-abc",
		TreeDigest: "td:build", SourceScope: "scenario:web-console", EvidenceTier: "strict", SourceStable: true,
		PlannedPhases: []string{"unit", "performance"}, PhaseSetDigest: "phase-set:abc",
		DescriptorSnapshotSchemaVersion: 2, DescriptorSnapshotDigest: "ds:abc", ExecutionConfigurationFingerprint: "execution-config:abc",
		Phases: []*runspb.PhaseInfo{{Name: "unit", Status: "passed", DurationSeconds: 12}, {Name: "performance", Status: "passed", DurationSeconds: 42}},
		DescriptorSnapshot: &runspb.RunDescriptorSnapshot{
			SchemaVersion: 2, Digest: "ds:abc",
			Phases: []*runspb.RunPhaseDescriptor{
				{Phase: "unit", Policy: &runspb.PhaseDescriptorPolicy{Selection: "default_when_applicable", ProviderReadiness: "required_when_applicable", ProviderLifecycle: "start_if_needed", Freshness: "require_live_contract", ResultGating: "gating", Unavailable: "fail"}},
				{Phase: "performance", Policy: &runspb.PhaseDescriptorPolicy{Selection: "explicit_only", ProviderReadiness: "best_effort", ProviderLifecycle: "start_if_needed", Freshness: "require_live_contract", ResultGating: "gating", Unavailable: "fail"}},
			},
		},
	}
}

func TestProjectRunRejectsAmbiguousPhaseEvidence(t *testing.T) {
	t.Run("results", func(t *testing.T) {
		run := fixtureRun()
		run.Phases = append(run.Phases, &runspb.PhaseInfo{Name: " Unit ", Status: "failed"})
		if _, err := projectRun(run); err == nil || !strings.Contains(err.Error(), "duplicate retained phase result") {
			t.Fatalf("contradictory phase results must be rejected, got %v", err)
		}
	})
	t.Run("descriptors", func(t *testing.T) {
		run := fixtureRun()
		run.DescriptorSnapshot.Phases = append(run.DescriptorSnapshot.Phases, &runspb.RunPhaseDescriptor{Phase: " Performance "})
		if _, err := projectRun(run); err == nil || !strings.Contains(err.Error(), "duplicate frozen phase descriptor") {
			t.Fatalf("ambiguous phase policy must be rejected, got %v", err)
		}
	})
}

func TestProjectRunRejectsMismatchedDescriptorIdentity(t *testing.T) {
	run := fixtureRun()
	run.DescriptorSnapshot.Digest = "ds:other"
	if _, err := projectRun(run); err == nil || !strings.Contains(err.Error(), "snapshot digest does not match") {
		t.Fatalf("unbound descriptor digest yielded %v", err)
	}
	run = fixtureRun()
	run.DescriptorSnapshot.SchemaVersion++
	if _, err := projectRun(run); err == nil || !strings.Contains(err.Error(), "schema version does not match") {
		t.Fatalf("unbound descriptor version yielded %v", err)
	}
}

func TestFindingsArtifactProjectsCachedPhaseProvenance(t *testing.T) {
	receipt, err := projectRun(fixtureRun())
	if err != nil {
		t.Fatal(err)
	}
	doc, err := parseFindingsArtifact([]byte(`{"scenario":"web-console","runId":"run-142","phases":[{"name":"unit","cacheHit":true,"cacheSourceRunId":"run-prior","findings":[]},{"name":"performance","findings":[]}]}`), "web-console", "run-142")
	if err != nil || !applyFindings(&receipt, doc) {
		t.Fatalf("failed to read canonical artifact: %v", err)
	}
	receipt.FindingsArtifact.State = "available"
	report, err := Replay(receipt, Proposal{Revision: "cache-audit"}, time.Now())
	if err != nil || !report.Phases[0].CacheHit || report.Phases[0].CacheSourceRunID != "run-prior" || report.Baseline.Verdict != "pass" {
		t.Fatalf("cached provenance was lost or changed the individual verdict: %+v, %v", report, err)
	}
}
