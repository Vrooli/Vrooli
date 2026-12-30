package neighbours

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"connectrpc.com/connect"
	destinationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations"
	destinationsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/destinations/destinations_v1connect"
	drillsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/drills"
	drillsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/drills/drills_v1connect"
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans"
	plansconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans/plans_v1connect"
	restoresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/restores"
	restoresconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/restores/restores_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs/runs_v1connect"
	sourcesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/sources"
	targetsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/targets"
	targetsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/targets/targets_v1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/workbackup"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// dbmServer is a typed Data Backup Manager Connect server. It implements the
// real generated handlers so the onboarding adapter is exercised over its
// actual wire contract, not through a hand-written swap of the interface.
type dbmServer struct {
	destinationsconnect.UnimplementedDestinationsServiceHandler
	targetsconnect.UnimplementedTargetsServiceHandler
	plansconnect.UnimplementedPlansServiceHandler
	runsconnect.UnimplementedRunsServiceHandler
	drillsconnect.UnimplementedRecoveryDrillsServiceHandler
	restoresconnect.UnimplementedRestoresServiceHandler

	destinations []*destinationsv1.Destination
	targets      []*targetsv1.Target
	plans        []*plansv1.Plan
	runs         map[string]*runsv1.Run
	statuses     []*runsv1.TargetStatus
	restores     []*restoresv1.Restore
	drills       []*drillsv1.RecoveryDrill
	preview      *drillsv1.PreviewDrillResponse
	nextDrill    *drillsv1.RecoveryDrill

	unsupportedDrills bool
	unavailableDrills bool
	statusErr         error
	restoresErr       error
	previewErr        error
	drillErr          error
	registerErr       error
	planErr           error
	triggerErr        error

	registered     *targetsv1.RegisterTargetRequest
	createdPlan    *plansv1.CreatePlanRequest
	triggered      int
	preflights     int
	drillStarts    []*drillsv1.RunDrillRequest
	restoreTargets int
	verifyTargets  int
}

func (d *dbmServer) ListDestinations(context.Context, *connect.Request[destinationsv1.ListDestinationsRequest]) (*connect.Response[destinationsv1.ListDestinationsResponse], error) {
	return connect.NewResponse(&destinationsv1.ListDestinationsResponse{Destinations: d.destinations}), nil
}

func (d *dbmServer) ListTargets(_ context.Context, req *connect.Request[targetsv1.ListTargetsRequest]) (*connect.Response[targetsv1.ListTargetsResponse], error) {
	var out []*targetsv1.Target
	for _, one := range d.targets {
		if req.Msg.GetOwner() == "" || one.GetOwner() == req.Msg.GetOwner() {
			out = append(out, one)
		}
	}
	return connect.NewResponse(&targetsv1.ListTargetsResponse{Targets: out}), nil
}

func (d *dbmServer) RegisterTarget(_ context.Context, req *connect.Request[targetsv1.RegisterTargetRequest]) (*connect.Response[targetsv1.RegisterTargetResponse], error) {
	d.registered = req.Msg
	if d.registerErr != nil {
		return nil, d.registerErr
	}
	target := &targetsv1.Target{Id: "target-apps", Owner: req.Msg.GetOwner(), Name: req.Msg.GetName(), SourceKind: req.Msg.GetSourceKind(), Locator: req.Msg.GetLocator()}
	for _, one := range d.targets {
		if one.GetOwner() == target.GetOwner() && one.GetName() == target.GetName() {
			target.Id = one.GetId()
			break
		}
	}
	found := false
	for _, one := range d.targets {
		if one.GetId() == target.GetId() {
			one.SourceKind, one.Locator = target.SourceKind, target.Locator
			found = true
		}
	}
	if !found {
		d.targets = append(d.targets, target)
	}
	return connect.NewResponse(&targetsv1.RegisterTargetResponse{Target: target}), nil
}

func (d *dbmServer) ListPlans(context.Context, *connect.Request[plansv1.ListPlansRequest]) (*connect.Response[plansv1.ListPlansResponse], error) {
	return connect.NewResponse(&plansv1.ListPlansResponse{Plans: d.plans}), nil
}

