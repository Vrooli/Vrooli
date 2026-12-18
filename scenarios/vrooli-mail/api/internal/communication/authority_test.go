package communication

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

type draftGrantFixture struct {
	allowed bool
	err     error
}

func (g draftGrantFixture) CanDraft(context.Context, identity.Principal, string) (bool, error) {
	return g.allowed, g.err
}

func TestAuthorizeProposalRequiresCapabilityAndObjectGrant(t *testing.T) {
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"vrooli-mail:write"}}
	ctx := func(p identity.Principal) context.Context { return identity.WithPrincipal(context.Background(), p) }
	scope, err := AuthorizeProposal(ctx(p), "account-a", draftGrantFixture{allowed: true})
	if err != nil || scope != (ProposalScope{OwnerSubject: "owner", AccountID: "account-a"}) {
		t.Fatalf("valid grant: %+v %v", scope, err)
	}
	noScope := p
	noScope.Scopes = nil
	expired := p
	expired.ExpiresAt = time.Now().Add(-time.Minute)
	unverified := p
	unverified.Verified = false
	failOpen := p
	failOpen.Source = identity.SourceUIFailOpen
	agent := p
	agent.Kind = identity.ActorAgent
	agent.Subject = "agent"
	agent.Owner = "owner"
	if scope, err := AuthorizeProposal(ctx(agent), "account-a", draftGrantFixture{allowed: true}); err != nil || scope.OwnerSubject != "owner" {
		t.Fatalf("delegated agent: %+v %v", scope, err)
	}
	for name, test := range map[string]struct {
		p       identity.Principal
		account string
		grant   DraftGrants
	}{
		"no scope": {noScope, "account-a", draftGrantFixture{allowed: true}}, "expired": {expired, "account-a", draftGrantFixture{allowed: true}},
		"unverified": {unverified, "account-a", draftGrantFixture{allowed: true}}, "fail open": {failOpen, "account-a", draftGrantFixture{allowed: true}},
		"no object grant": {p, "account-a", draftGrantFixture{}}, "no provider": {p, "account-a", nil}, "invalid target": {p, "../*", draftGrantFixture{allowed: true}},
		"agent without object grant": {agent, "account-a", draftGrantFixture{}},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := AuthorizeProposal(ctx(test.p), test.account, test.grant); !errors.Is(err, ErrDeniedProposal) {
				t.Fatalf("expected denial, got %v", err)
			}
		})
	}
	failure := errors.New("grant store unavailable")
	if _, err := AuthorizeProposal(ctx(p), "account-a", draftGrantFixture{err: failure}); !errors.Is(err, failure) {
		t.Fatalf("store failure: %v", err)
	}
	if _, err := AuthorizeProposal(context.Background(), "account-a", draftGrantFixture{allowed: true}); !errors.Is(err, ErrDeniedProposal) {
		t.Fatalf("anonymous: %v", err)
	}
}
