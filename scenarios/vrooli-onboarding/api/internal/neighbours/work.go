package neighbours

import (
	"context"
	"errors"
	"fmt"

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
)

// WorkBackup returns the app-data backup flow joined to Data Backup Manager's
// existing typed services. Every call is local to this backup app.
type WorkBackup struct{ App }

func (w WorkBackup) backend(ctx context.Context) (string, error) { return w.base(ctx) }

func (w WorkBackup) Destinations(ctx context.Context) ([]workbackup.Destination, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return nil, err
	}
	client := destinationsconnect.NewDestinationsServiceClient(w.client(), base)
	var out []workbackup.Destination
	for token := ""; ; {
		page, err := client.ListDestinations(ctx, connect.NewRequest(&destinationsv1.ListDestinationsRequest{PageToken: token}))
		if err != nil {
			return nil, err
		}
		for _, one := range page.Msg.GetDestinations() {
			out = append(out, workbackup.Destination{ID: one.GetId(), Name: one.GetName()})
		}
		if token = page.Msg.GetNextPageToken(); token == "" {
			return out, nil
		}
	}
}

func (w WorkBackup) Targets(ctx context.Context, owner string) ([]workbackup.Target, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return nil, err
	}
	client := targetsconnect.NewTargetsServiceClient(w.client(), base)
	var out []workbackup.Target
	for token := ""; ; {
		page, err := client.ListTargets(ctx, connect.NewRequest(&targetsv1.ListTargetsRequest{Owner: owner, PageToken: token}))
		if err != nil {
			return nil, err
		}
		for _, one := range page.Msg.GetTargets() {
			out = append(out, workbackup.Target{
				ID: one.GetId(), Owner: one.GetOwner(), Name: one.GetName(),
				Kind: kindName(one.GetSourceKind()), Locator: one.GetLocator(),
			})
		}
		if token = page.Msg.GetNextPageToken(); token == "" {
			return out, nil
		}
	}
}

func (w WorkBackup) RegisterTarget(ctx context.Context, target workbackup.Target) (workbackup.Target, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.Target{}, err
	}
	kind, ok := sourceKind(target.Kind)
	if !ok {
		return workbackup.Target{}, errors.New("that kind of backup item is not supported")
	}
	answer, err := targetsconnect.NewTargetsServiceClient(w.client(), base).RegisterTarget(ctx, connect.NewRequest(&targetsv1.RegisterTargetRequest{
		Owner: target.Owner, Name: target.Name, SourceKind: kind, Locator: target.Locator,
	}))
	if err != nil {
		return workbackup.Target{}, err
	}
	got := answer.Msg.GetTarget()
	if got == nil {
		return workbackup.Target{}, errors.New("the backup app did not return the registered item")
	}
	return workbackup.Target{ID: got.GetId(), Owner: got.GetOwner(), Name: got.GetName(), Kind: kindName(got.GetSourceKind()), Locator: got.GetLocator()}, nil
}

func kindName(kind sourcesv1.SourceKind) string {
	switch kind {
	case sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM:
		return "filesystem"
	case sourcesv1.SourceKind_SOURCE_KIND_SQLITE:
		return "sqlite"
	default:
		return kind.String()
	}
}

func sourceKind(name string) (sourcesv1.SourceKind, bool) {
	switch name {
	case "filesystem", "SOURCE_KIND_FILESYSTEM":
		return sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM, true
	case "sqlite", "SOURCE_KIND_SQLITE":
		return sourcesv1.SourceKind_SOURCE_KIND_SQLITE, true
	default:
		return sourcesv1.SourceKind_SOURCE_KIND_UNSPECIFIED, false
	}
}

