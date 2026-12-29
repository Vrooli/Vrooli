package server

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"deployment-manager/deployments"
	evidencehandler "deployment-manager/handlers/evidence"
	ledger "deployment-manager/internal/evidence"
	"deployment-manager/internal/modules"
	reviews "deployment-manager/internal/readiness"
	"deployment-manager/internal/testutil"
	"deployment-manager/readiness"
	"deployment-manager/releases"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	matrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence"
	"github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Only the external desktop execution and authenticated principal are test
// doubles. The matrix, Connect wire, DM ledger, candidate store, profile
// requirements and readiness projection use the production owners.
type desktopFixture struct {
	scope string
	fail  bool
}

func receiptHash(text string) string { return fmt.Sprintf("sha256:%x", sha256.Sum256([]byte(text))) }

func (desktopFixture) Resolve(context.Context, string) (matrix.CatalogSnapshot, error) {
	return matrix.CatalogSnapshot{Journeys: []matrix.JourneySelection{{JourneyID: "saved-result-reopen", ExecutionMode: "workflow", Required: true}}}, nil
}

func (f desktopFixture) Execute(_ context.Context, req matrix.CellRequest) matrix.CellResult {
	cell := req.Cell
	result := matrix.CellResult{
		Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_FAILED,
		Identity:    matrix.ExecutionIdentity{RunID: req.RunID, NodeID: "machine", JobID: cell.CellId, ArtifactDigest: req.ArtifactDigest, InstallationScope: f.scope},
	}
	if f.fail {
		result.Reason = "saved result did not reopen"
		return result
	}
	result.Disposition = domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS
	for _, kind := range []domainv1.LayeredEvidence_Kind{domainv1.LayeredEvidence_KIND_BAS_WORKFLOW, domainv1.LayeredEvidence_KIND_TARGET, domainv1.LayeredEvidence_KIND_DESKTOP_RUNTIME, domainv1.LayeredEvidence_KIND_MACHINE_ASSERTION} {
		id := cell.CellId + "-" + kind.String()
		layer := &domainv1.LayeredEvidence{Kind: kind, EvidenceId: id, Uri: "fixture://" + id, Sha256: receiptHash(id), Redacted: true}
		if kind == domainv1.LayeredEvidence_KIND_BAS_WORKFLOW {
			layer.Workflow = &domainv1.WorkflowObservation{
				RunId: req.RunID, CellId: cell.CellId, ProviderRunId: "provider-" + cell.CellId, ExecutionId: "execution-" + cell.CellId, PassedAssertions: 2,
				Context: &domainv1.ValidationContext{ContextId: "context-" + cell.CellId, ScenarioName: cell.ScenarioName, TargetId: cell.TargetId, ArtifactDigest: req.ArtifactDigest, ProfileId: "normal", JourneyId: cell.JourneyId, IsolationLeaseId: "lease-" + cell.CellId},
			}
			layer.Uri = matrix.WorkflowSummaryURI(layer.Workflow)
		}
		result.Evidence = append(result.Evidence, layer)
	}
	return result
}

