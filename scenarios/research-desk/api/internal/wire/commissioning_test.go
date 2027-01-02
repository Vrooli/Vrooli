package wire

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// commissioningContext builds a verified agent principal holding the given grant.
func commissioningContext(subject string, grant *identity.OperationGrant) context.Context {
	ctx := provenance.NewContext(context.Background(), provenance.Provenance{
		Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified, RunID: subject,
	})
	return identity.WithPrincipal(ctx, identity.Principal{
		Kind: identity.ActorAgent, Subject: subject, Verified: true, Scopes: []string{"research-desk:write"}, Grant: grant,
	})
}

func TestExactCommissionGrantWorksWhileWholeCommissioningIsOff(t *testing.T) {
	restore := wholeCommissioningEnabled
	defer func() { wholeCommissioningEnabled = restore }()
	wholeCommissioningEnabled = func() bool { return false }

	exact := &identity.OperationGrant{
		ID: "exact-grant", Approver: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Operations: []string{"research.launch"}, Targets: []string{"research-desk:commission/audio-tools"},
	}
	ctx := commissioningContext("run-exact", exact)
	p, grant, err := admitCommissionOperation(ctx, "audio-tools")
	if err != nil || grant == nil || grant.ID != "exact-grant" || p.Subject != "run-exact" {
		t.Fatalf("exact admit = principal %v grant %v err %v", p, grant, err)
	}
}

func TestWholeCommissioningGrantIsPausedUntilThePolicyEnablesIt(t *testing.T) {
	restore := wholeCommissioningEnabled
	defer func() { wholeCommissioningEnabled = restore }()

	whole := &identity.OperationGrant{
		ID: "whole-grant", Approver: "operator", ExpiresAt: time.Now().Add(time.Hour),
		Operations: []string{"research.commission"}, Targets: []string{"research-desk:commission/*"},
	}
	ctx := commissioningContext("run-whole", whole)

	// Off: the whole grant covers the launch, but the Desk refuses with the
	// distinct paused cause, not a missing-grant refusal.
	wholeCommissioningEnabled = func() bool { return false }
	_, _, err := admitCommissionOperation(ctx, "audio-tools")
	if FailureOf(err) != CommissioningDisabled {
		t.Fatalf("paused cause = %q (%v)", FailureOf(err), err)
	}
	if !strings.Contains(err.Error(), "off by the operator") {
		t.Fatalf("paused refusal must explain itself: %v", err)
	}

	// On: the same grant is honoured.
	wholeCommissioningEnabled = func() bool { return true }
	_, grant, err := admitCommissionOperation(ctx, "audio-tools")
	if err != nil || grant == nil || grant.ID != "whole-grant" {
		t.Fatalf("enabled admit = grant %v err %v", grant, err)
	}
}

func TestWholeCommissioningWithoutAGrantKeepsTheExactRefusal(t *testing.T) {
	restore := wholeCommissioningEnabled
	defer func() { wholeCommissioningEnabled = restore }()
	wholeCommissioningEnabled = func() bool { return true }

	// No grant at all: the caller is told the exact-commission request, not
	// the whole-commission one, because that is the narrower thing it needs.
	ctx := commissioningContext("run-bare", nil)
	_, _, err := admitCommissionOperation(ctx, "audio-tools")
	if FailureOf(err) != GrantRequired {
		t.Fatalf("cause = %q (%v)", FailureOf(err), err)
	}
	if got := provenance.FromContext(ctx).RunID; got != "run-bare" {
		t.Fatalf("context lost the run: %q", got)
	}
}