func (w WorkBackup) Plans(ctx context.Context) ([]workbackup.Plan, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return nil, err
	}
	client := plansconnect.NewPlansServiceClient(w.client(), base)
	var out []workbackup.Plan
	for token := ""; ; {
		page, err := client.ListPlans(ctx, connect.NewRequest(&plansv1.ListPlansRequest{PageToken: token}))
		if err != nil {
			return nil, err
		}
		for _, one := range page.Msg.GetPlans() {
			out = append(out, workbackup.Plan{
				ID: one.GetId(), Name: one.GetName(), TargetIDs: one.GetTargetIds(), DestinationIDs: one.GetDestinationIds(),
				Schedule: one.GetSchedule(), Enabled: one.GetEnabled(),
			})
		}
		if token = page.Msg.GetNextPageToken(); token == "" {
			return out, nil
		}
	}
}

func (w WorkBackup) CreatePlan(ctx context.Context, name string, targetIDs, destinationIDs []string) (workbackup.Plan, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.Plan{}, err
	}
	answer, err := plansconnect.NewPlansServiceClient(w.client(), base).CreatePlan(ctx, connect.NewRequest(&plansv1.CreatePlanRequest{
		Name: name, TargetIds: targetIDs, DestinationIds: destinationIDs, Schedule: "",
		Enabled: false, AllowIncompleteCoverage: true, RecoveryDrillSchedule: "manual",
		ProtectionTier: plansv1.ProtectionTier_PROTECTION_TIER_FULL_PRIMARY,
	}))
	if err != nil {
		return workbackup.Plan{}, err
	}
	one := answer.Msg.GetPlan()
	if one == nil || one.GetId() == "" {
		return workbackup.Plan{}, errors.New("the backup app did not return the manual plan")
	}
	return workbackup.Plan{
		ID: one.GetId(), Name: one.GetName(), TargetIDs: one.GetTargetIds(), DestinationIDs: one.GetDestinationIds(),
		Schedule: one.GetSchedule(), Enabled: one.GetEnabled(),
	}, nil
}

func (w WorkBackup) Preflight(ctx context.Context, planID string) (bool, []workbackup.Incident, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return false, nil, err
	}
	answer, err := runsconnect.NewRunsServiceClient(w.client(), base).PreflightRun(ctx, connect.NewRequest(&runsv1.PreflightRunRequest{PlanId: planID}))
	if err != nil {
		return false, nil, err
	}
	var incidents []workbackup.Incident
	for _, one := range answer.Msg.GetIncidents() {
		incidents = append(incidents, workbackup.Incident{Code: one.GetCode(), Message: one.GetMessage(), NextAction: one.GetNextAction()})
	}
	return answer.Msg.GetReady(), incidents, nil
}

func runOf(run *runsv1.Run, activeFrom string) workbackup.Run {
	out := workbackup.Run{ID: run.GetId(), PlanID: run.GetPlanId()}
	switch run.GetStatus() {
	case runsv1.RunStatus_RUN_STATUS_COMPLETED:
		out.Status, out.Finished, out.Succeeded = "complete", true, true
	case runsv1.RunStatus_RUN_STATUS_PARTIAL_FAILED:
		out.Status, out.Finished = "partial", true
	case runsv1.RunStatus_RUN_STATUS_FAILED:
		out.Status, out.Finished = "failed", true
	case runsv1.RunStatus_RUN_STATUS_PENDING:
		out.Status = "waiting"
	case runsv1.RunStatus_RUN_STATUS_CAPTURING, runsv1.RunStatus_RUN_STATUS_SNAPSHOTTING:
		out.Status = "working"
	default:
		out.Status = activeFrom
	}
	if out.Status == "" {
		out.Status = "unknown"
	}
	out.Error, out.NextAction = run.GetError(), run.GetNextAction()
	for _, one := range run.GetOutcomes() {
		outcome := workbackup.Outcome{
			TargetID: one.GetTargetId(), DestinationID: one.GetDestinationId(), Bytes: one.GetBytes(),
			Error: one.GetError(), Warning: one.GetWarning(),
		}
		switch one.GetStatus() {
		case runsv1.TargetOutcomeStatus_TARGET_OUTCOME_STATUS_SUCCEEDED:
			outcome.Status = "saved"
		case runsv1.TargetOutcomeStatus_TARGET_OUTCOME_STATUS_FAILED:
			outcome.Status = "failed"
		case runsv1.TargetOutcomeStatus_TARGET_OUTCOME_STATUS_BLOCKED:
			outcome.Status = "blocked"
		default:
			outcome.Status = "unknown"
		}
		out.Outcomes = append(out.Outcomes, outcome)
	}
	return out
}

