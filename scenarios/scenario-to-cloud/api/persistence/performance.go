package persistence

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"scenario-to-cloud/domain"
)

// operationPerformanceColumns is the operation column list, table-qualified for
// the join against deployments that resolves the identity facets the
// deployment performance measures filter by.
const operationPerformanceColumns = `
		o.id, o.deployment_id, o.request_key, o.plan_digest, o.plan, o.state, o.fence,
		o.worker_id, o.lease_expires_at, o.heartbeat_at, o.cancel_requested,
		o.unknown_effects, o.step_receipts, o.active_step, o.result, o.error,
		o.created_at, o.updated_at, o.terminal_at`

// ListTerminalOperationRuns returns every terminal operation whose completion
// falls in [from, to), joined with its owning deployment's identity facets. It
// is the durable read behind the deployment performance measures: the operation
// record carries the timing (created_at, terminal_at, step receipts) and the
// deployment carries the environment/scenario/target a measure filters by.
//
// The window is over terminal_at, so a run is attributed to the period it
// finished in — the only period in which its total duration is known.
func (r *Repository) ListTerminalOperationRuns(ctx context.Context, from, to time.Time) ([]domain.OperationRunRow, error) {
	if !to.After(from) {
		return nil, nil
	}
	q := `SELECT ` + operationPerformanceColumns + `,
			d.scenario_id, d.environment, d.target_key
		FROM cloud_operations o
		JOIN deployments d ON d.id = o.deployment_id
		WHERE o.state IN ('succeeded', 'failed', 'failed_recovery', 'cancelled')
		  AND o.terminal_at >= $1 AND o.terminal_at < $2
		ORDER BY o.terminal_at ASC, o.id ASC`
	rows, err := r.db.QueryContext(ctx, q, from.UTC(), to.UTC())
	if err != nil {
		return nil, fmt.Errorf("list terminal operation runs: %w", err)
	}
	defer rows.Close()
	var out []domain.OperationRunRow
	for rows.Next() {
		row, err := scanOperationRunRow(rows)
		if err != nil {
			return nil, fmt.Errorf("scan terminal operation run: %w", err)
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

// scanOperationRunRow scans one joined operation+deployment row.
func scanOperationRunRow(row rowScanner) (domain.OperationRunRow, error) {
	op := &domain.CloudOperation{}
	var (
		plan, unknownEffects, stepReceipts, activeStep, result, errJSON domain.NullRawMessage
		workerID                                                        sql.NullString
		scenarioID, environment, targetKey                              sql.NullString
	)
	if err := row.Scan(
		&op.ID, &op.DeploymentID, &op.RequestKey, &op.PlanDigest, &plan, &op.State, &op.Fence,
		&workerID, &op.LeaseExpiresAt, &op.HeartbeatAt, &op.CancelRequested,
		&unknownEffects, &stepReceipts, &activeStep, &result, &errJSON,
		&op.CreatedAt, &op.UpdatedAt, &op.TerminalAt,
		&scenarioID, &environment, &targetKey,
	); err != nil {
		return domain.OperationRunRow{}, err
	}
	if !op.State.IsValid() {
		return domain.OperationRunRow{}, fmt.Errorf("unknown persisted state %q", op.State)
	}
	op.WorkerID = workerID.String
	op.Plan = plan.Data
	op.UnknownEffects = unknownEffects.Data
	op.StepReceipts = stepReceipts.Data
	op.ActiveStep = activeStep.Data
	op.Result = result.Data
	op.Error = errJSON.Data
	return domain.OperationRunRow{
		Operation:   op,
		ScenarioID:  scenarioID.String,
		Environment: environment.String,
		TargetKey:   targetKey.String,
	}, nil
}
