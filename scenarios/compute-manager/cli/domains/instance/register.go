package instance

import (
	"context"
	"fmt"
	"strconv"
	"strings"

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
		"InstanceService.ListFleetRentals":  cliapp.ProtoList(h.fleetCall, h.fleetReport),
		"InstanceService.ListInstances":     cliapp.ProtoList(h.listCall, h.listReport),
		"InstanceService.PreviewInstance":   cliapp.ProtoOperational(h.previewCall, h.previewReport),
		"InstanceService.RequestInstance":   cliapp.ProtoMutation(h.requestCall, h.requestReport),
		"InstanceService.AdoptInstance":     cliapp.ProtoMutation(h.adoptCall, h.adoptReport),
	})
}

func (h *handlers) adoptCall(ctx cliapp.OperationContext) (*instancev1.AdoptInstanceResponse, error) {
	cost, err := strconv.ParseInt(strings.TrimSpace(ctx.Flag("monthly-cost-minor")), 10, 64)
	if err != nil || cost < 0 {
		return nil, fmt.Errorf("--monthly-cost-minor must be a non-negative integer")
	}
	r, e := h.client.AdoptInstance(context.Background(), connect.NewRequest(&instancev1.AdoptInstanceRequest{
		Host: strings.TrimSpace(ctx.Flag("host")), User: strings.TrimSpace(ctx.Flag("user")),
		IdempotencyKey: strings.TrimSpace(ctx.Flag("idempotency-key")), DisplayName: strings.TrimSpace(ctx.Flag("display-name")),
		MonthlyCostMinor: cost, Currency: strings.TrimSpace(ctx.Flag("currency")), TaxBasis: strings.TrimSpace(ctx.Flag("tax-basis")),
	}))
	if e != nil {
		return nil, e
	}
	return r.Msg, nil
}

func (h *handlers) adoptReport(_ cliapp.OperationContext, r *instancev1.AdoptInstanceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: []string{fmt.Sprintf("Operator-owned instance %s · adoption %s", r.Instance.Id, r.Instance.AdoptionState)}}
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
	if item.GetProvider() == "operator-owned" || item.GetProvider() == "adopted-vps" {
		report.NextSteps = []string{"Check the external host with its owner. Removing its connection leaves the host in place."}
	} else if item.GetState() == instancev1.InstanceState_INSTANCE_STATE_UNKNOWN {
		report.NextSteps = []string{"Check the original release receipt and provider inventory before taking further action."}
	} else if item.GetState() == instancev1.InstanceState_INSTANCE_STATE_DESTROYED {
		report.NextSteps = []string{"Check the reservation and provider statement for final charges."}
	} else if item.GetState() == instancev1.InstanceState_INSTANCE_STATE_RUNNING && (item.GetProvider() == "hetzner" || item.GetProvider() == "digitalocean") {
		if item.GetBridgeMachineId() == "" {
			report.NextSteps = []string{"No Bridge machine ID yet. Billing may already be active. Check this instance again before ordering another, or review release if you no longer need it."}
		} else {
			report.NextSteps = []string{"Bridge machine registered. Check Fleet for a live connection before sending work."}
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