func TestDesktopEvidenceThroughWireReadinessAndApprovalGate(t *testing.T) {
	for _, tc := range []struct {
		scenario, os, deliveryID, format string
		scopes                           []string
	}{
		{"vrooli-onboarding", "windows", "win-x64", "nsis", []string{"current-user", "all-users"}},
		{"second-desktop", "windows", "win-x64", "nsis", []string{"current-user"}},
		{"linux-regression", "linux", "linux-x64", "appimage", []string{""}},
	} {
		t.Run(tc.scenario, func(t *testing.T) {
			ctx := t.Context()
			db := testutil.OpenSQLite(t)
			db.SetMaxOpenConns(1)
			require.NoError(t, modules.Initialize(ctx, db))
			repo := ledger.NewSQLRepository(db, "sqlite")
			candidates := releases.NewSQLRepository(db)
			store := reviews.NewSQLRepository(db, "sqlite")
			content := "synthetic final bytes " + tc.scenario
			artifact := releases.CandidateArtifact{
				Target:       releases.TargetIdentity{ID: tc.deliveryID, Platform: tc.os, OS: tc.os, Architecture: "x64", Format: tc.format},
				ImmutableRef: "s2d-custody:fixture-" + tc.scenario, Digest: receiptHash(content), SizeBytes: int64(len(content)),
				SignerRef: "fixture-signer", SignatureDigest: receiptHash("synthetic signature"),
			}
			candidate, err := candidates.RegisterCandidate(ctx, releases.Candidate{
				SourceRevision: "source", ProfileRevision: "profile-revision", DependencyLockDigest: receiptHash("dependencies"),
				PolicyDigest: receiptHash("policy"), Artifacts: []releases.CandidateArtifact{artifact},
			})
			require.NoError(t, err)
			id := readiness.ReviewIdentity{Scenario: tc.scenario, ProfileID: "profile", CandidateCommit: "source", CandidateID: candidate.ID,
				ArtifactDigest: candidate.ArtifactManifestDigest, Targets: []string{tc.deliveryID}, Channel: "staging", PolicyVersion: readiness.ChecklistVersion,
				DestinationRevisionID: "test-destination", AuthorizationEpoch: 1}
			review := &readiness.Review{Identity: id}
			_, err = store.CreateOrGet(ctx, review)
			require.NoError(t, err)
			approvals := deployments.NewSQLApprovalsRepository(db).WithEvidenceRepository(repo).WithCandidateLookup(func(ctx context.Context, profile, commit string) (*releases.CandidateRecord, error) {
				latest, err := store.LatestForCommit(ctx, profile, commit)
				if err != nil {
					return nil, err
				}
				return reviewCandidate(ctx, candidates, latest.Identity)
			})
			var targets []ledger.RequiredTarget
			for _, scope := range tc.scopes {
				targets = append(targets, ledger.RequiredTarget{Ramp: ledger.DesktopRamp, Platform: "desktop", OS: tc.os, Architecture: "amd64", Format: tc.format, DeliveryTargetID: tc.deliveryID, InstallationScope: scope, DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST})
			}
			require.NoError(t, approvals.SetRequiredTargets(ctx, id.ProfileID, targets))
			saved, err := approvals.GetRequiredTargets(ctx, id.ProfileID)
			require.NoError(t, err)
			require.ElementsMatch(t, targets, saved)
			authorized := func(context.Context) error { return nil }
			handler := evidencehandler.NewConnectHandler(repo).WithAuthorization(authorized).WithReadAuthorization(authorized).
				WithCoverage(approvals.ReviewCoverage).WithTargetAuthorization(func(_ context.Context, target *commonv1.EvidenceTarget) error {
				if target.GetRamp() != ledger.DesktopRamp {
					return fmt.Errorf("incorrect test principal")
				}
				return nil
			})
			_, mux := evidencev1connect.NewEvidenceServiceHandler(handler)
			server := httptest.NewServer(mux)
			defer server.Close()
			client := evidencev1connect.NewEvidenceServiceClient(server.Client(), server.URL)
			reporter := matrix.NewDeploymentReporter(client, "", "")
			matrix.WithDeploymentIdentity(ledger.DesktopRamp, ledger.DesktopRamp, "desktop", "linux")(reporter)
			producer := readiness.RampEvidenceProducer{Resolver: rampEvidenceResolver{repository: repo, candidates: candidates, targets: approvals}}
			policy := readiness.DefaultChecklist()
			criterion := policy.ByID()["ramp-evidence-complete"]
			// Deliberately inject a fixed clock. An unchanged report may be
			// delivered late without advancing its observation time.
			clock := time.Date(2026, 1, 2, 3, 4, 5, 123400000, time.UTC)
			run := func(scope string, fail bool) *matrix.MatrixRun {
				clock = clock.Add(time.Minute)
				f := desktopFixture{scope: scope, fail: fail}
				local, err := matrix.NewFileStore(t.TempDir())
				require.NoError(t, err)
				svc := matrix.NewService(local, matrix.Executors{Bridge: f}, matrix.WithReleaseReporter(reporter), matrix.WithCatalogResolver(f), matrix.WithClock(func() time.Time { return clock }))
				r, err := svc.Create(matrix.MatrixSelection{
					ScenarioName: id.Scenario, DeploymentProfileID: id.ProfileID, DeploymentGitCommit: id.CandidateCommit, ArtifactDigest: artifact.Digest,
					Targets:             []matrix.TargetSelection{{Kind: matrix.TargetBridge, Descriptor: &domainv1.ValidationTargetDescriptor{TargetId: "bridge:machine", Os: tc.os, Architecture: "amd64", Available: true}}},
					EnvironmentProfiles: []domainv1.ValidationEnvironmentProfile{domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL},
					DesktopCandidate:    &matrix.DesktopCandidate{DeliveryTargetID: tc.deliveryID, CandidateID: candidate.ID, ArtifactManifestDigest: id.ArtifactDigest, Format: tc.format, ImmutableRef: artifact.ImmutableRef, SizeBytes: artifact.SizeBytes, InstallationScope: scope},
				})
				require.NoError(t, err)
				_, err = svc.Start(r.RunID)
				require.NoError(t, err)
				finished, err := svc.Wait(ctx, r.RunID)
				require.NoError(t, err)
				require.Empty(t, finished.ReleaseReport.Error)
				require.Equal(t, !fail, finished.Gate.GetPassed())
				require.False(t, finished.ReleaseReport.Pending)
				return finished
			}
			coverage := func() *pb.EvidenceReview {
				res, err := client.GetEvidenceReview(ctx, connect.NewRequest(&pb.GetEvidenceReviewRequest{ProfileId: id.ProfileID, GitCommitHash: id.CandidateCommit}))
				require.NoError(t, err)
				return res.Msg
			}
			gate := func() *deployments.ReleaseGateStatus {
				status, err := approvals.CheckReleaseGate(ctx, id.ProfileID, id.CandidateCommit)
				require.NoError(t, err)
				return status
			}
			require.False(t, coverage().Ready)
			var first time.Time
			for index, scope := range tc.scopes {
				measured := run(scope, false)
				if index == 0 {
					first = measured.CompletedAt
				}
				require.Equal(t, index == len(tc.scopes)-1, coverage().Ready)
			}
			record, err := producer.Collect(ctx, id, criterion)
			require.NoError(t, err)
			require.Equal(t, readiness.SignalPassed, record.Status)
			require.True(t, first.Equal(record.ObservedAt), "readiness must preserve measurement time")
			require.NoError(t, readiness.RecheckRampEvidence(ctx, producer, policy, *review, []readiness.EvidenceItem{record}))
			pending := gate()
			require.False(t, pending.Ready)
			require.Equal(t, "approval_missing", pending.Reason)
			require.Equal(t, candidate.ID, pending.CandidateID)
			require.Len(t, pending.Targets, len(tc.scopes))
			for _, row := range pending.Targets {
				require.NotEmpty(t, row.ExpectedValidationID)
				require.Contains(t, record.Reference, row.EvidenceRunID)
			}
			if len(tc.scopes) > 1 {
				require.True(t, strings.HasPrefix(pending.Targets[0].ExpectedValidationID, "validation-set-"))
			}
			prior := coverage().Verdicts[0]
			newer := run(tc.scopes[0], true)
			submission := &pb.ReportTargetVerdictRequest{ProfileId: id.ProfileID, GitCommitHash: id.CandidateCommit, Verdict: prior}
			_, err = client.ReportTargetVerdict(ctx, connect.NewRequest(submission))
			require.NoError(t, err)
			changed := proto.Clone(submission).(*pb.ReportTargetVerdictRequest)
			changed.Verdict.Target.Architecture = "arm64"
			_, err = client.ReportTargetVerdict(ctx, connect.NewRequest(changed))
			require.Equal(t, connect.CodeAlreadyExists, connect.CodeOf(err))
			blocked := coverage()
			require.False(t, blocked.Ready)
			require.Len(t, blocked.Verdicts, len(tc.scopes)+1)
			require.Equal(t, newer.RunID, blocked.Verdicts[0].RunId)
			require.Equal(t, "target_evidence_failed", gate().Reason)
			require.ErrorContains(t, readiness.RecheckRampEvidence(ctx, producer, policy, *review, []readiness.EvidenceItem{record}), "target_evidence_failed")
			run(tc.scopes[0], false)
			require.True(t, coverage().Ready)
			require.ErrorContains(t, readiness.RecheckRampEvidence(ctx, producer, policy, *review, []readiness.EvidenceItem{record}), "changed since review")
			t.Logf("synthetic %s %s scopes=%v, %d observations accepted through Connect, delayed duplicate and conflicting retry checked, stale review refused, no approval", tc.deliveryID, tc.format, tc.scopes, len(coverage().Verdicts))
		})
	}
}

