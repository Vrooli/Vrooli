package validationmatrix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	evidencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
	"google.golang.org/protobuf/proto"
)

type reportCall func(context.Context, *evidencev1.ReportTargetVerdictRequest) (*commonv1.TargetVerdict, error)

func (f reportCall) ReportTargetVerdict(ctx context.Context, request *connect.Request[evidencev1.ReportTargetVerdictRequest]) (*connect.Response[evidencev1.ReportTargetVerdictResponse], error) {
	result, err := f(ctx, request.Msg)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&evidencev1.ReportTargetVerdictResponse{Verdict: result}), nil
}

func desktopReporter(client DeploymentEvidenceClient) *DeploymentReporter {
	reporter := NewDeploymentReporter(client, "", "")
	// Controller Linux must never be mistaken for the observed Windows target.
	WithDeploymentIdentity("scenario-to-desktop", "scenario-to-desktop", "desktop", "linux")(reporter)
	return reporter
}

func candidateSelection(scenario string) MatrixSelection {
	selection := baseSelection()
	selection.ScenarioName = scenario
	selection.ArtifactDigest = layerDigest("retained final signed bytes")
	selection.DeploymentProfileID = "profile"
	selection.DeploymentGitCommit = "commit"
	selection.DesktopCandidate = &DesktopCandidate{
		CandidateID: "candidate-" + strings.Repeat("a", 64), ArtifactManifestDigest: "artifact-manifest-" + strings.Repeat("b", 64),
		DeliveryTargetID: "win-x64", Format: "nsis", ImmutableRef: "custody:object-1", SizeBytes: 27, InstallationScope: "current-user",
	}
	selection.Targets[0].Kind = TargetBridge
	selection.Targets[0].Descriptor = &domainv1.ValidationTargetDescriptor{TargetId: "bridge:observed", Available: true, Os: "windows", Architecture: "amd64"}
	selection.Journeys = []JourneySelection{{JourneyID: "reopen", ExecutionMode: "workflow", Required: true}}
	return selection
}

func observedWorkflow(request CellRequest) CellResult {
	cell := request.Cell
	binding := &domainv1.ValidationContext{
		ContextId: "resolved-context", ScenarioName: cell.ScenarioName, ArtifactDigest: cell.ArtifactDigest, TargetId: cell.TargetId,
		JourneyId: cell.JourneyId, ProfileId: "normal", IsolationLeaseId: "isolation-1",
	}
	observation := &domainv1.WorkflowObservation{RunId: request.RunID, CellId: cell.CellId, ProviderRunId: "run-provider", ExecutionId: "execution", Context: binding, PassedAssertions: 2}
	return CellResult{
		Disposition: domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS,
		Identity:    ExecutionIdentity{RunID: request.RunID, NodeID: "observed", JobID: "job-1", ArtifactDigest: cell.ArtifactDigest, InstallationScope: "current-user"},
		Evidence:    append(validEvidence(), &domainv1.LayeredEvidence{Kind: domainv1.LayeredEvidence_KIND_BAS_WORKFLOW, EvidenceId: "workflow", Uri: WorkflowSummaryURI(observation), Sha256: layerDigest("provider summary"), Redacted: true, Workflow: observation}),
	}
}

func catalogFor(selection MatrixSelection) ServiceOption {
	return WithCatalogResolver(catalogFunc(func(context.Context, string) (CatalogSnapshot, error) {
		return CatalogSnapshot{Journeys: selection.Journeys}, nil
	}))
}

