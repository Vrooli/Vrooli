package ownership

import (
	"context"
	"testing"

	"github.com/vrooli/api-core/identity"
)

func TestWhoMaySeeTheProviderAccounts(t *testing.T) {
	for source, want := range map[identity.AuthSource]bool{
		identity.SourcePersonalLocal: true, identity.SourceCloudflareAccess: true,
		identity.SourceScenarioAuthenticator: false, identity.SourceConsumerAccessToken: false, identity.SourceUIFailOpen: false,
	} {
		p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "alice", CanonicalSubject: "alice", ProviderSubject: "id", Source: source, Scopes: []string{"compute-manager:read"}, Realm: "shared"}
		if err := admitted(identity.WithPrincipal(context.Background(), p)); (err == nil) != want {
			t.Errorf("%s: %v", source, err)
		}
	}
	if err := admitted(signedIn("owner", "pwd")); err != nil {
		t.Errorf("the owner's sign-in: %v", err)
	}
	if admitted(context.Background()) == nil {
		t.Error("nobody at all was let in")
	}
}
