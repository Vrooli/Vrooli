package persistence

import (
	"context"
	"errors"

	"scenario-to-cloud/domain"
)

// DeployedOperation reads the operation that acquired this exact deployment
// generation. A worker retry can make an older admission the current writer.
// Admission time and publication history do not establish ownership.
func (r *Repository) DeployedOperation(ctx context.Context, dep *domain.Deployment) (*domain.CloudOperation, error) {
	if dep == nil || dep.Status != domain.StatusDeployed || dep.Fence == 0 {
		return nil, errors.New("deployment has no active completed run")
	}
	q := `SELECT ` + cloudOperationColumns + ` FROM cloud_operations
		WHERE deployment_id=$1 AND fence=$2
		AND EXISTS (SELECT 1 FROM deployments WHERE id=$1 AND fence=$2 AND status=$3 AND updated_at=$4
			AND last_deployed_at >= cloud_operations.created_at)
		LIMIT 2`
	matches, err := r.queryOperations(ctx, q, dep.ID, dep.Fence, domain.StatusDeployed, dep.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if len(matches) != 1 || matches[0].State != domain.OperationSucceeded || matches[0].TerminalAt == nil {
		return nil, errors.New("deployment has no unique successful operation at its current fence")
	}
	return matches[0], nil
}
