package operator

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

// [REQ:CHANMGR-P0-028] Linked services may see operator data only when
// the human session stands on its own, including on proxied requests.
func TestVerifiedRejectsExpiredFallbackAndAgentContexts(t *testing.T) {
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "operator", Verified: true, Source: identity.SourceScenarioAuthenticator}
	require.False(t, Verified(t.Context()))
	human := identity.WithPrincipal(t.Context(), principal)
	require.True(t, Verified(human))
	require.False(t, Verified(provenance.NewContext(human, provenance.Provenance{Actor: provenance.ActorAgent})))
	principal.ExpiresAt = time.Unix(1, 0)
	require.False(t, Verified(identity.WithPrincipal(t.Context(), principal)))
	principal.ExpiresAt = time.Time{}
	principal.Source = identity.SourceUIFailOpen
	require.False(t, Verified(identity.WithPrincipal(t.Context(), principal)))
}
