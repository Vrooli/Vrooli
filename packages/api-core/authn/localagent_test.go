package authn

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// verifiedAgentContext builds the context a middleware-verified but undelegated
// local agent run sees at a relying-party boundary.
func verifiedAgentContext(grant *identity.OperationGrant) context.Context {
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{
		Kind: identity.ActorAgent, Subject: "run-id", Verified: true,
		Source: identity.SourceAgentProvenance, Grant: grant,
		ExpiresAt: time.Now().Add(time.Hour),
	})
	return provenance.NewContext(ctx, provenance.Provenance{
		Actor: provenance.ActorAgent, VerificationStatus: provenance.VerificationVerified,
		RunID: "run-id", Scopes: []string{},
	})
}

func TestLocalAgentBaselineAdmitsOrdinaryAgentByDefault(t *testing.T) {
	if !LocalAgentBaseline(verifiedAgentContext(nil)) {
		t.Fatal("an undelegated verified local agent must be the local-agent baseline")
	}
}

func TestLocalAgentBaselineExcludesDelegatedAgents(t *testing.T) {
	grant := &identity.OperationGrant{ID: "g", Approver: "owner", Operations: []string{"deployment.manage"}, Targets: []string{"scenario-to-cloud:*"}, ExpiresAt: time.Now().Add(time.Hour)}
	if LocalAgentBaseline(verifiedAgentContext(grant)) {
		t.Fatal("a delegated agent keeps its grant and is not a baseline agent")
	}
}

func TestLocalAgentBaselineExcludesNonAgents(t *testing.T) {
	human := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true})
	if LocalAgentBaseline(human) {
		t.Fatal("a human principal is not a local agent")
	}
	service := identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorService, Subject: "svc", Verified: true})
	if LocalAgentBaseline(service) {
		t.Fatal("a service principal is not a local agent")
	}
	// A principal without a verified provenance agent is not baseline even when
	// it is presented as an agent principal.
	if LocalAgentBaseline(identity.WithPrincipal(context.Background(), identity.Principal{Kind: identity.ActorAgent, Subject: "run-id", Verified: true})) {
		t.Fatal("an agent without a verified provenance claim is not baseline")
	}
	if LocalAgentBaseline(context.Background()) {
		t.Fatal("an unauthenticated request is not a local agent")
	}
}
