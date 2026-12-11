package accounts

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
)

type objectGrants map[string]bool

func (g objectGrants) CanRead(_ context.Context, p identity.Principal, id string) (bool, error) {
	return g[string(p.Kind)+":"+p.Subject+":"+id], nil
}

func TestVerifiedAuthorityRequiresCapabilityAndObjectGrant(t *testing.T) {
	now := time.Now()
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Verified: true, Source: identity.SourceScenarioAuthenticator, Scopes: []string{readCapability}, ExpiresAt: now.Add(time.Hour)}
	grants := objectGrants{"human:owner:a": true, "agent:run:a": true}
	resolver := VerifiedAuthority{Grants: grants}
	if _, err := resolver.Resolve(context.Background(), http.Header{"X-Account-Id": []string{"a"}}); err == nil {
		t.Fatal("header created authority")
	}
	ctx := identity.WithPrincipal(context.Background(), human)
	policy, err := resolver.Resolve(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := policy.CanReadAccount(ctx, "a"); err != nil || !ok {
		t.Fatalf("granted: %v %v", ok, err)
	}
	if ok, err := policy.CanReadAccount(ctx, "b"); err != nil || ok {
		t.Fatalf("ungranted: %v %v", ok, err)
	}
	delete(grants, "human:owner:a")
	if ok, _ := policy.CanReadAccount(ctx, "a"); ok {
		t.Fatal("revocation not observed")
	}
	expired := human
	expired.ExpiresAt = now.Add(-time.Second)
	if _, err := resolver.Resolve(identity.WithPrincipal(context.Background(), expired), nil); err == nil {
		t.Fatal("expired identity accepted")
	}
	agent := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true, Source: identity.SourceAgentProvenance, Scopes: []string{readCapability}, ExpiresAt: now.Add(time.Hour)}
	agentCtx := identity.WithPrincipal(context.Background(), agent)
	agentPolicy, err := resolver.Resolve(agentCtx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := agentPolicy.CanReadAccount(agentCtx, "a"); err != nil || !ok {
		t.Fatalf("agent with account grant: %v %v", ok, err)
	}
	if ok, _ := agentPolicy.CanReadAccount(agentCtx, "b"); ok {
		t.Fatal("account grant crossed account")
	}
}
