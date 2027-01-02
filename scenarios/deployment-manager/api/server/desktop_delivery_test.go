package server

import (
	"context"
	"deployment-manager/releases"
	"fmt"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"deployment-manager/deployments"
	evidencehandler "deployment-manager/handlers/evidence"
	ledger "deployment-manager/internal/evidence"
	"deployment-manager/internal/modules"
	"deployment-manager/internal/testutil"
	"deployment-manager/readiness"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"
	matrix "github.com/vrooli/vrooli/packages/delivery-ramp-go/validationmatrix"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/evidence/evidencev1connect"
	domainv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-desktop/v1/domain"
)

type publishedWindowsFixture struct{ previous *releases.Release }

func (f publishedWindowsFixture) PublishedPredecessor(context.Context, releases.PredecessorQuery) (*releases.Release, error) {
	return f.previous, nil
}

type installedDesktopFixture struct {
	clock func() time.Time
	desktopFixture
	current, previous string
	mutate            func(*matrix.WindowsDelivery)
}

func (f installedDesktopFixture) Execute(ctx context.Context, req matrix.CellRequest) matrix.CellResult {
	result := f.desktopFixture.Execute(ctx, req)
	if f.previous == "" {
		return result
	}
	start := f.clock()
	at := func(n int) time.Time { return start.Add(time.Duration(n) * time.Second) }
	task := receiptHash("synthetic saved result")
	w := &matrix.WindowsDelivery{
		InstalledPackage: f.current, PredecessorPackage: f.previous, RecoveredPackage: f.previous, ReplacedPackage: f.current,
		WorkflowSHA256: result.Evidence[0].Sha256, SavedTask: task, ReopenedTask: task, RecoveredTask: task, ReplacedTask: task, PreservedTask: task,
		WorkArea: matrix.DesktopRect{Left: -1440, Right: 0, Bottom: 900}, Window: matrix.DesktopRect{Left: -1420, Top: 10, Right: -20, Bottom: 850},
		InstalledAt: at(1), SavedAt: at(2), ReopenedAt: at(3), InterruptedAt: at(4), RecoveredAt: at(5), ReplacedAt: at(6), UninstalledAt: at(7),
		RemovedFiles: 7,
	}
	if f.mutate != nil {
		f.mutate(w)
	}
	result.Identity.Windows = w
	return result
}