func (d *dbmServer) CreatePlan(_ context.Context, req *connect.Request[plansv1.CreatePlanRequest]) (*connect.Response[plansv1.CreatePlanResponse], error) {
	d.createdPlan = req.Msg
	if d.planErr != nil {
		return nil, d.planErr
	}
	plan := &plansv1.Plan{
		Id: "plan-new", Name: req.Msg.GetName(), TargetIds: req.Msg.GetTargetIds(),
		DestinationIds: req.Msg.GetDestinationIds(), Schedule: req.Msg.GetSchedule(),
		Enabled: req.Msg.GetEnabled(), ProtectionTier: req.Msg.GetProtectionTier(),
		RecoveryDrillSchedule: req.Msg.GetRecoveryDrillSchedule(),
	}
	d.plans = append(d.plans, plan)
	return connect.NewResponse(&plansv1.CreatePlanResponse{Plan: plan}), nil
}

func (d *dbmServer) PreflightRun(context.Context, *connect.Request[runsv1.PreflightRunRequest]) (*connect.Response[runsv1.PreflightRunResponse], error) {
	d.preflights++
	return connect.NewResponse(&runsv1.PreflightRunResponse{Ready: true, CheckedAt: timestamppb.Now()}), nil
}

func (d *dbmServer) TriggerRun(_ context.Context, req *connect.Request[runsv1.TriggerRunRequest]) (*connect.Response[runsv1.TriggerRunResponse], error) {
	d.triggered++
	if d.triggerErr != nil {
		return nil, d.triggerErr
	}
	if d.runs == nil {
		d.runs = map[string]*runsv1.Run{}
	}
	run := d.runs["run-1"]
	if run == nil {
		run = &runsv1.Run{Id: "run-1", PlanId: req.Msg.GetPlanId(), Status: runsv1.RunStatus_RUN_STATUS_COMPLETED}
		d.runs[run.Id] = run
	}
	return connect.NewResponse(&runsv1.TriggerRunResponse{Run: run}), nil
}

func (d *dbmServer) GetRun(_ context.Context, req *connect.Request[runsv1.GetRunRequest]) (*connect.Response[runsv1.GetRunResponse], error) {
	run, ok := d.runs[req.Msg.GetId()]
	if !ok {
		return nil, connect.NewError(connect.CodeNotFound, errors.New("no such run"))
	}
	return connect.NewResponse(&runsv1.GetRunResponse{Run: run}), nil
}

func (d *dbmServer) ListTargetStatus(context.Context, *connect.Request[runsv1.ListTargetStatusRequest]) (*connect.Response[runsv1.ListTargetStatusResponse], error) {
	if d.statusErr != nil {
		return nil, d.statusErr
	}
	return connect.NewResponse(&runsv1.ListTargetStatusResponse{Statuses: d.statuses}), nil
}

func (d *dbmServer) ListRestores(context.Context, *connect.Request[restoresv1.ListRestoresRequest]) (*connect.Response[restoresv1.ListRestoresResponse], error) {
	if d.unsupportedDrills {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("old backup app"))
	}
	if d.restoresErr != nil {
		return nil, d.restoresErr
	}
	return connect.NewResponse(&restoresv1.ListRestoresResponse{Restores: d.restores}), nil
}

func (d *dbmServer) RestoreTarget(context.Context, *connect.Request[restoresv1.RestoreTargetRequest]) (*connect.Response[restoresv1.RestoreTargetResponse], error) {
	d.restoreTargets++
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("a practice check must never restore over live data"))
}

func (d *dbmServer) VerifyTarget(context.Context, *connect.Request[restoresv1.VerifyTargetRequest]) (*connect.Response[restoresv1.VerifyTargetResponse], error) {
	d.verifyTargets++
	return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("only the recovery drill owner verifies"))
}

func (d *dbmServer) ListDrills(_ context.Context, req *connect.Request[drillsv1.ListDrillsRequest]) (*connect.Response[drillsv1.ListDrillsResponse], error) {
	if d.unsupportedDrills {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("old backup app"))
	}
	if d.unavailableDrills {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("backup app is not answering"))
	}
	var out []*drillsv1.RecoveryDrill
	for _, one := range d.drills {
		if req.Msg.GetPlanId() != "" && one.GetPlanId() != req.Msg.GetPlanId() || req.Msg.GetTargetId() != "" && one.GetTargetId() != req.Msg.GetTargetId() {
			continue
		}
		out = append(out, one)
	}
	return connect.NewResponse(&drillsv1.ListDrillsResponse{Drills: out}), nil
}

