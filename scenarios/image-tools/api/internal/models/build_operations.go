package models

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"image-tools/internal/modelenv"

	"github.com/vrooli/envkit-go"
	platform "github.com/vrooli/platform-go"
)

// BuildOperationOwner provides the native cgroup-backed lifecycle for the
// exporter child. The intent is persisted by InstallStore before Start.
type BuildOperationOwner interface {
	NewIntent(string, string, platform.OperationSpec) (platform.OperationIntent, error)
	Start(context.Context, platform.OperationIntent, platform.OperationSpec) (*platform.OwnedOperation, error)
	Lookup(context.Context, platform.OperationIntent) (platform.OperationRef, error)
	Inspect(context.Context, platform.OperationRef) (platform.OperationObservation, error)
	Stop(context.Context, platform.OperationRef) (platform.OperationStopReceipt, error)
	Release(context.Context, platform.OperationRef) error
}

type buildOperationRecord struct {
	JobID      string
	ModelID    string
	Intent     platform.OperationIntent
	State      string
	Result     string
	ExitStatus int
}

func (s *InstallStore) saveBuildOperation(ctx context.Context, record buildOperationRecord) error {
	intentJSON, err := json.Marshal(record.Intent)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO model_build_operation(job_id,model_id,intent_json,state,updated_at)
VALUES(?,?,?,'starting',?) ON CONFLICT(job_id) DO NOTHING`, record.JobID, record.ModelID, string(intentJSON), time.Now().UTC().Format(time.RFC3339Nano))
	if err != nil {
		return fmt.Errorf("models: persist build operation intent: %w", err)
	}
	existing, ok, err := s.getBuildOperation(ctx, record.JobID)
	if err != nil {
		return err
	}
	if !ok || existing.ModelID != record.ModelID || existing.Intent != record.Intent {
		return errors.New("models: build operation job identity already has a different intent")
	}
	return nil
}

func (s *InstallStore) getBuildOperation(ctx context.Context, jobID string) (buildOperationRecord, bool, error) {
	var record buildOperationRecord
	var intentJSON string
	if err := s.db.QueryRowContext(ctx, `SELECT job_id,model_id,intent_json,state,result,exit_status
FROM model_build_operation WHERE job_id=?`, jobID).Scan(&record.JobID, &record.ModelID, &intentJSON, &record.State, &record.Result, &record.ExitStatus); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return buildOperationRecord{}, false, nil
		}
		return buildOperationRecord{}, false, fmt.Errorf("models: load build operation: %w", err)
	}
	if err := json.Unmarshal([]byte(intentJSON), &record.Intent); err != nil {
		return buildOperationRecord{}, false, fmt.Errorf("models: decode persisted build operation intent: %w", err)
	}
	return record, true, nil
}

func (s *InstallStore) updateBuildOperation(ctx context.Context, record buildOperationRecord) error {
	intentJSON, err := json.Marshal(record.Intent)
	if err != nil {
		return err
	}
	result, err := s.db.ExecContext(ctx, `UPDATE model_build_operation SET state=?,result=?,exit_status=?,updated_at=?
WHERE job_id=? AND model_id=? AND intent_json=?`, record.State, record.Result, record.ExitStatus,
		time.Now().UTC().Format(time.RFC3339Nano), record.JobID, record.ModelID, string(intentJSON))
	if err != nil {
		return fmt.Errorf("models: update build operation state: %w", err)
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return errors.New("models: persisted build operation identity changed")
	}
	return nil
}

func (s *InstallStore) pendingBuildOperation(ctx context.Context, modelID string) (buildOperationRecord, bool, error) {
	var jobID string
	if err := s.db.QueryRowContext(ctx, `SELECT job_id FROM model_build_operation
WHERE model_id=? AND state IN ('starting','running','outcome_unknown') ORDER BY updated_at LIMIT 1`, modelID).Scan(&jobID); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return buildOperationRecord{}, false, nil
		}
		return buildOperationRecord{}, false, err
	}
	return s.getBuildOperation(ctx, jobID)
}

type platformBuildOperations struct{}

func (platformBuildOperations) NewIntent(owner, attempt string, spec platform.OperationSpec) (platform.OperationIntent, error) {
	return platform.NewOperationIntent(owner, attempt, spec)
}

func (platformBuildOperations) Start(ctx context.Context, intent platform.OperationIntent, spec platform.OperationSpec) (*platform.OwnedOperation, error) {
	return platform.StartOwnedOperation(ctx, intent, spec)
}

func (platformBuildOperations) Lookup(ctx context.Context, intent platform.OperationIntent) (platform.OperationRef, error) {
	return platform.LookupOwnedOperation(ctx, intent)
}

func (platformBuildOperations) Inspect(ctx context.Context, ref platform.OperationRef) (platform.OperationObservation, error) {
	return platform.InspectOwnedOperation(ctx, ref)
}

func (platformBuildOperations) Stop(ctx context.Context, ref platform.OperationRef) (platform.OperationStopReceipt, error) {
	return platform.StopOwnedOperation(ctx, ref)
}

func (platformBuildOperations) Release(ctx context.Context, ref platform.OperationRef) error {
	return platform.ReleaseOwnedOperation(ctx, ref)
}

// NewPlatformBuildOperationOwner returns the canonical cgroup-backed owner
// used to bound and reap exporter processes.
func NewPlatformBuildOperationOwner() BuildOperationOwner { return platformBuildOperations{} }

func (in *Installer) runOwnedBuild(ctx context.Context, jobID, modelID, dir, python string, args, extraEnv []string) ([]byte, error, bool) {
	owner := in.Build.Operations
	if owner == nil || in.State == nil {
		return nil, errors.New("models: native build owner and durable install store are required"), false
	}
	// Builds convert installed weights; like inference they never download.
	env := envkit.Env(modelenv.Apply(envkit.WithOverlay(envkit.Env(os.Environ()), envkit.SameScenario, envkit.Env(extraEnv)), modelenv.ModeInference))
	spec := platform.OperationSpec{
		Path: python, Args: append([]string(nil), args...), Env: []string(env), Dir: dir,
		// CPUWeight is a relative systemd scheduling weight, not a quota. The
		// shared broker separately reserves 2000 millicores, while the exporter
		// environment caps its PyTorch/BLAS worker pools at two threads.
		Limits: platform.OperationLimits{MemoryMaxBytes: lamaBuildRAMBytes, TasksMax: 4096, CPUWeight: 100, WallTime: lamaBuildTimeout},
	}

	record, exists, err := in.buildIntent(ctx, jobID, modelID, spec)
	if err != nil {
		return nil, err, false
	}
	ref, retain, err := in.findOrStart(ctx, record, exists, spec)
	if err != nil {
		return nil, err, retain
	}
	return in.awaitBuild(ctx, record, ref)
}

func (in *Installer) buildIntent(ctx context.Context, jobID, modelID string, spec platform.OperationSpec) (buildOperationRecord, bool, error) {
	if pending, ok, err := in.State.pendingBuildOperation(ctx, modelID); err != nil {
		return buildOperationRecord{}, false, err
	} else if ok && pending.JobID != jobID {
		return buildOperationRecord{}, false, fmt.Errorf("models: build operation %s for %s remains unreconciled in state %s", pending.JobID, modelID, pending.State)
	}

	record, exists, err := in.State.getBuildOperation(ctx, jobID)
	if err != nil {
		return record, false, err
	}
	if exists {
		if record.ModelID != modelID {
			return record, true, errors.New("models: build job is already bound to another model")
		}
		return record, true, nil
	}
	intent, err := in.Build.Operations.NewIntent("image-tools-model-build", jobID, spec)
	if err != nil {
		return record, false, fmt.Errorf("models: create native build intent: %w", err)
	}
	record = buildOperationRecord{JobID: jobID, ModelID: modelID, Intent: intent, State: "starting"}
	return record, false, in.State.saveBuildOperation(ctx, record)
}

func missingOperation(err error) bool {
	return errors.Is(err, platform.ErrOperationNotFound) || errors.Is(err, platform.ErrOperationOutcomeLost)
}

// Only this call's newly persisted intent can be dispatched. After an
// ambiguous start, look up that exact intent before deciding on lease release.
func (in *Installer) findOrStart(ctx context.Context, record buildOperationRecord, exists bool, spec platform.OperationSpec) (platform.OperationRef, bool, error) {
	owner := in.Build.Operations
	ref, err := owner.Lookup(ctx, record.Intent)
	switch {
	case err == nil:
		return ref, false, nil
	case !missingOperation(err):
		return ref, false, fmt.Errorf("models: recover native exporter: %w", err)
	case exists:
		return ref, false, fmt.Errorf("models: persisted exporter outcome is unavailable; refusing redispatch: %w", err)
	}
	started, startErr := owner.Start(ctx, record.Intent, spec)
	if startErr == nil && started != nil && started.Ref.NativeInvocationID != "" {
		return started.Ref, false, nil
	}
	ref, err = owner.Lookup(ctx, record.Intent)
	if err == nil {
		return ref, false, nil
	}
	cause := errors.Join(startErr, err)
	record.State, record.Result = "outcome_unknown", cause.Error()
	persistErr := in.State.updateBuildOperation(context.WithoutCancel(ctx), record)
	return ref, true, errors.Join(fmt.Errorf("models: native exporter dispatch outcome unknown, RAM claim retained until expiry: %w", cause), persistErr)
}

func (r buildOperationRecord) terminal(state string, obs platform.OperationObservation) buildOperationRecord {
	r.State, r.Result, r.ExitStatus = state, obs.Result, obs.ExecMainStatus
	return r
}

func stopped(obs platform.OperationObservation) bool {
	return obs.State == platform.OperationStoppedOutcomeKnown && obs.ExitKnown && !obs.Populated
}

func (in *Installer) awaitBuild(ctx context.Context, record buildOperationRecord, ref platform.OperationRef) ([]byte, error, bool) {
	owner := in.Build.Operations
	fail := func(state string, cause error) ([]byte, error, bool) {
		err, retain := in.cleanupOwnedBuild(record, ref, state)
		return nil, errors.Join(cause, err), retain
	}
	record.State, record.Result, record.ExitStatus = "running", "", 0
	if err := in.State.updateBuildOperation(ctx, record); err != nil {
		return fail("outcome_unknown", fmt.Errorf("models: persist running exporter state: %w", err))
	}
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return fail("cancelled", ctx.Err())
		}
		obs, err := owner.Inspect(ctx, ref)
		if err != nil {
			return fail("outcome_unknown", fmt.Errorf("models: inspect native exporter: %w", err))
		}
		if stopped(obs) {
			if err := in.State.updateBuildOperation(ctx, record.terminal("terminal", obs)); err != nil {
				return fail("outcome_unknown", err)
			}
			if releaseErr := owner.Release(ctx, ref); releaseErr != nil {
				return nil, fmt.Errorf("models: release terminal native exporter: %w", releaseErr), false
			}
			if obs.Result != "success" || obs.ExecMainStatus != 0 {
				return nil, fmt.Errorf("native exporter exited with result=%s status=%d", obs.Result, obs.ExecMainStatus), false
			}
			return nil, nil, false
		}
		<-ticker.C
	}
}

// recoverPendingBuild reconciles persisted operations from an earlier API/job
// lifetime before a new RAM lease is acquired or a replacement build is started.
func (in *Installer) recoverPendingBuild(ctx context.Context, modelID string) error {
	if in.Build == nil || in.Build.Operations == nil || in.State == nil {
		return nil
	}
	record, ok, err := in.State.pendingBuildOperation(ctx, modelID)
	if err != nil || !ok {
		return err
	}

	return in.reconcileBuild(ctx, record)
}

func (in *Installer) reconcileBuild(ctx context.Context, record buildOperationRecord) error {
	owner := in.Build.Operations
	ref, err := owner.Lookup(ctx, record.Intent)
	if missingOperation(err) {
		record.State, record.Result, record.ExitStatus = "lost", err.Error(), 0
		if updateErr := in.State.updateBuildOperation(ctx, record); updateErr != nil {
			return errors.Join(fmt.Errorf("models: record missing prior build operation: %w", err), updateErr)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("models: recover persisted build operation: %w", err)
	}
	observation, err := owner.Inspect(ctx, ref)
	if err != nil {
		return fmt.Errorf("models: inspect persisted build operation: %w", err)
	}

	if !stopped(observation) {
		observation, err = stopAndInspect(ctx, owner, ref)
		if err != nil {
			return fmt.Errorf("models: prior build cleanup: %w", err)
		}
	}
	if err := in.State.updateBuildOperation(ctx, record.terminal("recovered", observation)); err != nil {
		return fmt.Errorf("models: persist recovered build state: %w", err)
	}
	if err := owner.Release(ctx, ref); err != nil {
		return fmt.Errorf("models: release recovered build operation: %w", err)
	}
	return nil
}

// Both recovery and cancellation must prove the operation tree has stopped
// and obtain the native exit result before replacing the exporter.
func stopAndInspect(ctx context.Context, owner BuildOperationOwner, ref platform.OperationRef) (platform.OperationObservation, error) {
	receipt, err := owner.Stop(ctx, ref)
	if err != nil || !receipt.NativeQuiescent {
		return platform.OperationObservation{}, fmt.Errorf("cannot prove quiescence: %w", cmp.Or(err, platform.ErrOperationNotQuiescent))
	}
	obs, err := owner.Inspect(ctx, ref)
	if err != nil || !obs.ExitKnown || obs.Populated {
		return obs, fmt.Errorf("lacks terminal evidence: %w", cmp.Or(err, platform.ErrOperationNotQuiescent))
	}
	return obs, nil
}

// cleanupOwnedBuild is the only post-dispatch cleanup path. A claim may be
// released only after the owner proves the exact operation tree is quiescent.
// If that proof is unavailable, stop renewing but leave the reservation to
// expire naturally; returning retain=true prevents premature RAM release.
func (in *Installer) cleanupOwnedBuild(record buildOperationRecord, ref platform.OperationRef, state string) (error, bool) {
	cleanupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	owner := in.Build.Operations

	terminal, err := stopAndInspect(cleanupCtx, owner, ref)
	if err != nil {
		record.State, record.Result = "outcome_unknown", err.Error()
		persistErr := in.State.updateBuildOperation(cleanupCtx, record)
		return errors.Join(fmt.Errorf("models: exporter cleanup failed; RAM claim retained until expiry: %w", err), persistErr), true
	}
	if err := in.State.updateBuildOperation(cleanupCtx, record.terminal(state, terminal)); err != nil {
		return errors.Join(fmt.Errorf("models: persist cleaned exporter state: %w", err), owner.Release(cleanupCtx, ref)), false
	}
	if err := owner.Release(cleanupCtx, ref); err != nil {
		return fmt.Errorf("models: release cleaned exporter operation: %w", err), false
	}
	return nil, false
}
