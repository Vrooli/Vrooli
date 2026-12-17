package computemanager

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"

	"github.com/vrooli/vrooli/scenarios/compute-manager/workloads"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"google.golang.org/protobuf/proto"

	"scenario-to-cloud/identity"
	"scenario-to-cloud/reach/bridge"
)

type CapacityReader interface {
	ReviewCapacity(context.Context, string) (workloads.CapacityReview, error)
}

// ReviewCapacity resolves the operator's rental and receipt through Compute
// Manager and checks current trust through the same Bridge reader used for
// deployments. It never contacts a host or a provider, or starts enrollment.
func (c *Client) ReviewCapacity(ctx context.Context, id string) (workloads.CapacityReview, error) {
	manager, err := c.inventoryService(ctx)
	if err != nil {
		return workloads.CapacityReview{}, err
	}
	res, err := manager.GetInstance(ctx, connect.NewRequest(&v1.GetInstanceRequest{Id: id}))
	if err != nil {
		return workloads.CapacityReview{}, err
	}
	i := res.Msg.GetInstance()
	if i == nil || i.Id != id || strings.TrimSpace(i.Tenant) == "" || strings.TrimSpace(i.ProviderInstanceId) == "" {
		return workloads.CapacityReview{}, errors.New("unbound compute instance")
	}
	if release := res.Msg.GetReleaseReceipt(); release != nil && release.State != v1.ReleaseState_RELEASE_STATE_REFUSED {
		return reviewRental(nil, nil, nil, time.Now().UTC()), nil
	}
	var receipt *v1.SpendReceipt
	if key := strings.TrimSpace(i.SpendIdempotencyKey); key != "" && i.State == v1.InstanceState_INSTANCE_STATE_RUNNING {
		read, err := manager.GetSpendReceipt(ctx, connect.NewRequest(&v1.GetSpendReceiptRequest{IdempotencyKey: key}))
		if err != nil {
			return workloads.CapacityReview{}, err
		}
		receipt = read.Msg.GetReceipt()
	}
	candidate := reviewRental(i, receipt, nil, time.Now().UTC())
	if candidate.State != "enrollment_required" || i.BridgeMachineId == "" || strings.TrimSpace(i.BridgeMachineId) != i.BridgeMachineId {
		return candidate, nil
	}
	blocked := func(next string) (workloads.CapacityReview, error) {
		return workloads.CapacityReview{Workload: candidate.Workload, State: "enrollment_required", NextAction: next}, nil
	}
	if c.Bindings == nil {
		return blocked("Configure the Scenario to Cloud Bridge owner and verify the selected machine.")
	}
	binding, err := c.Bindings.ReadBinding(ctx, i.BridgeMachineId)
	if err != nil || !bound(i, &binding) {
		return blocked("Verify the rental address, current enrollment, host key and online status in Bridge.")
	}
	// Release, reassignment or drain can occur while checking Bridge.
	// Require an unchanged rental immediately before handing out settings.
	latest, err := manager.GetInstance(ctx, connect.NewRequest(&v1.GetInstanceRequest{Id: id}))
	if err != nil {
		return workloads.CapacityReview{}, err
	}
	release := latest.Msg.GetReleaseReceipt()
	if !proto.Equal(i, latest.Msg.GetInstance()) || (release != nil && release.State != v1.ReleaseState_RELEASE_STATE_REFUSED) {
		return reviewRental(nil, nil, nil, time.Now().UTC()), nil
	}
	return reviewRental(i, receipt, &binding, time.Now().UTC()), nil
}

func bound(i *v1.Instance, b *bridge.BindingSnapshot) bool {
	return b != nil && b.Active && b.Ready && b.EnrollmentGeneration > 0 && strings.TrimSpace(b.CurrentNodeID) != "" && b.SSHHostKey != "" && i.Address != "" && b.ExclusiveIP == i.Address
}

