package ownership

import (
	"context"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

func TestAccountAuthority(t *testing.T) {
	const read, write = "compute-manager:read", "compute-manager:write"
	for _, tc := range []struct {
		name                            string
		source                          identity.AuthSource
		scope                           string
		bound, agent, canRead, canWrite bool
	}{
		{"desktop", identity.SourcePersonalLocal, "", false, false, true, true},
		{"native read", identity.SourceScenarioAuthenticator, read, false, false, true, false},
		{"native write", identity.SourceScenarioAuthenticator, write, false, false, false, true},
		{"other scenario", identity.SourceScenarioAuthenticator, "system-monitor:read", false, false, false, false},
		{"unscoped", identity.SourceScenarioAuthenticator, "", false, false, false, false},
		{"bound", identity.SourceConsumerAccessToken, read, true, false, true, false},
		{"unbound", identity.SourceConsumerAccessToken, read, false, false, false, false},
		{"bound unrelated", identity.SourceCloudflareAccess, "system-monitor:write", true, false, false, false},
		{"agent provenance", identity.SourcePersonalLocal, "", false, true, false, false},
		{"synthetic", identity.SourceUIFailOpen, "*", false, false, false, false},
		{"unknown", identity.SourceUnknown, "*", true, false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := identity.Principal{Kind: identity.ActorHuman, Verified: true, Subject: "alice", Source: tc.source, Scopes: []string{tc.scope}, Realm: "shared"}
			if tc.bound {
				p.ProviderSubject = "provider-id"
				p.CanonicalSubject = "alice"
			}
			ctx := identity.WithPrincipal(context.Background(), p)
			if tc.agent {
				ctx = provenance.NewContext(ctx, provenance.Provenance{Actor: provenance.ActorAgent})
			}
			check := func(want bool, f func(context.Context) (string, error)) {
				t.Helper()
				owner, err := f(ctx)
				if want && (err != nil || owner != "alice") || !want && (connect.CodeOf(err) != connect.CodePermissionDenied || owner != "") {
					t.Fatalf("want authorized %v, got %q %v", want, owner, err)
				}
			}
			check(tc.canRead, Human)
			check(tc.canWrite, HumanWriter)
		})
	}
}
