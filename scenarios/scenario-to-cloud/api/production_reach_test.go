package main

import (
	"context"
	"testing"

	"scenario-to-cloud/identity"
	"scenario-to-cloud/reach"
)

type recordingReach struct {
	calls int
}

func (r *recordingReach) Exec(_ context.Context, target identity.TargetRef, cmd reach.Command) (reach.Result, error) {
	r.calls++
	return reach.Result{ExitCode: 0, Transport: target.Transport}, nil
}

func (r *recordingReach) Deliver(context.Context, identity.TargetRef, reach.Delivery) (reach.DeliveryReceipt, error) {
	return reach.DeliveryReceipt{}, nil
}

func (r *recordingReach) Negotiate(context.Context, identity.TargetRef) (reach.Capabilities, error) {
	return reach.Capabilities{}, nil
}

func TestProductionReachRoutesExplicitSSHTransportThroughSSHAdapter(t *testing.T) {
	ssh := &recordingReach{}
	router := newProductionTargetReach(nil, ssh)
	if router.SSH == nil {
		t.Fatal("production reach must install the explicit SSH adapter")
	}
	target := identity.TargetRef{Transport: identity.TransportSSH, Locator: identity.TargetLocator{Host: "host.example"}}
	if _, err := router.Exec(context.Background(), target, reach.Command{Verb: "cloud-target release list", RequiredScope: "vrooli:read"}); err != nil {
		t.Fatalf("explicit SSH target: %v", err)
	}
	if ssh.calls != 1 {
		t.Fatalf("SSH adapter calls = %d, want 1", ssh.calls)
	}
}

func TestProductionReachRefusesUnconfiguredOrUnboundTransports(t *testing.T) {
	router := newProductionTargetReach(nil, &recordingReach{})
	bridge := identity.TargetRef{Transport: identity.TransportBridge, NodeID: "node-1"}
	if _, err := router.Exec(context.Background(), bridge, reach.Command{Verb: "cloud-target release list", RequiredScope: "vrooli:read"}); !reach.IsKind(err, reach.KindUnavailable) {
		t.Fatalf("unconfigured bridge error = %v, want reach_unavailable", err)
	}
	unbound := identity.TargetRef{Locator: identity.TargetLocator{Host: "host.example"}}
	if _, err := router.Exec(context.Background(), unbound, reach.Command{Verb: "cloud-target release list", RequiredScope: "vrooli:read"}); !reach.IsKind(err, reach.KindUnavailable) {
		t.Fatalf("unbound target error = %v, want reach_unavailable", err)
	}
	noSSH := newProductionTargetReach(nil, nil)
	sshTarget := identity.TargetRef{Transport: identity.TransportSSH, Locator: identity.TargetLocator{Host: "host.example"}}
	if _, err := noSSH.Exec(context.Background(), sshTarget, reach.Command{Verb: "cloud-target release list", RequiredScope: "vrooli:read"}); !reach.IsKind(err, reach.KindUnavailable) {
		t.Fatalf("missing SSH adapter error = %v, want reach_unavailable", err)
	}
}
