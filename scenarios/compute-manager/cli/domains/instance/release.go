package instance

import (
	"context"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func (h *handlers) destroyCall(ctx cliapp.OperationContext) (*instancev1.DestroyInstanceResponse, error) {
	id, key := ctx.Positional("id"), strings.TrimSpace(ctx.Flag("idempotency-key"))
	if strings.TrimSpace(id) == "" || ctx.Flag("confirm-id") != id {
		return nil, fmt.Errorf("--confirm-id must match the instance id exactly")
	}
	if len(key) < 16 || len(key) > 128 {
		return nil, fmt.Errorf("--idempotency-key must contain 16-128 characters")
	}
	r, err := h.client.DestroyInstance(context.Background(), connect.NewRequest(&instancev1.DestroyInstanceRequest{Id: id, IdempotencyKey: key}))
	if err != nil {
		return nil, fmt.Errorf("check instance release-receipt with the original key before retrying: %w", err)
	}
	if r.Msg.GetReceipt().GetInstanceId() != id || r.Msg.GetReceipt().GetAction() != "release" {
		return nil, fmt.Errorf("release receipt does not match the confirmed target")
	}
	return r.Msg, verifyRelease(key, r.Msg.Receipt, r.Msg.Instance)
}

func (h *handlers) receiptCall(ctx cliapp.OperationContext) (*instancev1.GetDestroyReceiptResponse, error) {
	key := strings.TrimSpace(ctx.Positional("key"))
	if key == "" {
		return nil, fmt.Errorf("original release key required")
	}
	r, err := h.client.GetDestroyReceipt(context.Background(), connect.NewRequest(&instancev1.GetDestroyReceiptRequest{IdempotencyKey: key}))
	if err != nil {
		return nil, err
	}
	return r.Msg, verifyRelease(key, r.Msg.Receipt, r.Msg.Instance)
}

func verifyRelease(key string, r *instancev1.ReleaseReceipt, i *instancev1.Instance) error {
	switch r.GetAction() {
	case "release", "expire", "reconcile":
	default:
		return fmt.Errorf("unknown release operation")
	}
	if key == "" || r.GetIdempotencyKey() != key || r.InstanceId == "" || r.InstanceId != i.GetId() ||
		r.Owner == "" || r.Owner != i.GetTenant() || r.Provider == "" || r.Provider != i.GetProvider() || r.ProviderInstanceId != i.GetProviderInstanceId() {
		return fmt.Errorf("release receipt does not match the original key and instance identity")
	}
	return nil
}

func releaseStatus(r *instancev1.ReleaseReceipt, i *instancev1.Instance) []string {
	state := strings.ToLower(strings.TrimPrefix(r.State.String(), "RELEASE_STATE_"))
	lines := []string{fmt.Sprintf("Release %s · %s · %s · %s", r.IdempotencyKey, r.InstanceId, r.Provider, state)}
	if r.Reason != "" {
		lines = append(lines, r.Reason)
	}
	confirmed := r.State == instancev1.ReleaseState_RELEASE_STATE_RELEASED && i.State == instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	if r.Provider == "adopted-vps" || r.Provider == "operator-owned" {
		effect := "Disconnection unconfirmed."
		if confirmed {
			effect = "Connection removed."
		}
		return append(lines, effect+" The external host remains in place and charges may continue with its provider.")
	}
	if confirmed {
		return append(lines, "Provider instance released. Check the reservation and provider statement for final charges.")
	}
	return append(lines, "Provider release unconfirmed, charges may continue. Check the original receipt and provider inventory before retrying.")
}

func (h *handlers) destroyReport(_ cliapp.OperationContext, r *instancev1.DestroyInstanceResponse) cliapp.MutationReport {
	return cliapp.MutationReport{Result: releaseStatus(r.Receipt, r.Instance)}
}
func (h *handlers) receiptReport(_ cliapp.OperationContext, r *instancev1.GetDestroyReceiptResponse) cliapp.OperationalReport {
	return cliapp.OperationalReport{Status: releaseStatus(r.Receipt, r.Instance)}
}