func (w WorkBackup) TriggerRun(ctx context.Context, planID string) (workbackup.Run, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.Run{}, err
	}
	answer, err := runsconnect.NewRunsServiceClient(w.client(), base).TriggerRun(ctx, connect.NewRequest(&runsv1.TriggerRunRequest{PlanId: planID}))
	if err != nil {
		return workbackup.Run{}, err
	}
	if answer.Msg.GetRun() == nil {
		return workbackup.Run{}, errors.New("the backup app started a run without a record")
	}
	return runOf(answer.Msg.GetRun(), "waiting"), nil
}

func (w WorkBackup) GetRun(ctx context.Context, runID string) (workbackup.Run, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.Run{}, workbackup.ErrUnavailable
	}
	answer, err := runsconnect.NewRunsServiceClient(w.client(), base).GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: runID}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeNotFound {
			return workbackup.Run{}, workbackup.ErrRunNotFound
		}
		return workbackup.Run{}, workbackup.ErrUnavailable
	}
	if answer.Msg.GetRun() == nil || answer.Msg.GetRun().GetId() == "" {
		return workbackup.Run{}, workbackup.ErrRunNotFound
	}
	return runOf(answer.Msg.GetRun(), "unknown"), nil
}

// checkBackupError maps the backup app's typed refusals without guessing about
// unknown states. Unimplemented means this app predates the check contract.
func checkBackupError(err error) error {
	switch connect.CodeOf(err) {
	case connect.CodeUnimplemented:
		return fmt.Errorf("%w: %v", workbackup.ErrUnsupported, err)
	case connect.CodeAlreadyExists:
		return fmt.Errorf("%w: %v", workbackup.ErrCheckActive, err)
	case connect.CodeUnavailable:
		return fmt.Errorf("%w: %v", workbackup.ErrUnavailable, err)
	default:
		return err
	}
}

func (w WorkBackup) TargetStatus(ctx context.Context, targetID string) (workbackup.TargetStatus, bool, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.TargetStatus{}, false, err
	}
	answer, err := runsconnect.NewRunsServiceClient(w.client(), base).ListTargetStatus(ctx, connect.NewRequest(&runsv1.ListTargetStatusRequest{}))
	if err != nil {
		return workbackup.TargetStatus{}, false, checkBackupError(err)
	}
	for _, one := range answer.Msg.GetStatuses() {
		if one.GetTargetId() != targetID {
			continue
		}
		out := workbackup.TargetStatus{TargetID: one.GetTargetId()}
		if at := one.GetLastSuccessAt(); at != nil {
			out.LastSuccessAt = at.AsTime()
		}
		return out, true, nil
	}
	return workbackup.TargetStatus{TargetID: targetID}, false, nil
}

func (w WorkBackup) Verifications(ctx context.Context, targetID string) ([]workbackup.Verification, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return nil, err
	}
	answer, err := restoresconnect.NewRestoresServiceClient(w.client(), base).ListRestores(ctx, connect.NewRequest(&restoresv1.ListRestoresRequest{TargetId: targetID, PageSize: 100}))
	if err != nil {
		return nil, checkBackupError(err)
	}
	var out []workbackup.Verification
	for _, one := range answer.Msg.GetRestores() {
		if one.GetTargetId() != targetID || one.GetMode() != restoresv1.RestoreMode_RESTORE_MODE_VERIFY || one.GetStatus() != restoresv1.RestoreStatus_RESTORE_STATUS_VERIFIED {
			continue
		}
		verification := workbackup.Verification{
			ID: one.GetId(), TargetID: one.GetTargetId(), DestinationID: one.GetDestinationId(),
			SnapshotID: one.GetSnapshotId(), Checksum: one.GetChecksum(),
		}
		if at := one.GetLastVerifiedAt(); at != nil {
			verification.At = at.AsTime()
		} else if at := one.GetFinishedAt(); at != nil {
			verification.At = at.AsTime()
		}
		if verification.At.IsZero() {
			continue
		}
		out = append(out, verification)
	}
	return out, nil
}

