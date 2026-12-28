package deployments

import (
	"context"
	"errors"

	"deployment-manager/releases"
	operationsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations"
	"github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations/operationsv1connect"
)

func (o *Orchestrator) ConfirmStagingDispatchSettled(ctx context.Context, step *releases.CloudStep, targetID, instanceID string) error {
	client, ok := o.cloudClient.(releases.StagingDispatchObserver)
	if !ok {
		return errors.New("cloud operation lookup unavailable")
	}
	return client.ConfirmStagingDispatchSettled(ctx, step, targetID, instanceID)
}

var errUnsettledDispatch = errors.New("Scenario to Cloud could not confirm the final state of this staging deployment")

// This read can substantiate a decision to abandon a failed rollout. It
// cannot approve, resume, cancel, or declare the application healthy.
func (c *HTTPCloudHealthClient) ConfirmStagingDispatchSettled(ctx context.Context, step *releases.CloudStep, targetID, instanceID string) error {
	if step == nil || step.OperationID == "" || step.RequestKey != "dm-cloud:"+step.OperationID || targetID == "" || instanceID == "" {
		return errUnsettledDispatch
	}
	rows, err := c.ListScenarioDeployments(ctx, "web-console")
	if err != nil {
		return err
	}
	row, err := stagingDispatchTarget(rows, step, targetID, instanceID)
	if err != nil || row == nil {
		return err
	}
	var list operationsv1.ListDeploymentOperationsResponse
	req := &operationsv1.ListDeploymentOperationsRequest{DeploymentId: row.DeploymentID}
	if err := c.readOperation(ctx, operationsv1connect.OperationsServiceListDeploymentOperationsProcedure, req, &list); err != nil {
		return err
	}
	if !settledStagingOperations(step, row, &list) {
		return errUnsettledDispatch
	}
	return nil
}

func stagingDispatchTarget(rows []CloudDeploymentOption, step *releases.CloudStep, targetID, instanceID string) (*CloudDeploymentOption, error) {
	// A lost create reply may leave a pending row. Only the original rental on
	// the enrolled machine can be associated with that intent.
	beforeCreate := step.State == "intent" && step.DeploymentID == "" && step.OwnerOperationID == ""
	var found *CloudDeploymentOption
	for i := range rows {
		row := &rows[i]
		if row.DeploymentID != step.DeploymentID && row.instanceID != instanceID {
			continue
		}
		if found != nil || row.Environment != "staging" || row.ScenarioID != "web-console" || row.instanceID != instanceID || row.TargetID != targetID ||
			(!beforeCreate && row.DeploymentID != step.DeploymentID) {
			return nil, errUnsettledDispatch
		}
		found = row
	}
	if found == nil && !beforeCreate {
		return nil, errUnsettledDispatch
	}
	return found, nil
}

func settledStagingOperations(step *releases.CloudStep, row *CloudDeploymentOption, list *operationsv1.ListDeploymentOperationsResponse) bool {
	if list.SchemaVersion != "1" || list.DeploymentId != row.DeploymentID || row.DeploymentID == "" {
		return false
	}
	if len(list.Operations) == 0 {
		return (step.State == "intent" || step.State == "deployment_ready") &&
			step.OwnerOperationID == "" && row.Status == "pending" && row.LastDeployed == nil
	}
	if len(list.Operations) != 1 || step.State == "intent" {
		return false
	}
	return terminalStagingOperation(step, list.Operations[0])
}

func terminalStagingOperation(step *releases.CloudStep, op *operationsv1.OperationStanding) bool {
	if op.GetDeploymentId() != step.DeploymentID || op.GetRequestKey() != step.RequestKey || op.GetOperationId() == "" ||
		(step.OwnerOperationID != "" && op.GetOperationId() != step.OwnerOperationID) ||
		!op.GetTerminal() || len(op.GetUnknownEffects()) != 0 {
		return false
	}
	for _, receipt := range op.GetStepReceipts() {
		switch receipt.GetOutcome() {
		case "succeeded", "failed", "skipped", "unchanged":
		default:
			return false
		}
	}
	switch op.GetState() {
	case "succeeded", "failed", "failed_recovery", "cancelled":
		return true
	}
	return false
}
