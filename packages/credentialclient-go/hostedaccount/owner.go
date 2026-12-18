package hostedaccount

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/lpbsidentity"
)

// LocalOwner binds an independent local human to a product's workspace.
// A tunnel visitor requires an operator-managed mapping. The customer identity
// is established separately, only by approval at the account authority.
func LocalOwner(ctx context.Context, product, workspace string, authorize func(string) error) (string, error) {
	if workspace == "" || lpbsidentity.HostedClientName(product) == "" || authorize == nil {
		return "", ErrOwner
	}
	p, err := authn.RequireIndependentHuman(ctx)
	bound := p.Source == identity.SourceCloudflareAccess && p.CanonicalSubject != "" && p.CanonicalSubject == p.OwnerSubject()
	if err != nil || (!bound && p.Source != identity.SourceScenarioAuthenticator) || p.OwnerSubject() == "" || !time.Now().Before(p.ExpiresAt) {
		return "", ErrOwner
	}
	if _, err = authn.RequireCapability(ctx, product+":write"); err != nil {
		return "", ErrOwner
	}
	if err = authorize(p.OwnerSubject()); err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(p.OwnerSubject()))
	return hex.EncodeToString(digest[:]), nil
}