const drillPageSize = 100

func (w WorkBackup) Drills(ctx context.Context, planID, targetID string) ([]workbackup.Drill, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return nil, err
	}
	client := drillsconnect.NewRecoveryDrillsServiceClient(w.client(), base)
	var out []workbackup.Drill
	for token, pages := "", 0; ; {
		page, err := client.ListDrills(ctx, connect.NewRequest(&drillsv1.ListDrillsRequest{
			PlanId: planID, TargetId: targetID, PageSize: drillPageSize, PageToken: token,
		}))
		if err != nil {
			return nil, checkBackupError(err)
		}
		for _, one := range page.Msg.GetDrills() {
			out = append(out, drillOf(one))
		}
		token = page.Msg.GetNextPageToken()
		if token == "" {
			return out, nil
		}
		pages++
		if pages >= 20 {
			return out, nil
		}
	}
}

func (w WorkBackup) PreviewDrill(ctx context.Context, planID, targetID, destinationID string) (workbackup.DrillPreview, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.DrillPreview{}, err
	}
	answer, err := drillsconnect.NewRecoveryDrillsServiceClient(w.client(), base).PreviewDrill(ctx, connect.NewRequest(&drillsv1.PreviewDrillRequest{
		PlanId: planID, TargetId: targetID, DestinationId: destinationID,
	}))
	if err != nil {
		return workbackup.DrillPreview{}, checkBackupError(err)
	}
	got := answer.Msg
	return workbackup.DrillPreview{
		Eligible: got.GetEligible(), PlanID: got.GetPlanId(), TargetID: got.GetTargetId(),
		DestinationID: got.GetDestinationId(), SnapshotID: got.GetSnapshotId(),
		Reason: got.GetReason(), Warnings: got.GetWarnings(),
	}, nil
}

func (w WorkBackup) RunDrill(ctx context.Context, planID, targetID, destinationID, key string) (workbackup.Drill, error) {
	base, err := w.backend(ctx)
	if err != nil {
		return workbackup.Drill{}, err
	}
	answer, err := drillsconnect.NewRecoveryDrillsServiceClient(w.client(), base).RunDrill(ctx, connect.NewRequest(&drillsv1.RunDrillRequest{
		PlanId: planID, TargetId: targetID, DestinationId: destinationID, IdempotencyKey: key,
	}))
	if err != nil {
		return workbackup.Drill{}, checkBackupError(err)
	}
	if answer.Msg.GetDrill() == nil {
		return workbackup.Drill{}, errors.New("the backup app started a check without a record")
	}
	return drillOf(answer.Msg.GetDrill()), nil
}

func drillOf(one *drillsv1.RecoveryDrill) workbackup.Drill {
	out := workbackup.Drill{
		ID: one.GetId(), PlanID: one.GetPlanId(), TargetID: one.GetTargetId(),
		DestinationID: one.GetDestinationId(), SnapshotID: one.GetSnapshotId(),
		Error: one.GetError(), NextAction: one.GetNextAction(),
	}
	switch one.GetStatus() {
	case drillsv1.DrillStatus_DRILL_STATUS_REQUESTED:
		out.Status = "requested"
	case drillsv1.DrillStatus_DRILL_STATUS_RUNNING:
		out.Status = "running"
	case drillsv1.DrillStatus_DRILL_STATUS_VERIFIED:
		out.Status = "verified"
	case drillsv1.DrillStatus_DRILL_STATUS_FAILED:
		out.Status = "failed"
	case drillsv1.DrillStatus_DRILL_STATUS_NOT_TESTED:
		out.Status = "not_tested"
	default:
		out.Status = "unknown"
	}
	if at := one.GetRequestedAt(); at != nil {
		out.RequestedAt = at.AsTime()
	}
	if at := one.GetFinishedAt(); at != nil {
		out.FinishedAt = at.AsTime()
	}
	return out
}
