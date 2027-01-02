package account

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	supportv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/support"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
)

type testAccounts struct{ Accounts }

func (testAccounts) Standing(context.Context) monetization.Standing {
	return monetization.Standing{SignedIn: true, Email: "owner@example.test"}
}
func (testAccounts) Start(context.Context, bool) (monetization.SignInAttempt, error) {
	return monetization.SignInAttempt{ID: "private-attempt", Code: "sample", ExpiresAt: time.Now().Add(time.Minute)}, nil
}

func TestAccountDetailsStayWithThePersonManagingTheSignIn(t *testing.T) {
	h := &connectHandler{accounts: testAccounts{}}
	owner := identity.WithPrincipal(t.Context(), identity.Principal{Kind: identity.ActorHuman, Verified: true, Source: identity.SourceScenarioAuthenticator, Subject: "owner", Scopes: []string{authz.MutationCapability}})
	for _, c := range []struct {
		ctx   context.Context
		email string
	}{{t.Context(), ""}, {owner, "owner@example.test"}} {
		got, err := h.GetAccount(c.ctx, nil)
		if err != nil || !got.Msg.GetSignedIn() || got.Msg.GetEmail() != c.email || got.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("account: %+v, %v", got, err)
		}
	}
	attempt, err := h.StartSignIn(owner, connect.NewRequest(&supportv1.StartSignInRequest{}))
	if err != nil || attempt.Msg.GetCode() != "sample" || attempt.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("attempt: %+v, %v", attempt, err)
	}
}

func TestNoSafeStoreNeverStartsASignIn(t *testing.T) {
	h := &connectHandler{}
	if _, err := h.StartSignIn(t.Context(), connect.NewRequest(&supportv1.StartSignInRequest{})); connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("missing safe store: %v", err)
	}
}
