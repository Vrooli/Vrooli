package library

import (
	"context"
	"crypto/sha256"

	"image-tools/internal/access"

	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
)

const (
	Resource        = "image-tools"
	ReadCapability  = access.Read
	WriteCapability = access.Write
	localOwnerKey   = access.LocalOwner
	OwnerKeySize    = sha256.Size
)

var (
	ErrUnauthenticated  = access.ErrUnauthenticated
	ErrPermissionDenied = access.ErrPermissionDenied
)

// OwnerKey is independent of the phone or browser used at home. On a shared
// installation the outer gate admits only verified identities, with no local
// fallback. Library calls require the human owner's capability as well.
func OwnerKey(ctx context.Context, capability string) (string, error) {
	p, ok := identity.PrincipalFromContext(ctx)
	if !access.Shared(ctx) && ((ok && p.Source == identity.SourceUIFailOpen) || localhttp.IsOwner(ctx) || localhttp.IsPersonalBrowser(ctx)) {
		return localOwnerKey, nil
	}
	return access.HumanOwner(ctx, capability)
}
