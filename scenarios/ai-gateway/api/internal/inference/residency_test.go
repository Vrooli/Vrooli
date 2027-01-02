package inference

import (
	"context"
	inferencev1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/inference"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/ai-gateway/v1/shared"
	"strings"
	"testing"
	"time"
)

func TestDecisionLeaseMustMatchCallerPinnedRoleModelAndDigest(t *testing.T) {
	w := newBakeoff(t, "decide.local.accurate")
	lease := gatewayResidencyLease{
		Owner: "device-control", ResourceRole: "decide.local.accurate", Model: "m-decide.local.accurate",
		Digest: strings.Repeat("d", 64), ExpiresAt: time.Now().Add(time.Minute),
	}
	w.repository.leases["opaque"] = lease
	request := DecisionRequest{Role: bakeoffRole, PinResourceRole: lease.ResourceRole, ResidencyLeaseID: "opaque"}
	if err := w.repository.validateDecisionLease("device-control", request, lease.ResourceRole, lease.Model, lease.Digest); err != nil {
		t.Fatalf("valid lease refused: %v", err)
	}
	cases := []struct {
		name, owner, pin, model, digest string
		expires                         time.Time
		released                        bool
	}{
		{name: "other caller", owner: "other", pin: lease.ResourceRole, model: lease.Model, digest: lease.Digest, expires: lease.ExpiresAt},
		{name: "other role", owner: lease.Owner, pin: "decide.local.fast", model: lease.Model, digest: lease.Digest, expires: lease.ExpiresAt},
		{name: "other model", owner: lease.Owner, pin: lease.ResourceRole, model: "different", digest: lease.Digest, expires: lease.ExpiresAt},
		{name: "other digest", owner: lease.Owner, pin: lease.ResourceRole, model: lease.Model, digest: strings.Repeat("a", 64), expires: lease.ExpiresAt},
		{name: "expired", owner: lease.Owner, pin: lease.ResourceRole, model: lease.Model, digest: lease.Digest, expires: time.Now().Add(-time.Second)},
		{name: "released", owner: lease.Owner, pin: lease.ResourceRole, model: lease.Model, digest: lease.Digest, expires: lease.ExpiresAt, released: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w.repository.leases["opaque"] = gatewayResidencyLease{Owner: tc.owner, ResourceRole: lease.ResourceRole, Model: lease.Model, Digest: lease.Digest, ExpiresAt: tc.expires, Released: tc.released}
			err := w.repository.validateDecisionLease("device-control", DecisionRequest{Role: bakeoffRole, PinResourceRole: tc.pin, ResidencyLeaseID: "opaque"}, tc.pin, tc.model, tc.digest)
			if err == nil {
				t.Fatal("invalid lease accepted")
			}
		})
	}
}

func TestDecideCarriesValidatedLeaseOnPinnedLocalDispatch(t *testing.T) {
	w := newBakeoff(t, "decide.local.accurate")
	lease := gatewayResidencyLease{Owner: "device-control", ResourceRole: "decide.local.accurate", Model: "m-decide.local.accurate", Digest: strings.Repeat("d", 64), ExpiresAt: time.Now().Add(time.Minute)}
	w.repository.leases["opaque"] = lease
	response := w.service.Decide(WithResidencyOwner(context.Background(), "device-control"), DecisionRequest{
		Role: bakeoffRole, State: "choose a safe action", Questions: []*inferencev1.DecisionQuestion{choice("kind", "correction", "approval", "question"), noul("stop")},
		PrivacyProvenance: "residency_test.synthetic_local_state", Profile: sharedv1.Profile_PROFILE_LOCAL_ONLY, PinResourceRole: lease.ResourceRole, ResidencyLeaseID: "opaque",
	})
	if response.GetError() != nil {
		t.Fatalf("decision error = %+v", response.GetError())
	}
	found := false
	for _, command := range w.runner.Commands {
		joined := command.String()
		if strings.Contains(joined, "decide-batch") && strings.Contains(joined, "--residency-lease-id opaque") && strings.Contains(joined, "--residency-lease-owner device-control") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no pinned owner dispatch carried lease: %+v", w.runner.Commands)
	}
}
