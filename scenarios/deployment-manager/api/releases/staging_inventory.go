package releases

import (
	"context"
	"encoding/json"
)

// StagingOrders joins durable purchase history to the destination picker.
// Updates can outnumber the operations visible on a single activity page.
type StagingOrders struct {
	Unbound       map[string]RetiredServer // Failed create with no saved deployment ID, keyed by exact rental.
	LatestID      string
	LatestRetired bool
	Retired       map[string]RetiredServer
}

type RetiredServer struct {
	OperationID string
	TargetID    string
	InstanceID  string
}

func (s RetiredServer) Matches(id string) bool {
	return id != "" && s.InstanceID != "" && (id == s.TargetID || id == "compute-manager:"+s.InstanceID)
}

func (r *SQLRepository) StagingOrders(ctx context.Context) (StagingOrders, error) {
	rows, err := r.db.QueryContext(ctx, `
 SELECT o.id,o.release_id,o.status,coalesce(o.active_stage,''),o.request_snapshot,coalesce(s.deployment_id,''),coalesce(s.state,'')
 FROM release_operations o
 JOIN releases r ON r.id=o.release_id AND r.profile_id=o.profile_id
 LEFT JOIN release_operation_cloud_steps s ON s.operation_id=o.id
 WHERE o.profile_id=$1 AND (o.idempotency_key=$2 OR substr(o.idempotency_key,1,length($2)+1)=$2||':')
 ORDER BY o.created_at DESC,o.id DESC`, CloudA2ProfileID, stagingOrderPrefix)
	if err != nil {
		return StagingOrders{}, err
	}
	defer rows.Close()
	history := StagingOrders{Unbound: make(map[string]RetiredServer), Retired: make(map[string]RetiredServer)}
	for rows.Next() {
		var op Operation
		var raw []byte
		var deployment, state string
		if err := rows.Scan(&op.ID, &op.ReleaseID, &op.Status, &op.ActiveStage, &raw, &deployment, &state); err != nil {
			return StagingOrders{}, err
		}
		if history.LatestID == "" {
			history.LatestID = op.ID
		}
		if deployment == "" && state != "intent" && history.LatestID != op.ID {
			continue
		}
		var saved durableDeployRequest
		if json.Unmarshal(raw, &saved) != nil || !op.stagingRelease(saved) || !saved.serverRetired(&op) {
			continue
		}
		if op.ID == history.LatestID {
			history.LatestRetired = true
		}
		server := RetiredServer{OperationID: op.ID, TargetID: saved.CloudTargetID, InstanceID: saved.CloudComputeManagerInstanceID}
		if deployment != "" {
			history.Retired[deployment] = server
		} else if state == "intent" && server.InstanceID != "" {
			history.Unbound[server.InstanceID] = server
		}
	}
	return history, rows.Err()
}
