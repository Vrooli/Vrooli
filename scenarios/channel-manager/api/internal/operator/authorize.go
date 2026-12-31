// Package operator protects calls that use another scenario’s private listener.
package operator

import (
	"context"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"
)

// Verified requires a local owner or a verified, independent human.
func Verified(ctx context.Context) bool {
	if provenance.FromContext(ctx).IsAgent() {
		return false
	}
	if localhttp.IsOwner(ctx) {
		return true
	}
	p, err := authn.RequireIndependentHuman(ctx)
	return err == nil && p.IsHuman() && p.Source != identity.SourceUIFailOpen && (p.ExpiresAt.IsZero() || time.Now().Before(p.ExpiresAt))
}