func TestReportRetryAfterRestartPreservesObservationWithoutReexecution(t *testing.T) {
	for _, scenario := range []string{"vrooli-onboarding", "different-desktop"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			store, err := NewFileStore(dir)
			require.NoError(t, err)
			selection := candidateSelection(scenario)
			started := make(chan struct{})
			release := make(chan struct{})
			var first *evidencev1.ReportTargetVerdictRequest
			var executions atomic.Int32
			transport := localFunc(func(_ context.Context, request CellRequest) CellResult {
				executions.Add(1)
				return observedWorkflow(request)
			})
			fail := desktopReporter(reportCall(func(ctx context.Context, request *evidencev1.ReportTargetVerdictRequest) (*commonv1.TargetVerdict, error) {
				first = proto.Clone(request).(*evidencev1.ReportTargetVerdictRequest)
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				return nil, errors.New("lost acknowledgement")
			}))
			service := NewService(store, Executors{Bridge: transport}, catalogFor(selection), WithReleaseReporter(fail))
			run, err := service.Create(selection)
			require.NoError(t, err)
			_, err = service.Start(run.RunID)
			require.NoError(t, err)
			select {
			case <-started:
			case <-time.After(5 * time.Second):
				t.Fatal("report delivery did not start")
			}
			pending, ok := store.Get(run.RunID)
			require.True(t, ok)
			require.True(t, pending.ReleaseReport.Pending)
			require.False(t, pending.Gate.GetPassed())
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			_, err = service.Wait(ctx, run.RunID)
			require.ErrorIs(t, err, context.Canceled)
			close(release)
			failed, err := service.Wait(context.Background(), run.RunID)
			require.NoError(t, err)
			require.Equal(t, RunFailed, failed.State)
			require.False(t, failed.Gate.GetPassed())
			require.True(t, failed.ReleaseReport.ReportedAt.IsZero())
			require.Contains(t, failed.ReleaseReport.Error, "lost acknowledgement")
			require.Equal(t, "observed", failed.Cells[0].Identity.NodeID)
			verdict := first.GetVerdict()
			require.Equal(t, commonv1.Disposition_DISPOSITION_PASSED, verdict.GetDisposition())
			require.Equal(t, "release-grade", verdict.GetEvidenceClass())
			require.Equal(t, "windows", verdict.GetTarget().GetOs())
			require.Equal(t, "amd64", verdict.GetTarget().GetArchitecture())
			require.Equal(t, "nsis", verdict.GetTarget().GetFormat())
			require.Equal(t, "current-user", verdict.GetTarget().GetInstallationScope())
			require.Equal(t, "win-x64", verdict.GetTarget().GetDeliveryTargetId())
			require.Equal(t, "observed", verdict.GetTarget().GetBridgeNodeId())
			require.Equal(t, "job-1", verdict.GetTarget().GetBridgeJobId())
			require.Equal(t, selection.DesktopCandidate.CandidateID, verdict.GetCandidateId())
			require.Equal(t, selection.DesktopCandidate.ArtifactManifestDigest, verdict.GetArtifactManifestDigest())
			artifact := verdict.GetRefs()[len(verdict.GetRefs())-1]
			require.Equal(t, "nsis", artifact.GetKind())
			require.Equal(t, selection.DesktopCandidate.SizeBytes, artifact.GetSizeBytes())
			require.Equal(t, selection.DesktopCandidate.ImmutableRef, artifact.GetArtifactId())
			require.Equal(t, selection.ArtifactDigest, artifact.GetChecksum())
			require.True(t, failed.CompletedAt.Equal(verdict.GetCompletedAt().AsTime()))

			reopened, err := NewFileStore(dir)
			require.NoError(t, err)
			success := &fakeDeploymentClient{}
			service = NewService(reopened, Executors{Bridge: transport}, WithReleaseReporter(desktopReporter(success)))
			_, err = service.Start(run.RunID)
			require.NoError(t, err)
			completed, err := service.Wait(context.Background(), run.RunID)
			require.NoError(t, err)
			require.Equal(t, RunCompleted, completed.State)
			require.True(t, completed.Gate.GetPassed())
			require.False(t, completed.ReleaseReport.Pending)
			require.NotZero(t, completed.ReleaseReport.ReportedAt)
			require.Equal(t, 2, completed.ReleaseReport.Attempts)
			require.Empty(t, completed.ReleaseReport.Error)
			require.Equal(t, int32(1), executions.Load())
			require.True(t, proto.Equal(first, success.request), "retry changed delivery identity, time or references")
			_, err = service.Rerun(run.RunID, RerunSelector{Kind: RerunFailed})
			require.ErrorContains(t, err, "fresh execution")
		})
	}
}

func TestBoundEvidenceCannotSucceedWithoutDeliveryOrVerifiedScope(t *testing.T) {
	for _, name := range []string{"no reporter", "wrong scope", "wrong bytes", "different acknowledgement"} {
		t.Run(name, func(t *testing.T) {
			store, err := NewFileStore(t.TempDir())
			require.NoError(t, err)
			selection := candidateSelection("demo")
			opts := []ServiceOption{catalogFor(selection)}
			var delivered *commonv1.TargetVerdict
			if name != "no reporter" {
				opts = append(opts, WithReleaseReporter(desktopReporter(reportCall(func(_ context.Context, r *evidencev1.ReportTargetVerdictRequest) (*commonv1.TargetVerdict, error) {
					delivered = proto.Clone(r.Verdict).(*commonv1.TargetVerdict)
					if name == "different acknowledgement" {
						delivered.RunId = "another-run"
					}
					return delivered, nil
				}))))
			}
			service := NewService(store, Executors{Bridge: localFunc(func(_ context.Context, request CellRequest) CellResult {
				result := observedWorkflow(request)
				if name == "wrong scope" {
					result.Identity.InstallationScope = "all-users"
				}
				if name == "wrong bytes" {
					result.Identity.ArtifactDigest = layerDigest("rebuilt")
				}
				return result
			})}, opts...)
			run, err := service.Create(selection)
			require.NoError(t, err)
			_, err = service.Start(run.RunID)
			require.NoError(t, err)
			failed, err := service.Wait(context.Background(), run.RunID)
			require.NoError(t, err)
			require.Equal(t, RunFailed, failed.State)
			require.False(t, failed.Gate.GetPassed())
			if name == "no reporter" || name == "different acknowledgement" {
				require.True(t, failed.ReleaseReport.Pending)
				require.Zero(t, failed.ReleaseReport.ReportedAt)
				require.NotEmpty(t, failed.ReleaseReport.Error)
			} else {
				require.Equal(t, commonv1.Disposition_DISPOSITION_FAILED, delivered.GetDisposition())
				if name == "wrong scope" {
					require.Contains(t, failed.Gate.GetReason(), "installation scope")
				} else {
					require.Contains(t, failed.Gate.GetReason(), "artifact digest")
				}
			}
		})
	}
}

