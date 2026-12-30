package authn

import (
	"context"
	"errors"
	"testing"

	"github.com/vrooli/api-core/identity"
)

// The posture when a dependency is unavailable is one declared, queryable
// statement, not an emergent property of which layer ran first.
func TestFailModeTableDeclaresOnePosturePerClass(t *testing.T) {
	table := FailModeTable()
	for class, want := range map[string]string{
		string(ClassPublicRoute):            string(OutcomePublicOnly),
		string(ClassPassiveAttribution):     string(OutcomeLabelAndContinue),
		string(ClassProtectedOperation):     string(OutcomeCannotDecide),
		string(ClassBrightLine):             string(OutcomeOperatorDecision),
		string(ClassUIAvailabilityFallback): string(OutcomeAvailabilityFallback),
	} {
		if got := table[class]; got != want {
			t.Fatalf("fail-mode %q = %q, want %q", class, got, want)
		}
	}
	if UnavailableOutcomeFor(DecisionClass("not_a_class")) != OutcomeCannotDecide {
		t.Fatal("an unclassified request must fail closed (CannotDecide)")
	}
}

// The UI availability fallback is the one declared place a synthetic principal
// may be minted; its switch reads the same table.
func TestAvailabilityFallbackIsDeclaredNotInferred(t *testing.T) {
	if !AvailabilityFallbackPermitted() {
		t.Fatal("the declared posture permits the UI availability fallback")
	}
	if UnavailableOutcomeFor(ClassUIAvailabilityFallback) != OutcomeAvailabilityFallback {
		t.Fatal("the UI fallback must read its outcome from the one table")
	}
}

// A protected operation whose identity dependency is unavailable is refused with
// a typed CannotDecide that also satisfies the historical capability denial, so
// callers that only check "refused" keep refusing while callers that want the
// reason can distinguish an outage from a denial.
func TestProtectedOperationCannotBeDecidedWhenIdentityUnavailable(t *testing.T) {
	ctx := identity.WithStatus(context.Background(), identity.Status{FailureClass: identity.FailureUnavailable})
	_, _, err := AdmitOperation(ctx, "demo:read", "demo.op", "demo:*")
	if !errors.Is(err, ErrCannotDecide) {
		t.Fatalf("unavailable identity = %v, want ErrCannotDecide", err)
	}
	if !errors.Is(err, ErrCapability) {
		t.Fatalf("unavailable identity must still satisfy ErrCapability, got %v", err)
	}
}

// A signed-out request (no credential offered) is a denial, not an outage: the
// reason stays the capability refusal and is not reported as CannotDecide.
func TestProtectedOperationIsCapabilityRefusalWhenIdentityMissing(t *testing.T) {
	ctx := identity.WithStatus(context.Background(), identity.Status{FailureClass: identity.FailureMissing})
	_, _, err := AdmitOperation(ctx, "demo:read", "demo.op", "demo:*")
	if !errors.Is(err, ErrCapability) {
		t.Fatalf("missing identity = %v, want ErrCapability", err)
	}
	if errors.Is(err, ErrCannotDecide) {
		t.Fatalf("missing identity must not read as an outage, got %v", err)
	}
}
