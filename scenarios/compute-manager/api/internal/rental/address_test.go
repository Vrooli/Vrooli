package rental

import (
	"context"
	"strings"
	"testing"
	"time"

	"compute-manager/internal/provider"
)

// lateAddress is a provider that answers a create before it knows the address,
// as a cloud can, and only tells it on a later read. The address is what the
// join needs, so the engine must read it back and keep trying until it arrives.
type lateAddress struct {
	*provider.Fake
	reads int
}

func (p *lateAddress) Create(ctx context.Context, spec provider.Spec) (provider.Instance, error) {
	got, err := p.Fake.Create(ctx, spec)
	got.Address = ""
	return got, err
}

func (p *lateAddress) Describe(ctx context.Context, id string) (provider.Instance, error) {
	p.reads++
	got, err := p.Fake.Describe(ctx, id)
	if p.reads > 1 {
		got.Address = "198.51.100.9"
	} else {
		got.Address = ""
	}
	return got, err
}

// A restricted cloud can answer a create before its server has an address. The
// address must be captured soon after, because the join knocks at it.
func TestARentalFindsItsAddressWhenTheProviderIsLate(t *testing.T) { // [REQ:COMPUTEM-P0-JOIN]
	w := newWorld(t)
	late := &lateAddress{Fake: w.fake}
	w.Providers = provider.NewRegistry(late)

	id := w.rent(smallOffer, 6)
	r := w.want(id, On)
	if r.Address != "" {
		t.Fatalf("address %q right after create, want empty", r.Address)
	}
	if r.MachineID != "" {
		t.Fatalf("machine %q joined before there was an address to reach", r.MachineID)
	}

	// The first look is due at retryEvery, not at the much later seenEvery, and
	// once the address is known the join completes.
	w.pass(2 * time.Minute)
	r = w.want(id, On)
	if r.Address != "198.51.100.9" {
		t.Fatalf("address %q, want the one the provider gave on its next read", r.Address)
	}
	if r.MachineID == "" {
		t.Fatalf("the computer did not join Bridge after its address arrived")
	}
}

// A rented computer has to carry Bridge's first-boot script and, so the provider
// can make it reachable at boot, Bridge's onboarding key too.
func TestARentedComputerGetsTheFirstBootScript(t *testing.T) { // [REQ:COMPUTEM-P0-JOIN]
	w := newWorld(t)
	w.rent(smallOffer, 6)
	if len(w.fake.Specs) == 0 {
		t.Fatal("nothing was created")
	}
	spec := w.fake.Specs[len(w.fake.Specs)-1]
	if !strings.Contains(spec.UserData, "#!/bin/sh") {
		t.Fatalf("create spec carried user data %q, want Bridge's first-boot script", spec.UserData)
	}
	if !strings.HasPrefix(spec.SSHAuthorizedKey, "ssh-ed25519 ") {
		t.Fatalf("create spec carried onboarding key %q, want Bridge's public key", spec.SSHAuthorizedKey)
	}
}
