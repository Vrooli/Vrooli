package deployments

import (
	"context"
	"testing"

	"deployment-manager/releases"
	ops "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations"
)

func TestStagingDispatchRequiresConclusiveOwnerRead(t *testing.T) {
	step := &releases.CloudStep{DeploymentID: "d", OwnerOperationID: "o", RequestKey: "dm-cloud:first", State: "operation_admitted"}
	row := &CloudDeploymentOption{DeploymentID: "d", Status: "deployed"}
	for _, tc := range []struct {
		name   string
		change func(*ops.OperationStanding)
		want   bool
	}{
		{"complete", func(o *ops.OperationStanding) {}, true},
		{"no identity", func(o *ops.OperationStanding) { o.OperationId = "" }, false},
		{"other owner", func(o *ops.OperationStanding) { o.OperationId = "another" }, false},
		{"other request", func(o *ops.OperationStanding) { o.RequestKey = "new" }, false},
		{"other deployment", func(o *ops.OperationStanding) { o.DeploymentId = "new" }, false},
		{"in progress", func(o *ops.OperationStanding) { o.Terminal = false }, false},
		{"unknown action", func(o *ops.OperationStanding) { o.UnknownEffects = []*ops.UnknownEffect{{Step: "dns"}} }, false},
		{"unknown result", func(o *ops.OperationStanding) { o.StepReceipts = []*ops.StepReceipt{{Step: "dns", Outcome: "unknown"}} }, false},
		{"waiting", func(o *ops.OperationStanding) { o.State = "waiting_input" }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			standing := &ops.OperationStanding{OperationId: "o", RequestKey: step.RequestKey, DeploymentId: "d", State: "succeeded", Terminal: true, StepReceipts: []*ops.StepReceipt{{Step: "dns", Outcome: "succeeded"}}}
			tc.change(standing)
			list := &ops.ListDeploymentOperationsResponse{SchemaVersion: "1", DeploymentId: "d", Operations: []*ops.OperationStanding{standing}}
			if settledStagingOperations(step, row, list) != tc.want {
				t.Fatal("incorrect settlement")
			}
			list.Operations = append(list.Operations, standing)
			if settledStagingOperations(step, row, list) {
				t.Fatal("duplicate owner")
			}
		})
	}
	list := &ops.ListDeploymentOperationsResponse{SchemaVersion: "1", DeploymentId: "d"}
	if settledStagingOperations(step, row, list) {
		t.Fatal("known owner disappeared")
	}
	row.Status = "pending"
	step.State, step.OwnerOperationID = "deployment_ready", ""
	if !settledStagingOperations(step, row, list) {
		t.Fatal("failed admission cannot settle")
	}
	list.DeploymentId = ""
	if settledStagingOperations(step, row, list) {
		t.Fatal("missing deployment identity")
	}
}

func TestStagingDispatchUnacknowledgedCreate(t *testing.T) {
	row := CloudDeploymentOption{ScenarioID: "web-console", DeploymentID: "d", TargetID: "machine:1", Status: "pending", Environment: "staging", instanceID: "rental"}
	step := &releases.CloudStep{State: "intent"}
	for _, test := range []struct {
		name string
		rows []CloudDeploymentOption
		want bool
	}{
		{"no create", nil, true}, {"reply lost", []CloudDeploymentOption{row}, true}, {"duplicate", []CloudDeploymentOption{row, row}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := stagingDispatchTarget(test.rows, step, "machine:1", "rental")
			if (err == nil) != test.want || (test.want && len(test.rows) == 1 && got == nil) {
				t.Fatalf("matched %v, %v", got, err)
			}
		})
	}
	step.State, step.DeploymentID = "deployment_ready", "d"
	if _, err := stagingDispatchTarget(nil, step, row.TargetID, row.instanceID); err == nil {
		t.Fatal("missing deployment")
	}
	if _, err := stagingDispatchTarget([]CloudDeploymentOption{row}, step, row.TargetID, "different"); err == nil {
		t.Fatal("wrong server")
	}
	if _, err := stagingDispatchTarget([]CloudDeploymentOption{row}, step, "machine:2", row.instanceID); err == nil {
		t.Fatal("wrong machine")
	}
}

func TestLostCreateReceiptMatchesPendingRentalOnly(t *testing.T) {
	row := CloudDeploymentOption{ScenarioID: "web-console", DeploymentID: "d", TargetID: "machine:1", Status: "pending", Environment: "staging", instanceID: "rental"}
	reader := &cloudDeploymentReaderFake{items: []CloudDeploymentOption{row}}
	inventory := CloudInventory{Reader: reader, StagingOrders: func(context.Context) (releases.StagingOrders, error) {
		return releases.StagingOrders{LatestID: "op", LatestRetired: true, Unbound: map[string]releases.RetiredServer{
			"rental": {OperationID: "op", TargetID: "machine:1", InstanceID: "rental"},
		}}, nil
	}}
	check := func(want int) {
		t.Helper()
		options, err := inventory.ListScenarioDeployments(t.Context(), "web-console")
		if err != nil || len(options) != want {
			t.Fatalf("options=%+v, err=%v", options, err)
		}
	}
	check(0)
	reader.items[0].instanceID = "reused"
	check(1)
	reader.items[0] = row
	reader.items[0].Status = "deployed"
	check(1)
}