func reviewRental(i *v1.Instance, r *v1.SpendReceipt, b *bridge.BindingSnapshot, now time.Time) workloads.CapacityReview {
	w := workloads.Verification()
	reply := workloads.CapacityReview{Workload: w}
	result := func(state, next string) workloads.CapacityReview {
		reply.State, reply.NextAction = state, next
		return reply
	}
	if i == nil || i.State != v1.InstanceState_INSTANCE_STATE_RUNNING || i.DestroyedAt != nil {
		return result("unavailable", "Select a running instance in Compute Manager.")
	}
	if !workloads.EligibleOffer(i.Provider, i.Size) || (i.Region != "nbg1" && i.Region != "fsn1") || i.Image != w.Image {
		return result("unsupported_target", "Review a CX23 running Ubuntu 24.04 in nbg1 or fsn1. Other targets have not been qualified for this pilot.")
	}
	if i.ExpiresAt == nil || !i.ExpiresAt.IsValid() || i.CreatedAt == nil || !i.CreatedAt.IsValid() || i.CreatedAt.AsTime().After(now) || !i.ExpiresAt.AsTime().After(i.CreatedAt.AsTime()) || i.ExpiresAt.AsTime().Sub(i.CreatedAt.AsTime()) > time.Duration(w.LeaseSeconds)*time.Second {
		return result("unbounded", "Review a lease with a verified start and deadline of at most one hour.")
	}
	deadline := i.ExpiresAt.AsTime().UTC()
	admitBefore := deadline.Add(-time.Duration(w.DrainSeconds) * time.Second)
	reply.LeaseEndsAt, reply.AdmitBefore = deadline, admitBefore
	if !now.Before(admitBefore) {
		return result("draining", "Stop accepting jobs. The original lease is ending or expired.")
	}
	if !approvedRental(i, r, now) {
		return result("unverified_spend", "Check the original spend receipt in Compute Manager.")
	}
	if i.BridgeMachineId == "" || strings.TrimSpace(i.BridgeMachineId) != i.BridgeMachineId || !bound(i, b) {
		return result("enrollment_required", "Complete Bridge enrollment in Compute Manager.")
	}
	// Pin the immutable spend receipt and the exact current enrollment.
	// A new node, generation, trust key or allocation requires fresh review.
	// Keep the provider, enrollment and tenant identifiers private.
	target := identity.TargetRef{MachineID: i.BridgeMachineId}
	facts, err := json.Marshal([]any{"website-verification/v1", i.Id, i.Tenant, i.CreatedAt.AsTime().UTC(), i.BridgeMachineId, b.CurrentNodeID, b.EnrollmentGeneration, b.ExclusiveIP, b.SSHHostKey, r})
	if err != nil {
		return result("unavailable", "Review the rental and enrollment records.")
	}
	return workloads.ReviewedCapacity(verification.Digest([]byte(target.Key())), verification.Digest(facts), now, deadline)
}

func approvedRental(i *v1.Instance, r *v1.SpendReceipt, now time.Time) bool {
	if i == nil || r == nil || r.IdempotencyKey == "" || r.IdempotencyKey != i.SpendIdempotencyKey ||
		r.InstanceId == "" || r.InstanceId != i.ProviderInstanceId || r.Provider != i.Provider ||
		r.Region != i.Region || r.Size != i.Size || r.OfferId != i.Size || !r.Ipv4 {
		return false
	}
	if r.AdmissionDecision != "approved" || r.RequestState != "fulfilled" || r.QuoteState != "approved" ||
		r.Term != "monthly" || r.SourceUrl != "https://api.hetzner.cloud/v1/pricing" || strings.TrimSpace(r.SourceVersion) == "" ||
		!r.ObservedAt.IsValid() || !r.ExpiresAt.IsValid() || !r.CreatedAt.IsValid() {
		return false
	}
	// Existing leases retain their reviewed price. Its observation had to be
	// current at admission, not throughout the subsequent billed interval.
	observed, expires, admission := r.ObservedAt.AsTime(), r.ExpiresAt.AsTime(), r.CreatedAt.AsTime()
	if admission.After(now) || admission.Before(observed) || !admission.Before(expires) || expires.Sub(observed) > 5*time.Minute {
		return false
	}
	return r.CapCurrency == r.Currency && len(r.Currency) == 3 && r.CapTaxBasis == r.TaxBasis && r.TaxBasis == "pre-tax" &&
		r.ServerMinorPerMonth > 0 && r.Ipv4MinorPerMonth >= 0 && r.TotalMinorPerMonth > 0 &&
		r.TotalMinorPerMonth <= r.CapMonthlyMinor && r.TotalMinorPerMonth-r.ServerMinorPerMonth == r.Ipv4MinorPerMonth
}
