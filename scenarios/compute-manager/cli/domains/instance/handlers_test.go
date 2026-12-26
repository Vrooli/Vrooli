package instance

import (
	"strings"
	"testing"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestRentalStatus(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	item := &instancev1.Instance{Id: "vm-7", Provider: "hetzner", State: instancev1.InstanceState_INSTANCE_STATE_RUNNING}
	check := func(want string) {
		t.Helper()
		got := describeInstance(item, now)
		if !strings.Contains(got, want) {
			t.Errorf("got %q, want %q", got, want)
		}
	}
	check("expiry unavailable")
	item.ExpiresAt = timestamppb.New(now.Add(time.Hour))
	check("expires 2026-12-14T11:00:00Z")
	item.ExpiresAt = timestamppb.New(now)
	check("expiry passed 2026-12-14T10:00:00Z, charges may continue")
	item.State = instancev1.InstanceState_INSTANCE_STATE_UNKNOWN
	check("release unconfirmed, charges may continue")
	item.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	item.DestroyedAt = timestamppb.New(now)
	check("destroyed 2026-12-14T10:00:00Z · check settlement separately")
}

func TestReleaseBindingAndSettlement(t *testing.T) {
	item := &instancev1.Instance{Id: "vm", Provider: "hetzner", ProviderInstanceId: "p1", Tenant: "owner", State: instancev1.InstanceState_INSTANCE_STATE_DESTROYED}
	receipt := &instancev1.ReleaseReceipt{InstanceId: "vm", Provider: "hetzner", ProviderInstanceId: "p1", Owner: "owner", Action: "release", IdempotencyKey: "original", State: instancev1.ReleaseState_RELEASE_STATE_RELEASED}
	if err := verifyRelease("original", receipt, item); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(releaseStatus(receipt, item), " "), "final charges") {
		t.Fatal("provider release must distinguish settlement")
	}
	if verifyRelease("wrong", receipt, item) == nil {
		t.Fatal("accepted different key")
	}
	item.ProviderInstanceId = "p2"
	if verifyRelease("original", receipt, item) == nil {
		t.Fatal("accepted rebound instance")
	}
}