// The native executor and the verified principal are test doubles. Both
// directions use real owner handlers and the actual redacted matrix view.
func TestWindowsDeliveryReadinessReopensEveryMeasuredScope(t *testing.T) {
	ctx := t.Context()
	f := newPackageReview(t, "second-desktop", fixtureWindowsPackage())
	id := f.identity
	pkg, err := f.candidate.Candidate.WindowsPackageDigest(id.Targets[0], "1.0.0")
	require.NoError(t, err)
	db := testutil.OpenSQLite(t)
	require.NoError(t, modules.Initialize(ctx, db))
	repo := ledger.NewSQLRepository(db, "sqlite")
	targets := deployments.NewSQLApprovalsRepository(db).WithEvidenceRepository(repo)
	var required []ledger.RequiredTarget
	for _, scope := range f.intent.InstallationScopes {
		required = append(required, ledger.RequiredTarget{Ramp: ledger.DesktopRamp, Platform: "desktop", OS: "windows", Architecture: "amd64",
			Format: "nsis", DeliveryTargetID: id.Targets[0], InstallationScope: scope, DeviceKind: commonv1.DeviceKind_DEVICE_KIND_HOST})
	}
	require.NoError(t, targets.SetRequiredTargets(ctx, id.ProfileID, required))
	authorized := func(context.Context) error { return nil }
	owner := evidencehandler.NewConnectHandler(repo).WithAuthorization(authorized).WithReadAuthorization(authorized).WithTargetAuthorization(
		func(_ context.Context, target *commonv1.EvidenceTarget) error {
			if target.GetRamp() != ledger.DesktopRamp {
				return fmt.Errorf("wrong principal")
			}
			return nil
		})
	_, handler := evidencev1connect.NewEvidenceServiceHandler(owner)
	wire := httptest.NewServer(handler)
	defer wire.Close()
	reporter := matrix.NewDeploymentReporter(evidencev1connect.NewEvidenceServiceClient(wire.Client(), wire.URL), "", "")
	matrix.WithDeploymentIdentity(ledger.DesktopRamp, ledger.DesktopRamp, "desktop", "")(reporter)
	local, err := matrix.NewFileStore(t.TempDir())
	require.NoError(t, err)
	router := mux.NewRouter()
	matrix.NewHandler(matrix.NewService(local, matrix.Executors{})).RegisterRoutes(router)
	readback := httptest.NewServer(router)
	defer readback.Close()
	t.Setenv("SCENARIO_TO_DESKTOP_URL", readback.URL)
	reader, err := deployments.NewDesktopPackagerClient(nil)
	require.NoError(t, err)
	producer := desktopDeliveryProducer{resolver: rampEvidenceResolver{repository: repo, candidates: f.ledger, targets: targets}, history: f.ledger, reader: reader}
	criterion := readiness.DefaultChecklist().ByID()[readiness.DesktopDeliveryCriterion]
	collect := func() (readiness.EvidenceItem, error) { return producer.Collect(ctx, id, criterion) }
	counter := atomic.Int64{}
	clock := func() time.Time {
		return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC).Add(time.Duration(counter.Add(1)) * time.Minute)
	}
	run := func(scope, prior string, alter func(*matrix.WindowsDelivery)) *matrix.MatrixRun {
		t.Helper()
		fixture := installedDesktopFixture{clock: clock, desktopFixture: desktopFixture{scope: scope}, current: pkg, previous: prior, mutate: alter}
		svc := matrix.NewService(local, matrix.Executors{Bridge: fixture}, matrix.WithCatalogResolver(fixture), matrix.WithReleaseReporter(reporter), matrix.WithClock(clock))
		artifact := f.candidate.Candidate.Artifacts[0]
		r, err := svc.Create(matrix.MatrixSelection{
			ScenarioName: id.Scenario, DeploymentProfileID: id.ProfileID, DeploymentGitCommit: id.CandidateCommit, ArtifactDigest: artifact.Digest,
			Targets:             []matrix.TargetSelection{{Kind: matrix.TargetBridge, Descriptor: &domainv1.ValidationTargetDescriptor{TargetId: "bridge:machine", Os: "windows", Architecture: "amd64", Available: true}}},
			EnvironmentProfiles: []domainv1.ValidationEnvironmentProfile{domainv1.ValidationEnvironmentProfile_VALIDATION_ENVIRONMENT_PROFILE_NORMAL},
			DesktopCandidate: &matrix.DesktopCandidate{DeliveryTargetID: id.Targets[0], CandidateID: id.CandidateID, ArtifactManifestDigest: id.ArtifactDigest,
				Format: "nsis", ImmutableRef: artifact.ImmutableRef, SizeBytes: artifact.SizeBytes, InstallationScope: scope},
		})
		require.NoError(t, err)
		_, err = svc.Start(r.RunID)
		require.NoError(t, err)
		result, err := svc.Wait(ctx, r.RunID)
		require.NoError(t, err)
		require.Empty(t, result.ReleaseReport.Error)
		return result
	}
	first := run("all-users", pkg, nil)
	require.True(t, first.Gate.GetPassed(), first.Gate.GetReason())
	_, err = collect()
	require.Error(t, err, "missing per-user installation")
	workflow := run("current-user", "", nil)
	require.True(t, workflow.Gate.GetPassed())
	_, err = collect()
	require.ErrorContains(t, err, "missing native installation")
	perUser := run("current-user", pkg, nil)
	item, err := collect()
	require.NoError(t, err)
	require.Equal(t, readiness.SignalPassed, item.Status)
	require.True(t, item.ObservedAt.Equal(first.Cells[0].Identity.Windows.UninstalledAt))
	require.Contains(t, item.Reference, first.RunID)
	require.Contains(t, item.Reference, perUser.RunID)
	// A post-acknowledgement mutation must fail even when values still pass
	// the structural checks and the reported gate has not changed.
	perUser.Cells[0].Identity.Windows.Window.Left++
	require.NoError(t, local.Save(perUser))
	_, err = collect()
	require.ErrorContains(t, err, "differs from the ledger")
	run("current-user", receiptHash("other predecessor"), nil)
	_, err = collect()
	require.ErrorContains(t, err, "predecessor")
	run("current-user", pkg, func(w *matrix.WindowsDelivery) { w.RemovedFiles-- })
	_, err = collect()
	require.ErrorContains(t, err, "removal")
	for _, change := range []func(*matrix.WindowsDelivery){
		func(w *matrix.WindowsDelivery) { w.Window.Bottom = w.WorkArea.Bottom + 1 },
		func(w *matrix.WindowsDelivery) { w.RecoveredTask = receiptHash("new task") },
		func(w *matrix.WindowsDelivery) { w.WorkflowSHA256 = receiptHash("relabelled launch") },
		func(w *matrix.WindowsDelivery) { w.UninstalledAt = w.InstalledAt },
		func(w *matrix.WindowsDelivery) { w.ReplacedPackage = w.ReopenedTask },
	} {
		invalid := run("current-user", pkg, change)
		require.False(t, invalid.Gate.GetPassed())
		_, err = collect()
		require.Error(t, err)
	}

	// A same-version rehearsal ceases to qualify as soon as the channel has
	// a deployed predecessor with different bytes.
	prior := f.candidate.Candidate
	prior.SourceRevision = strings.Repeat("6", 40)
	prior.BuildInputs = maps.Clone(prior.BuildInputs)
	prior.BuildInputs["source.commit"] = prior.SourceRevision
	prior.BuildInputs["desktop.version"] = "0.9.0"
	prior.Artifacts = slices.Clone(prior.Artifacts)
	prior.Artifacts[0].Digest = receiptHash("earlier signed installer")
	prior.Artifacts[0].ImmutableRef = "s2d-custody:previous"
	before, err := f.ledger.RegisterCandidate(ctx, prior)
	require.NoError(t, err)
	history := publishedWindowsFixture{previous: &releases.Release{
		ReleaseVersion: "0.9.0", Status: releases.StatusPublished, CandidateID: before.ID, GitCommitHash: prior.SourceRevision,
		ArtifactDigest: before.ArtifactManifestDigest,
	}}
	producer.history = history
	priorDigest, err := prior.WindowsPackageDigest("win-x64", "0.9.0")
	require.NoError(t, err)
	run("current-user", priorDigest, nil)
	_, err = collect()
	require.ErrorContains(t, err, "predecessor")
	run("all-users", priorDigest, nil)
	item, err = collect()
	require.NoError(t, err)
	require.Contains(t, item.Detail, "upgrade")
	history.previous.ReleaseVersion = "9.0.0"
	_, err = collect()
	require.ErrorContains(t, err, "exact published predecessor")
	history.previous.ReleaseVersion = "0.9.0"
	history.previous.ArtifactDigest = "different"
	_, err = collect()
	require.ErrorContains(t, err, "exact published predecessor")
}
