package deployments

import (
	"context"
	"strings"

	"deployment-manager/releases"
)

// Keep the owner's history visible, but apply one exact retirement rule on
// both the first read and the re-read before saving a destination revision.
type CloudInventory struct {
	Reader        CloudDeploymentReader
	StagingOrders func(context.Context) (releases.StagingOrders, error)
}

type CloudDeploymentList struct {
	StagingOrderRetired bool                    `json:"staging_order_retired,omitempty"`
	ScenarioID          string                  `json:"scenario_id"`
	Deployments         []CloudDeploymentOption `json:"deployments"`
	StagingOrderID      string                  `json:"staging_order_id,omitempty"`
}

func (c CloudInventory) Load(ctx context.Context, scenario string) (CloudDeploymentList, error) {
	rows, err := c.Reader.ListScenarioDeployments(ctx, scenario)
	if err != nil {
		return CloudDeploymentList{}, err
	}
	list := CloudDeploymentList{ScenarioID: scenario, Deployments: make([]CloudDeploymentOption, 0, len(rows))}
	var orders releases.StagingOrders
	if scenario == "web-console" && c.StagingOrders != nil {
		orders, err = c.StagingOrders(ctx)
		if err != nil {
			return CloudDeploymentList{}, err
		}
		list.StagingOrderID = orders.LatestID
		list.StagingOrderRetired = orders.LatestRetired
	}
	for _, row := range rows {
		row.RetiredByOperationID = ""
		retired, ok := orders.Retired[row.DeploymentID]
		if !ok && row.Status == "pending" && row.LastDeployed == nil {
			retired, ok = orders.Unbound[row.instanceID]
		}
		if ok && row.ScenarioID == scenario && strings.EqualFold(row.Environment, "staging") && retired.Matches(row.TargetID) &&
			(row.instanceID == "" || row.instanceID == retired.InstanceID) {
			row.RetiredByOperationID = retired.OperationID
		}
		list.Deployments = append(list.Deployments, row)
	}
	return list, nil
}

func (c CloudInventory) ListScenarioDeployments(ctx context.Context, scenario string) ([]CloudDeploymentOption, error) {
	list, err := c.Load(ctx, scenario)
	if err != nil {
		return nil, err
	}
	current := list.Deployments[:0]
	for _, row := range list.Deployments {
		if row.RetiredByOperationID == "" {
			current = append(current, row)
		}
	}
	return current, nil
}