func (d *dbmServer) PreviewDrill(_ context.Context, req *connect.Request[drillsv1.PreviewDrillRequest]) (*connect.Response[drillsv1.PreviewDrillResponse], error) {
	if d.unsupportedDrills {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("old backup app"))
	}
	if d.unavailableDrills {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("backup app is not answering"))
	}
	if d.previewErr != nil {
		return nil, d.previewErr
	}
	if d.preview != nil {
		return connect.NewResponse(d.preview), nil
	}
	return connect.NewResponse(&drillsv1.PreviewDrillResponse{
		Eligible: false, PlanId: req.Msg.GetPlanId(), TargetId: req.Msg.GetTargetId(),
		DestinationId: req.Msg.GetDestinationId(), Reason: "no successful backup snapshot exists for this target and destination",
	}), nil
}

func (d *dbmServer) RunDrill(_ context.Context, req *connect.Request[drillsv1.RunDrillRequest]) (*connect.Response[drillsv1.RunDrillResponse], error) {
	d.drillStarts = append(d.drillStarts, req.Msg)
	if d.unsupportedDrills {
		return nil, connect.NewError(connect.CodeUnimplemented, errors.New("old backup app"))
	}
	if d.unavailableDrills {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("backup app is not answering"))
	}
	if d.drillErr != nil {
		return nil, d.drillErr
	}
	if d.nextDrill != nil {
		drill := proto.CloneOf(d.nextDrill)
		d.drills = append([]*drillsv1.RecoveryDrill{drill}, d.drills...)
		return connect.NewResponse(&drillsv1.RunDrillResponse{Drill: drill}), nil
	}
	drill := &drillsv1.RecoveryDrill{
		Id: "check-1", PlanId: req.Msg.GetPlanId(), TargetId: req.Msg.GetTargetId(),
		DestinationId: req.Msg.GetDestinationId(), SnapshotId: "snap-2",
		Status: drillsv1.DrillStatus_DRILL_STATUS_REQUESTED, RequestedAt: timestamppb.Now(),
	}
	d.drills = append([]*drillsv1.RecoveryDrill{drill}, d.drills...)
	return connect.NewResponse(&drillsv1.RunDrillResponse{Drill: drill}), nil
}

func servedDBM(t *testing.T, dbm *dbmServer) App {
	t.Helper()
	mux := http.NewServeMux()
	for _, register := range []func() (string, http.Handler){
		func() (string, http.Handler) { return destinationsconnect.NewDestinationsServiceHandler(dbm) },
		func() (string, http.Handler) { return targetsconnect.NewTargetsServiceHandler(dbm) },
		func() (string, http.Handler) { return plansconnect.NewPlansServiceHandler(dbm) },
		func() (string, http.Handler) { return runsconnect.NewRunsServiceHandler(dbm) },
		func() (string, http.Handler) { return drillsconnect.NewRecoveryDrillsServiceHandler(dbm) },
		func() (string, http.Handler) { return restoresconnect.NewRestoresServiceHandler(dbm) },
	} {
		path, handler := register()
		mux.Handle(path, handler)
	}
	return served(t, mux)
}

