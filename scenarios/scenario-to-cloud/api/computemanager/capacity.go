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

// ReviewCapacity resolves the operator's rental through Compute Manager, which
// lets none run that did not pass its own checks on money, and checks current trust through the same Bridge reader used for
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
		return reviewRental(nil, nil, time.Now().UTC()), nil
	}
	candidate := reviewRental(i, nil, time.Now().UTC())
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
	// Time passing is not a change.
	if now := latest.Msg.GetInstance(); now != nil {
		now.RemainingSeconds = i.RemainingSeconds
	}
	if !proto.Equal(i, latest.Msg.GetInstance()) || (release != nil && release.State != v1.ReleaseState_RELEASE_STATE_REFUSED) {
		return reviewRental(nil, nil, time.Now().UTC()), nil
	}
	return reviewRental(i, &binding, time.Now().UTC()), nil
}

func bound(i *v1.Instance, b *bridge.BindingSnapshot) bool {
	return b != nil && b.Active && b.Ready && b.EnrollmentGeneration > 0 && strings.TrimSpace(b.CurrentNodeID) != "" && b.SSHHostKey != "" && i.Address != "" && b.ExclusiveIP == i.Address
}

func reviewRental(i *v1.Instance, b *bridge.BindingSnapshot, now time.Time) workloads.CapacityReview {
	w := workloads.Verification()
	reply := workloads.CapacityReview{Workload: w}
	result := func(state, next string) workloads.CapacityReview {
		reply.State, reply.NextAction = state, next
		return reply
	}
	if i == nil || i.State != v1.InstanceState_INSTANCE_STATE_RUNNING || i.DestroyedAt != nil {
		return result("unavailable", "Select a running instance in Compute Manager.")
	}
	if !workloads.Fits(w, i.Cores, i.MemoryBytes, i.Image) {
		return result("unsupported_target", "Choose a computer with Ubuntu 24.04, at least 2 cores and 3 GB of memory.")
	}
	deadline := i.ExpiresAt.AsTime().UTC()
	if !i.ExpiresAt.IsValid() || !i.CreatedAt.IsValid() || i.CreatedAt.AsTime().After(now) || deadline.Sub(now) > time.Duration(w.LeaseSeconds)*time.Second {
		return result("unbounded", "Choose a computer that ends within an hour, or make this one end sooner.")
	}
	admitBefore := deadline.Add(-time.Duration(w.DrainSeconds) * time.Second)
	reply.LeaseEndsAt, reply.AdmitBefore = deadline, admitBefore
	if !now.Before(admitBefore) {
		return result("draining", "Stop accepting jobs. The original lease is ending or expired.")
	}
	if i.BridgeMachineId == "" || strings.TrimSpace(i.BridgeMachineId) != i.BridgeMachineId || !bound(i, b) {
		return result("enrollment_required", "Complete Bridge enrollment in Compute Manager.")
	}
	// Pin this rental and the exact current enrollment.
	// A new node, generation, trust key or allocation requires fresh review.
	// Keep the provider, enrollment and tenant identifiers private.
	target := identity.TargetRef{MachineID: i.BridgeMachineId}
	facts, err := json.Marshal([]any{"website-verification/v1", i.Id, i.Tenant, i.CreatedAt.AsTime().UTC(), i.SpendIdempotencyKey, i.ProviderInstanceId, i.BridgeMachineId, b.CurrentNodeID, b.EnrollmentGeneration, b.ExclusiveIP, b.SSHHostKey})
	if err != nil {
		return result("unavailable", "Review the rental and enrollment records.")
	}
	return workloads.ReviewedCapacity(verification.Digest([]byte(target.Key())), verification.Digest(facts), now, deadline)
}

// VerifiedBridgeTarget rechecks both owners before persisting the transport
// binding. The Bridge adapter revalidates the enrollment for every effect.
func (c *Client) VerifiedBridgeTarget(ctx context.Context, ref InstanceReference) (identity.TargetRef, error) {
	if c.Bindings == nil || ref.BridgeMachineID == "" || ref.State != v1.InstanceState_INSTANCE_STATE_RUNNING || ref.ProviderInstanceID == "" || !ref.ExpiresAt.After(time.Now()) {
		return identity.TargetRef{}, errors.New("running leased server and Bridge owner required")
	}
	current, err := c.Bindings.ReadBinding(ctx, ref.BridgeMachineID)
	if err != nil || !bound(&v1.Instance{Address: ref.Address}, &current) {
		return identity.TargetRef{}, errors.New("Bridge could not verify this server, host key and enrollment")
	}
	if err := c.recheckBridgeServer(ctx, ref); err != nil {
		return identity.TargetRef{}, err
	}
	target, err := ref.TargetRef()
	if err != nil {
		return identity.TargetRef{}, err
	}
	target.NodeID = current.CurrentNodeID
	target.EnrollmentGeneration = current.EnrollmentGeneration
	return target, nil
}

func (c *Client) recheckBridgeServer(ctx context.Context, ref InstanceReference) error {
	latest, err := c.readInstance(ctx, ref.ManagerInstanceID)
	if err != nil {
		return err
	}
	if release := latest.GetReleaseReceipt(); release != nil && release.State != v1.ReleaseState_RELEASE_STATE_REFUSED {
		return errors.New("server release is underway")
	}
	updated, err := referenceFromProto(latest.GetInstance())
	if err != nil || updated != ref || !updated.ExpiresAt.After(time.Now()) {
		return errors.New("server changed during Bridge enrollment verification")
	}
	return nil
}
