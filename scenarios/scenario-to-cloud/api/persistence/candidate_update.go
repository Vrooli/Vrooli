package persistence

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"scenario-to-cloud/apierrors"
	"scenario-to-cloud/domain"
)

// CandidateUpdateStage is the compare-and-swap input for atomic candidate
// staging and operation admission. The update and operation row commit or
// roll back together.
type CandidateUpdateStage struct {
	ExpectedFence     uint64
	ExpectedUpdatedAt time.Time
	ExpectedBundleSHA string
	ExpectedTargetKey string
	Manifest          json.RawMessage
	BundlePath        *string
	BundleSHA256      string
	BundleSizeBytes   int64
}

// AdmitCandidateUpdate atomically stages the reviewed manifest and bundle
// and creates its durable operation. Equal request-key/digest retries return
// the original operation without applying the stage a second time.
func (r *Repository) AdmitCandidateUpdate(ctx context.Context, op *domain.CloudOperation, stage CandidateUpdateStage) (*domain.CloudOperation, bool, error) {
	if op == nil || op.ID == "" || op.DeploymentID == "" || op.RequestKey == "" || op.PlanDigest == "" || len(op.Plan) == 0 {
		return nil, false, apierrors.New(apierrors.CodeInvalidRequest, "candidate operation identity and plan are required")
	}
	if stage.ExpectedTargetKey == "" || stage.ExpectedBundleSHA == "" || stage.BundleSHA256 == "" || stage.BundleSizeBytes <= 0 || len(stage.Manifest) == 0 {
		return nil, false, apierrors.New(apierrors.CodeInvalidRequest, "candidate stage and current deployment preconditions are required")
	}
	if op.CreatedAt.IsZero() {
		op.CreatedAt = time.Now().UTC()
	}
	op.UpdatedAt = op.CreatedAt
	if op.State == "" {
		op.State = domain.OperationAdmitted
	}
	tx, err := r.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelSerializable})
	if err != nil {
		return nil, false, fmt.Errorf("begin candidate update admission: %w", err)
	}
	defer tx.Rollback()

	lookup := `SELECT ` + cloudOperationColumns + ` FROM cloud_operations WHERE deployment_id = $1 AND request_key = $2`
	existing, err := scanCloudOperation(tx.QueryRowContext(ctx, lookup, op.DeploymentID, op.RequestKey))
	if err == nil {
		if existing.PlanDigest != op.PlanDigest {
			return nil, false, requestKeyConflict(existing, op.PlanDigest, op.RequestKey)
		}
		if err := tx.Commit(); err != nil {
			return nil, false, fmt.Errorf("finish candidate replay: %w", err)
		}
		return existing, false, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, fmt.Errorf("read candidate operation key: %w", err)
	}

	// A candidate update stages against a serving baseline bound by fence,
	// target, bundle and updated_at. A record whose previous candidate failed is
	// still serving its predecessor, so it is recoverable here as well as from
	// the normal deployed state; the baseline binding is unchanged.
	const update = `UPDATE deployments SET
		manifest = $2, bundle_path = $3, bundle_sha256 = $4, bundle_size_bytes = $5,
		status = $6, desired_state = $7, error_message = NULL, error_step = NULL,
		progress_step = NULL, progress_percent = 0, updated_at = $8
		WHERE id = $1 AND fence = $9 AND status IN ($10, 'failed') AND target_key = $11
		AND bundle_sha256 = $12 AND updated_at = $13`
	result, err := tx.ExecContext(ctx, update, op.DeploymentID, stage.Manifest, stage.BundlePath, stage.BundleSHA256,
		stage.BundleSizeBytes, domain.StatusSetupRunning, domain.DesiredRunning, op.CreatedAt,
		stage.ExpectedFence, domain.StatusDeployed, stage.ExpectedTargetKey, stage.ExpectedBundleSHA, stage.ExpectedUpdatedAt)
	if err != nil {
		return nil, false, fmt.Errorf("stage candidate deployment: %w", err)
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return nil, false, fmt.Errorf("check candidate stage: %w", err)
	}
	if rows != 1 {
		_ = tx.Rollback()
		if replay, handled, replayErr := r.candidateUpdateReplay(ctx, op); handled {
			return replay, false, replayErr
		}
		return nil, false, apierrors.New(apierrors.CodePlanStale, "Deployment changed after candidate review; preview it again").WithDetail("deployment_id", op.DeploymentID).WithDetail("expected_fence", stage.ExpectedFence)
	}

	const insert = `INSERT INTO cloud_operations (
		id, deployment_id, request_key, plan_digest, plan, state, fence, created_at, updated_at
	) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`
	if _, err := tx.ExecContext(ctx, insert, op.ID, op.DeploymentID, op.RequestKey, op.PlanDigest, nullableJSON(op.Plan), op.State, op.Fence, op.CreatedAt); err != nil {
		_ = tx.Rollback()
		if replay, handled, replayErr := r.candidateUpdateReplay(ctx, op); handled {
			return replay, false, replayErr
		}
		return nil, false, fmt.Errorf("insert candidate operation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		if replay, handled, replayErr := r.candidateUpdateReplay(ctx, op); handled {
			return replay, false, replayErr
		}
		return nil, false, fmt.Errorf("commit candidate update admission: %w", err)
	}
	return op, true, nil
}

func (r *Repository) candidateUpdateReplay(ctx context.Context, submitted *domain.CloudOperation) (*domain.CloudOperation, bool, error) {
	existing, err := r.GetOperationByRequestKey(ctx, submitted.DeploymentID, submitted.RequestKey)
	if err != nil {
		return nil, false, err
	}
	if existing == nil {
		return nil, false, nil
	}
	if existing.PlanDigest != submitted.PlanDigest {
		return nil, true, requestKeyConflict(existing, submitted.PlanDigest, submitted.RequestKey)
	}
	return existing, true, nil
}

func requestKeyConflict(existing *domain.CloudOperation, submittedDigest, requestKey string) error {
	return apierrors.New(apierrors.CodeRequestKeyConflict, "Request key was already used with a different plan").
		WithDetail("request_key", requestKey).
		WithDetail("existing_operation_id", existing.ID).
		WithDetail("existing_plan_digest", existing.PlanDigest).
		WithDetail("submitted_plan_digest", submittedDigest)
}
