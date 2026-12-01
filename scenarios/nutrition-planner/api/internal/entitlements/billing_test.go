package entitlements

import (
	"context"
	"errors"
	"testing"
)

func TestBillingEntryPointRequiresVerifiedProviderEvents(t *testing.T) {
	ctx := context.Background()
	if got := ErrBillingUnavailable.Error(); got != "billing provider is not configured" {
		t.Fatalf("billing-unavailable message=%q", got)
	}
	if got := ErrUnverifiedBillingEvent.Error(); got != "billing event must be verified before application" {
		t.Fatalf("unverified-event message=%q", got)
	}
	if _, err := (DisabledBilling{}).VerifyAndNormalize(ctx, []byte(`{"id":"event"}`)); !errors.Is(err, ErrBillingUnavailable) {
		t.Fatalf("disabled billing provider error=%v", err)
	}
	db := entitlementDB(t)
	defer db.Close()
	repo := NewSQLiteRepository(db)
	for _, event := range []BillingEvent{
		{WorkspaceID: "home", Event: Event{ID: "plan-1", Version: 1}, Verified: false},
		{Event: Event{ID: "plan-1", Version: 1}, Verified: true},
		{WorkspaceID: "home", Verified: true},
	} {
		if _, err := ApplyVerifiedEvent(ctx, repo, event); !errors.Is(err, ErrUnverifiedBillingEvent) {
			t.Errorf("invalid provider event %+v error=%v", event, err)
		}
	}
	verified := BillingEvent{ID: "provider-event", WorkspaceID: "home", Event: Event{ID: "plan-1", Version: 1, OptionalCompute: false, MonthlyLimit: 25}, Verified: true}
	state, err := ApplyVerifiedEvent(ctx, repo, verified)
	if err != nil || state.Version != 1 || state.OptionalCompute || state.MonthlyLimit != 25 {
		t.Fatalf("verified entitlement state=%+v err=%v", state, err)
	}
	replayed, err := ApplyVerifiedEvent(ctx, repo, verified)
	if err != nil || replayed.Version != state.Version || replayed.MonthlyLimit != state.MonthlyLimit {
		t.Fatalf("verified provider replay changed entitlement state: %+v err=%v", replayed, err)
	}
}
