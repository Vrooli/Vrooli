package openemr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"connectrpc.com/connect"
	plansv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans"
	plansconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/plans/plans_v1connect"
	runsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs"
	runsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/runs/runs_v1connect"
	sourcesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/sources"
	targetsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/targets"
	targetsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/data-backup-manager/v1/targets/targets_v1connect"
)

type backupBinding struct {
	TargetID      string `json:"target_id"`
	PlanID        string `json:"plan_id"`
	DestinationID string `json:"destination_id"`
}

// Backup creates the resource's quiesced DB+site recovery bundle and then
// triggers a single DBM run. Its stored DBM plan is disabled; no unattended
// schedule or recovery drill is installed by this resource.
func (o *Owner) Backup(ctx context.Context, id, destinationID string) (Receipt, error) {
	var result Receipt
	err := o.withAdmission(ctx, "backup-"+id, func(opCtx context.Context) error {
		var e error
		result, e = o.backup(opCtx, id, destinationID)
		return e
	})
	return result, err
}

func (o *Owner) backup(ctx context.Context, id, destinationID string) (Receipt, error) {
	if !instancePattern.MatchString(id) {
		return Receipt{}, ErrInvalidInstance
	}
	destinationID = strings.TrimSpace(destinationID)
	if destinationID == "" {
		return Receipt{}, errors.New("DBM destination ID is required")
	}
	snapshot, err := o.snapshot(ctx, id)
	if err != nil {
		return Receipt{}, err
	}
	p, err := o.paths(id)
	if err != nil {
		return Receipt{}, err
	}
	base := strings.TrimSpace(os.Getenv("DATA_BACKUP_MANAGER_API_BASE"))
	if base == "" {
		base = "http://localhost:15001/api/v1"
	}
	httpClient := &http.Client{Timeout: 45 * time.Second}
	targets := targetsconnect.NewTargetsServiceClient(httpClient, base)
	plans := plansconnect.NewPlansServiceClient(httpClient, base)
	runs := runsconnect.NewRunsServiceClient(httpClient, base)
	bindingPath := filepath.Join(p.Root, "dbm-binding.json")
	binding := backupBinding{}
	if b, e := os.ReadFile(bindingPath); e == nil {
		_ = json.Unmarshal(b, &binding)
	} else if !errors.Is(e, os.ErrNotExist) {
		return Receipt{}, e
	}
	owner, name := "resource-openemr", "openemr-"+id+"-snapshots"
	var targetID string
	if binding.TargetID != "" {
		r, e := targets.GetTarget(ctx, connect.NewRequest(&targetsv1.GetTargetRequest{Id: binding.TargetID}))
		if e == nil && r.Msg != nil && r.Msg.Target != nil && r.Msg.Target.Owner == owner && r.Msg.Target.Name == name && r.Msg.Target.Locator == p.Snapshots {
			targetID = r.Msg.Target.Id
		}
	}
	if targetID == "" {
		r, e := targets.RegisterTarget(ctx, connect.NewRequest(&targetsv1.RegisterTargetRequest{Owner: owner, Name: name, SourceKind: sourcesv1.SourceKind_SOURCE_KIND_FILESYSTEM, Locator: p.Snapshots}))
		if e != nil {
			return Receipt{}, fmt.Errorf("register OpenEMR recovery tree with DBM: %w", e)
		}
		if r.Msg == nil || r.Msg.Target == nil {
			return Receipt{}, errors.New("DBM returned no OpenEMR target")
		}
		targetID = r.Msg.Target.Id
	}
	planID := ""
	if binding.TargetID == targetID && binding.DestinationID == destinationID && binding.PlanID != "" {
		r, e := plans.GetPlan(ctx, connect.NewRequest(&plansv1.GetPlanRequest{Id: binding.PlanID}))
		if e == nil && r.Msg != nil && r.Msg.Plan != nil && !r.Msg.Plan.Enabled && contains(r.Msg.Plan.TargetIds, targetID) && contains(r.Msg.Plan.DestinationIds, destinationID) {
			planID = r.Msg.Plan.Id
		}
	}
	if planID == "" {
		r, e := plans.CreatePlan(ctx, connect.NewRequest(&plansv1.CreatePlanRequest{Name: "OpenEMR manual recovery " + id, TargetIds: []string{targetID}, DestinationIds: []string{destinationID}, Schedule: "8760h", Retention: &plansv1.RetentionPolicy{KeepLatest: 3}, Enabled: false, AllowIncompleteCoverage: true, ProtectionTier: plansv1.ProtectionTier_PROTECTION_TIER_FULL_PRIMARY}))
		if e != nil {
			return Receipt{}, fmt.Errorf("create disabled manual DBM plan for OpenEMR snapshot: %w", e)
		}
		if r.Msg == nil || r.Msg.Plan == nil {
			return Receipt{}, errors.New("DBM returned no OpenEMR backup plan")
		}
		planID = r.Msg.Plan.Id
	}
	binding = backupBinding{TargetID: targetID, PlanID: planID, DestinationID: destinationID}
	encoded, _ := json.MarshalIndent(binding, "", "  ")
	if err = os.WriteFile(bindingPath, append(encoded, '\n'), 0o600); err != nil {
		return Receipt{}, err
	}
	queued, err := runs.TriggerRun(ctx, connect.NewRequest(&runsv1.TriggerRunRequest{PlanId: planID}))
	if err != nil {
		return Receipt{}, fmt.Errorf("trigger manual DBM backup: %w", err)
	}
	if queued.Msg == nil || queued.Msg.Run == nil {
		return Receipt{}, errors.New("DBM returned no run for OpenEMR backup")
	}
	runID := queued.Msg.Run.Id
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		got, e := runs.GetRun(ctx, connect.NewRequest(&runsv1.GetRunRequest{Id: runID}))
		if e != nil {
			return Receipt{}, fmt.Errorf("read DBM backup run: %w", e)
		}
		if got.Msg == nil || got.Msg.Run == nil {
			return Receipt{}, errors.New("DBM returned no backup run state")
		}
		run := got.Msg.Run
		switch run.Status {
		case runsv1.RunStatus_RUN_STATUS_COMPLETED:
			matched := false
			for _, outcome := range run.Outcomes {
				if outcome != nil && outcome.TargetId == targetID && outcome.DestinationId == destinationID && outcome.Status == runsv1.TargetOutcomeStatus_TARGET_OUTCOME_STATUS_SUCCEEDED {
					matched = true
					break
				}
			}
			if !matched {
				return Receipt{}, fmt.Errorf("DBM run %s completed without a successful OpenEMR target outcome", runID)
			}
			snapshot.Status = "backup-verified"
			snapshot.Details = "manual DBM run " + runID + " completed against the quiesced database+site recovery tree"
			return snapshot, nil
		case runsv1.RunStatus_RUN_STATUS_PARTIAL_FAILED, runsv1.RunStatus_RUN_STATUS_FAILED:
			return Receipt{}, fmt.Errorf("DBM OpenEMR backup run %s ended %s: %s", runID, run.Status.String(), run.Error)
		}
		select {
		case <-ctx.Done():
			return Receipt{}, ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return Receipt{}, fmt.Errorf("DBM OpenEMR backup run %s did not finish within 15 minutes", runID)
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
