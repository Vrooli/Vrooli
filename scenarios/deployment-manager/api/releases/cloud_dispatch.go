package releases

import (
	"context"
	"database/sql"
	"errors"
)

const deploymentUnsent = "deployment-unsent"

func (result *DeployResult) refusedBeforeDispatch(req *DeployRequest) bool {
	if result == nil || result.Status != "blocked" || result.ReleaseID != req.ReleaseID ||
		result.CloudDeploymentID != "" || len(result.PublishedVersions) != 0 {
		return false
	}
	return result.CloudDispatchRefusal.matchesReservation(req)
}

func (refusal *CloudDispatchRefusal) matchesReservation(req *DeployRequest) bool {
	return refusal != nil && req.CloudAcquireCompute && req.CloudExistingDeploymentID == "" &&
		refusal.OperationID == req.OperationID && refusal.InstanceID != "" &&
		refusal.InstanceID == req.CloudComputeManagerInstanceID &&
		refusal.TargetKey != "" && refusal.TargetKey == req.CloudTargetID
}

// Check history in the same transaction that saves the cancellation. Only
// one orchestrator invocation paired with its explicit refusal on the same
// lease can be ruled out. Every other interruption remains protected.
func (op *Operation) verifyDispatchHistory(ctx context.Context, tx *sql.Tx) error {
	var count int
	var started, refused uint64
	err := tx.QueryRowContext(ctx, `SELECT COUNT(*),
		coalesce(max(CASE WHEN active_stage='orchestrate' AND status='running' THEN fence END),0),
		coalesce(max(CASE WHEN active_stage=$2 AND status='failed' THEN fence END),0)
		FROM release_operation_events
		WHERE operation_id=$1 AND active_stage IN ('orchestrate','reconcile-cloud','reconcile','verify-cloud',$2)`,
		op.ID, deploymentUnsent).Scan(&count, &started, &refused)
	if err != nil {
		return err
	}
	if op.ActiveStage == deploymentUnsent {
		if op.Status == OperationFailed && count == 2 && started > 0 && started == refused {
			return nil
		}
	} else if count == 0 {
		return nil
	}
	return errors.New("the deployment history cannot rule out an owner request")
}