func workFixture(t *testing.T, dbm *dbmServer) (*workbackup.Service, string) {
	t.Helper()
	apps := t.TempDir()
	if err := os.MkdirAll(filepath.Join(apps, "notes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(apps, "notes", "page.txt"), []byte("work"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := &workbackup.Service{
		Backend: WorkBackup{App: servedDBM(t, dbm)}, AppsRoot: apps, StateDir: t.TempDir(),
		ManagePage: func(_ context.Context, path string) string { return "http://localhost:9" + path },
	}
	return service, apps
}

func savedDBM(t *testing.T, service *workbackup.Service, dbm *dbmServer, snapshot string, at time.Time) {
	t.Helper()
	dbm.targets = []*targetsv1.Target{{Id: "target-apps", Owner: workbackup.Owner, Name: workbackup.Name, SourceKind: sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM, Locator: service.AppsRoot}}
	dbm.plans = []*plansv1.Plan{{Id: "plan-1", Name: workbackup.PlanName, TargetIds: []string{"target-apps"}, DestinationIds: []string{"usb"}, Enabled: true}}
	dbm.statuses = []*runsv1.TargetStatus{{TargetId: "target-apps", LastSuccessAt: timestamppb.New(at)}}
	dbm.preview = &drillsv1.PreviewDrillResponse{Eligible: true, PlanId: "plan-1", TargetId: "target-apps", DestinationId: "usb", SnapshotId: snapshot}
}

func TestWorkBackupTypedContractSavesAndChecksWithoutLiveRestore(t *testing.T) {
	savedAt := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	dbm := &dbmServer{destinations: []*destinationsv1.Destination{{Id: "usb", Name: "USB disk"}}}
	service, apps := workFixture(t, dbm)
	ctx := context.Background()

	read := service.Get(ctx)
	if !read.Available || !read.HasWork || len(read.Destinations) != 1 || read.RestoreHref != "http://localhost:9/restores" {
		t.Fatalf("read = %+v", read)
	}
	plan, err := service.Plan(ctx, "usb")
	if err != nil || plan.Blocked || !plan.CreatesPlan || plan.Digest == "" {
		t.Fatalf("plan = %+v, %v", plan, err)
	}
	runID, _, err := service.Start(ctx, "usb", plan.Digest, "save-key")
	if err != nil || runID != "run-1" {
		t.Fatalf("start = %q, %v", runID, err)
	}
	if dbm.registered == nil || dbm.registered.GetOwner() != workbackup.Owner || dbm.registered.GetName() != workbackup.Name ||
		dbm.registered.GetSourceKind() != sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM || dbm.registered.GetLocator() != apps {
		t.Fatalf("registered target request = %+v", dbm.registered)
	}
	if dbm.createdPlan == nil || dbm.createdPlan.GetSchedule() != "" || dbm.createdPlan.GetEnabled() ||
		!dbm.createdPlan.GetAllowIncompleteCoverage() || dbm.createdPlan.GetRecoveryDrillSchedule() != "manual" ||
		dbm.createdPlan.GetProtectionTier() != plansv1.ProtectionTier_PROTECTION_TIER_FULL_PRIMARY {
		t.Fatalf("create plan request = %+v", dbm.createdPlan)
	}
	if dbm.preflights != 1 || dbm.triggered != 1 {
		t.Fatalf("preflights %d triggers %d", dbm.preflights, dbm.triggered)
	}
	dbm.runs["run-1"] = &runsv1.Run{Id: "run-1", PlanId: "plan-new", Status: runsv1.RunStatus_RUN_STATUS_PARTIAL_FAILED, Outcomes: []*runsv1.TargetOutcome{
		{TargetId: "target-apps", DestinationId: "usb", Status: runsv1.TargetOutcomeStatus_TARGET_OUTCOME_STATUS_SUCCEEDED, Bytes: 12, SnapshotId: "snap-1"},
		{TargetId: "other", DestinationId: "usb", Status: runsv1.TargetOutcomeStatus_TARGET_OUTCOME_STATUS_FAILED, Error: "the drive disconnected"},
	}}
	run, err := service.Run(ctx, runID)
	if err != nil || run.Status != "partial" || run.Succeeded || !run.Finished || len(run.Outcomes) != 2 ||
		run.Outcomes[0].Status != "saved" || run.Outcomes[1].Status != "failed" || run.Outcomes[1].Error != "the drive disconnected" {
		t.Fatalf("run = %+v, %v", run, err)
	}

	savedDBM(t, service, dbm, "snap-2", savedAt)
	checkPlan, err := service.Plan(ctx, "usb")
	if err != nil || checkPlan.PlanID != "plan-1" || checkPlan.CreatesPlan {
		t.Fatalf("check plan = %+v, %v", checkPlan, err)
	}
	checkID, reused, err := service.StartCheck(ctx, "usb", checkPlan.Digest, "check-key")
	if err != nil || checkID != "check-1" || reused {
		t.Fatalf("start check = %q, %v, %v", checkID, reused, err)
	}
	if len(dbm.drillStarts) != 1 || dbm.drillStarts[0].GetPlanId() != "plan-1" ||
		dbm.drillStarts[0].GetTargetId() != "target-apps" || dbm.drillStarts[0].GetDestinationId() != "usb" ||
		dbm.drillStarts[0].GetIdempotencyKey() != "check-key" || dbm.drillStarts[0].GetScheduled() {
		t.Fatalf("drill request = %+v", dbm.drillStarts)
	}
	again, reused, err := service.StartCheck(ctx, "usb", checkPlan.Digest, "check-key")
	if err != nil || again != "check-1" || !reused || len(dbm.drillStarts) != 1 {
		t.Fatalf("retry check = %q, %v, %v, starts %d", again, reused, err, len(dbm.drillStarts))
	}
	if check := service.Check(ctx, "usb"); check.Status != "checking" || check.CheckID != "check-1" || check.CanCheck {
		t.Fatalf("checking = %+v", check)
	}
	finished := savedAt.Add(time.Hour)
	dbm.drills[0].Status = drillsv1.DrillStatus_DRILL_STATUS_VERIFIED
	dbm.drills[0].FinishedAt = timestamppb.New(finished)
	dbm.restores = []*restoresv1.Restore{{
		Id: "verify-1", TargetId: "target-apps", DestinationId: "usb", SnapshotId: "snap-2",
		Mode: restoresv1.RestoreMode_RESTORE_MODE_VERIFY, Status: restoresv1.RestoreStatus_RESTORE_STATUS_VERIFIED,
		Checksum: "sha256:abc", LastVerifiedAt: timestamppb.New(finished), FinishedAt: timestamppb.New(finished),
	}}
	check := service.Check(ctx, "usb")
	if !check.Available || !check.Saved || check.Status != "verified" || !check.Current || !check.CanCheck ||
		!check.SavedAt.Equal(savedAt) || !check.VerifiedAt.Equal(finished) || check.VerifiedSnapshotID != "snap-2" {
		t.Fatalf("verified check = %+v", check)
	}
	if dbm.restoreTargets != 0 || dbm.verifyTargets != 0 {
		t.Fatalf("check used live restore %d or direct verify %d", dbm.restoreTargets, dbm.verifyTargets)
	}
	// A check restores an older copy if asked directly after another save; it
	// is reported as verified but not current, never as proof of the new save.
	dbm.preview.SnapshotId = "snap-3"
	check = service.Check(ctx, "usb")
	if check.Status != "verified" || check.Current || check.VerifiedSnapshotID != "snap-2" || check.LatestSnapshotID != "snap-3" {
		t.Fatalf("older proof = %+v", check)
	}
}

func TestWorkBackupTypedContractCoversHonestStates(t *testing.T) {
	savedAt := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	t.Run("interrupted", func(t *testing.T) {
		dbm := &dbmServer{destinations: []*destinationsv1.Destination{{Id: "usb", Name: "USB disk"}}, drills: []*drillsv1.RecoveryDrill{{
			Id: "check-stop", PlanId: "plan-1", TargetId: "target-apps", DestinationId: "usb", SnapshotId: "snap-2",
			Status: drillsv1.DrillStatus_DRILL_STATUS_NOT_TESTED, Error: "The test was interrupted.", NextAction: "Try again.",
			RequestedAt: timestamppb.New(savedAt.Add(time.Hour)),
		}}}
		service, _ := workFixture(t, dbm)
		savedDBM(t, service, dbm, "snap-2", savedAt)
		check := service.Check(context.Background(), "usb")
		if check.Status != "interrupted" || check.Current || !check.CanCheck || check.Message == "" || check.NextAction == "" {
			t.Fatalf("interrupted = %+v", check)
		}
	})
	t.Run("no saved copy", func(t *testing.T) {
		dbm := &dbmServer{destinations: []*destinationsv1.Destination{{Id: "usb", Name: "USB disk"}}}
		service, _ := workFixture(t, dbm)
		savedDBM(t, service, dbm, "snap-2", savedAt)
		dbm.preview = &drillsv1.PreviewDrillResponse{Eligible: false, PlanId: "plan-1", TargetId: "target-apps", DestinationId: "usb", Reason: "no successful backup snapshot exists for this target and destination"}
		plan, err := service.Plan(context.Background(), "usb")
		if err != nil || plan.Blocked || plan.PlanID != "plan-1" {
			t.Fatalf("plan = %+v, %v", plan, err)
		}
		check := service.Check(context.Background(), "usb")
		if check.Status != "no_copy" || check.Saved || check.CanCheck || check.Reason == "" {
			t.Fatalf("no copy = %+v", check)
		}
		if _, _, err := service.StartCheck(context.Background(), "usb", plan.Digest, "none"); !errors.Is(err, workbackup.ErrNotSaved) || len(dbm.drillStarts) != 0 {
			t.Fatalf("start no copy = %v, starts %d", err, len(dbm.drillStarts))
		}
	})
	t.Run("stale identity", func(t *testing.T) {
		dbm := &dbmServer{destinations: []*destinationsv1.Destination{{Id: "usb", Name: "USB disk"}}}
		service, _ := workFixture(t, dbm)
		savedDBM(t, service, dbm, "snap-2", savedAt)
		dbm.registered = nil
		old := &targetsv1.Target{Id: "target-apps", Owner: workbackup.Owner, Name: workbackup.Name, SourceKind: sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM, Locator: "/somewhere/else"}
		dbm.targets = []*targetsv1.Target{old}
		check := service.Check(context.Background(), "usb")
		if check.Status != "stale" || check.CanCheck {
			t.Fatalf("stale target = %+v", check)
		}
		if _, _, err := service.StartCheck(context.Background(), "usb", "digest", "key"); !errors.Is(err, workbackup.ErrBlocked) {
			t.Fatalf("stale start = %v", err)
		}
		dbm.targets = []*targetsv1.Target{{Id: "target-apps", Owner: workbackup.Owner, Name: workbackup.Name, SourceKind: sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM, Locator: service.AppsRoot}}
		dbm.preview.PlanId = "plan-other"
		if check := service.Check(context.Background(), "usb"); check.Status != "stale" {
			t.Fatalf("stale preview = %+v", check)
		}
		plan, err := service.Plan(context.Background(), "usb")
		if err != nil || plan.Blocked {
			t.Fatalf("plan before run = %+v, %v", plan, err)
		}
		if _, _, err := service.StartCheck(context.Background(), "usb", plan.Digest, "stale-key"); !errors.Is(err, workbackup.ErrStale) {
			t.Fatalf("stale preview start = %v", err)
		}
		dbm.preview.PlanId = "plan-1"
		dbm.nextDrill = &drillsv1.RecoveryDrill{Id: "check-wrong", PlanId: "plan-1", TargetId: "target-apps", DestinationId: "other", Status: drillsv1.DrillStatus_DRILL_STATUS_REQUESTED}
		if _, _, err := service.StartCheck(context.Background(), "usb", plan.Digest, "wrong-key"); !errors.Is(err, workbackup.ErrStale) {
			t.Fatalf("wrong answer start = %v", err)
		}
		if _, _, err := service.StartCheck(context.Background(), "usb", "changed-digest", "digest-key"); !errors.Is(err, workbackup.ErrPreviewChanged) {
			t.Fatalf("changed digest start = %v", err)
		}
	})
	t.Run("unsupported and lost contact", func(t *testing.T) {
		dbm := &dbmServer{destinations: []*destinationsv1.Destination{{Id: "usb", Name: "USB disk"}}}
		service, _ := workFixture(t, dbm)
		savedDBM(t, service, dbm, "snap-2", savedAt)
		dbm.unsupportedDrills = true
		if check := service.Check(context.Background(), "usb"); check.Status != "unsupported" || check.Available || check.CanCheck {
			t.Fatalf("unsupported = %+v", check)
		}
		plan, err := service.Plan(context.Background(), "usb")
		if err != nil || plan.Blocked {
			t.Fatalf("plan = %+v, %v", plan, err)
		}
		if _, _, err := service.StartCheck(context.Background(), "usb", plan.Digest, "key"); !errors.Is(err, workbackup.ErrUnsupported) {
			t.Fatalf("unsupported start = %v", err)
		}
		dbm.unsupportedDrills, dbm.unavailableDrills = false, true
		if check := service.Check(context.Background(), "usb"); check.Status != "unavailable" || check.Available {
			t.Fatalf("unavailable = %+v", check)
		}
		if _, _, err := service.StartCheck(context.Background(), "usb", plan.Digest, "key-2"); !errors.Is(err, workbackup.ErrUnavailable) {
			t.Fatalf("unavailable start = %v", err)
		}
		dbm.unavailableDrills = false
		dbm.drills = []*drillsv1.RecoveryDrill{{Id: "check-odd", PlanId: "plan-1", TargetId: "target-apps", DestinationId: "usb", Status: drillsv1.DrillStatus_DRILL_STATUS_UNSPECIFIED}}
		dbm.restores = []*restoresv1.Restore{{Id: "live", TargetId: "target-apps", DestinationId: "usb", SnapshotId: "snap-2",
			Mode: restoresv1.RestoreMode_RESTORE_MODE_RESTORE, Status: restoresv1.RestoreStatus_RESTORE_STATUS_RESTORED, FinishedAt: timestamppb.New(savedAt)}}
		if check := service.Check(context.Background(), "usb"); check.Status != "unknown" || check.CanCheck || check.Current || !check.VerifiedAt.IsZero() {
			t.Fatalf("unknown = %+v", check)
		}
	})
	t.Run("adapter rejects unsupported target kind", func(t *testing.T) {
		app := servedDBM(t, &dbmServer{})
		if _, err := (WorkBackup{App: app}).RegisterTarget(context.Background(), workbackup.Target{Owner: workbackup.Owner, Name: workbackup.Name, Kind: "postgres", Locator: "/tmp"}); err == nil {
			t.Fatal("unsupported target kind was accepted")
		}
	})
}
