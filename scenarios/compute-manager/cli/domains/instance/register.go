package instance

import (
	"context"
	"fmt"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func Register(core *cliapp.ScenarioApp, manifest []byte) (cliapp.SubcommandGroup, error) {
	h := newHandlers(core)
	return cliapp.LoadFromManifestPrimitives(manifest, "instance", map[string]cliapp.PrimitiveHandler{
		"InstanceService.DestroyInstance":   cliapp.ProtoMutation(h.destroyCall, h.destroyReport),
		"InstanceService.GetSpendReceipt":   cliapp.ProtoOperational(h.spendCall, h.spendReport),
		"InstanceService.GetDestroyReceipt": cliapp.ProtoOperational(h.receiptCall, h.receiptReport),
		"InstanceService.GetInstance":       cliapp.ProtoOperational(h.getCall, h.getReport),
		"InstanceService.ListInstances":     cliapp.ProtoList(h.listCall, h.listReport),
		"InstanceService.RequestInstance":   cliapp.ProtoMutation(h.requestCall, h.requestReport),
	})
}

func (h *handlers) getCall(ctx cliapp.OperationContext) (*instancev1.GetInstanceResponse, error) {
	r, e := h.client.GetInstance(context.Background(), connect.NewRequest(&instancev1.GetInstanceRequest{Id: ctx.Positional("id")}))
	if e != nil {
		return nil, e
	}
	if r.Msg.GetInstance().GetId() != ctx.Positional("id") {
		return nil, fmt.Errorf("instance identity mismatch")
	}
	if receipt := r.Msg.ReleaseReceipt; receipt != nil {
		if err := verifyRelease(receipt.IdempotencyKey, receipt, r.Msg.Instance); err != nil {
			return nil, err
		}
	}
	return r.Msg, nil
}
func (h *handlers) getReport(_ cliapp.OperationContext, r *instancev1.GetInstanceResponse) cliapp.OperationalReport {
	item := r.GetInstance()
	report := cliapp.OperationalReport{Status: []string{formatInstance(item)}}
	if receipt := r.GetReleaseReceipt(); receipt != nil {
		report.Status = append(report.Status, releaseStatus(receipt, item)...)
		return report
	}
	switch item.GetState() {
	case instancev1.InstanceState_INSTANCE_STATE_UNKNOWN:
		report.NextSteps = []string{"Check the original release receipt before taking further action. It may still charge."}
	case instancev1.InstanceState_INSTANCE_STATE_RUNNING:
		if item.GetBridgeMachineId() == "" {
			report.NextSteps = []string{"It has not joined yet, and it may already charge. Check it again before ordering another."}
		}
	}
	return report
}
func (h *handlers) listCall(ctx cliapp.OperationContext) (*instancev1.ListInstancesResponse, error) {
	r, e := h.client.ListInstances(context.Background(), connect.NewRequest(&instancev1.ListInstancesRequest{}))
	if e != nil {
		return nil, e
	}
	return r.Msg, nil
}
func (h *handlers) listReport(_ cliapp.OperationContext, r *instancev1.ListInstancesResponse) cliapp.ListReport {
	results := make([]string, 0, len(r.Instances))
	for _, i := range r.Instances {
		results = append(results, formatInstance(i))
	}
	return cliapp.ListReport{Summary: []string{fmt.Sprintf("%d compute instance(s).", len(results))}, ResultsHeading: "Instances", Results: results}
}