func TestCloudCoverageRequiresTheSelectedSourceRelease(t *testing.T) {
	id := readiness.ReviewIdentity{CandidateID: "candidate-" + strings.Repeat("a", 64), ArtifactDigest: "artifact-manifest-" + strings.Repeat("b", 64), Targets: []string{"linux-x64"}}
	intent := &releases.CandidateIntentRecord{CandidateIntent: releases.CandidateIntent{SourceReleaseDigest: strings.Repeat("c", 64)}}
	v := &commonv1.TargetVerdict{Target: &commonv1.EvidenceTarget{Ramp: "scenario-to-cloud", Platform: id.Targets[0], Os: "linux", DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST},
		Disposition: commonv1.Disposition_DISPOSITION_PASSED, EvidenceClass: "cloud-capability-profile", RunId: "cloud", CandidateId: id.CandidateID, ArtifactManifestDigest: id.ArtifactDigest, CompletedAt: timestamppb.Now(),
		Refs: []*commonv1.EvidenceRef{{Producer: "scenario-to-cloud", ArtifactId: "record", Kind: "record", Checksum: "sha256:" + intent.SourceReleaseDigest, CreatedAt: timestamppb.Now()}},
	}
	observe := func() readiness.RampEvidence { return cloudRampEvidence(id, intent, []*commonv1.TargetVerdict{v})[0] }
	require.Empty(t, observe().Reason)
	v.Refs[0].Checksum = receiptHash("another release")
	require.Equal(t, "cloud_source_mismatch", observe().Reason)
}