func TestStoppedMatrixNeverReportsPassingSubset(t *testing.T) {
	for _, state := range []RunState{RunCancelled, RunFailed} {
		store, err := NewFileStore(t.TempDir())
		require.NoError(t, err)
		reporter := &recordingReporter{}
		service := NewService(store, Executors{}, WithReleaseReporter(reporter))
		run, err := service.Create(baseSelection())
		require.NoError(t, err)
		run.State = RunRunning
		run.Cells[0].State = CellCompleted
		run.Cells[0].Cell.Disposition = domainv1.ValidationDisposition_VALIDATION_DISPOSITION_PASS
		run.Cells[0].Cell.Evidence = validEvidence()
		require.NoError(t, store.Save(run))
		if state == RunCancelled {
			require.NoError(t, service.Abort(run.RunID))
		} else {
			require.NoError(t, service.MarkStale(run.RunID))
		}
		final, err := service.Wait(context.Background(), run.RunID)
		require.NoError(t, err)
		require.Equal(t, state, final.State)
		require.False(t, final.Gate.GetPassed())
		require.False(t, reporter.verdict.Gate.GetPassed())
		require.Equal(t, 1, reporter.called)
	}
}

func TestCandidateSelectionFreezesRequiredJourneysAndBytes(t *testing.T) {
	store, err := NewFileStore(t.TempDir())
	require.NoError(t, err)
	selection := candidateSelection("demo")
	selection.Metadata = map[string]string{"proof": "original"}
	selection.Journeys[0].Requirements = []string{"saved result"}
	selection.IdempotencyKey = "key"
	service := NewService(store, Executors{}, catalogFor(selection))
	run, err := service.Create(selection)
	require.NoError(t, err)
	run.Selection.Metadata["proof"] = "modified"
	run.Selection.DesktopCandidate.ImmutableRef = "different"
	run.Selection.Journeys[0].Requirements[0] = "modified"
	run.Rows[0].ID = "modified"
	persisted, _ := store.Get(run.RunID)
	require.Equal(t, "original", persisted.Selection.Metadata["proof"])
	require.Equal(t, "custody:object-1", persisted.Selection.DesktopCandidate.ImmutableRef)
	require.Equal(t, "saved result", persisted.Selection.Journeys[0].Requirements[0])
	require.NotEqual(t, "modified", persisted.Rows[0].ID)
	selection.ArtifactDigest = layerDigest("rebuilt at same commit")
	_, err = service.Create(selection)
	require.ErrorContains(t, err, "another selection")
	selection.ArtifactDigests = map[string]string{"bridge:observed": layerDigest("different")}
	_, err = service.Create(selection)
	require.ErrorContains(t, err, "inconsistent")
	all := candidateSelection("demo")
	all.Journeys = append(all.Journeys, JourneySelection{JourneyID: "required", Required: true, ExecutionMode: "workflow"})
	_, err = NewService(store, Executors{}, catalogFor(all)).Create(candidateSelection("demo"))
	require.ErrorContains(t, err, "omitted required")
}

func TestUpdateDoesNotExposeUncommittedEvidence(t *testing.T) {
	dir := t.TempDir()
	store, err := NewFileStore(dir)
	require.NoError(t, err)
	run, err := NewService(store, Executors{}).Create(baseSelection())
	require.NoError(t, err)
	info, err := os.Stat(filepath.Join(dir, run.RunID+".json"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0600), info.Mode().Perm())
	store.dataDir = filepath.Join(dir, "no-such-directory")
	require.False(t, store.Update(run.RunID, func(r *MatrixRun) { r.State = RunCompleted }))
	snapshot, _ := store.Get(run.RunID)
	require.Equal(t, RunQueued, snapshot.State)
}
