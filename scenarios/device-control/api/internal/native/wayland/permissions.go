package wayland

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/google/uuid"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// No login password or screen data. The desktop portal issues a revocable,
// single-use UUID after an interactive grant. Keep it in the local user's
// credential authority, out of Bridge, service files and shared diagnostics.
const portalIdentity credentialauthority.Identity = "vrooli/device-control"

type portalPermissions struct {
	compositor string
	ownerScope string
	open       func() (*credentialauthority.Authority, error)
}

func (p portalPermissions) field() string {
	field := fmt.Sprintf("wayland-restore-%s-%d", p.compositor, os.Getuid())
	if p.ownerScope != "" {
		// Keep account names and the public key out of credential paths.
		key := sha256.Sum256([]byte(p.ownerScope))
		field += fmt.Sprintf("-studio-%x", key[:16])
	}
	return field
}

func (p portalPermissions) Take() (string, error) {
	a, err := p.open()
	if err != nil {
		return "", err
	}
	field := p.field()
	version, err := a.ActiveReferenceVersion(portalIdentity, field)
	if errors.Is(err, credentialauthority.ErrUnconfigured) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	token, _, err := a.ReadActiveExpected(portalIdentity, field, version)
	if err != nil {
		return "", err
	}
	if err := a.DeleteExpected(portalIdentity, field, version); err != nil {
		return "", err
	}
	if err := uuid.Validate(token); err != nil {
		return "", err
	}
	return token, nil
}

func (p portalPermissions) Remember(value string) error {
	if err := uuid.Validate(value); err != nil {
		return err
	}
	a, err := p.open()
	if err != nil {
		return err
	}
	return a.Put(portalIdentity, p.field(), value)
}

// CompanionGrant belongs to the local login. Pinned, temporary companions
// keep their permission in memory only.
func CompanionGrant(compositor string, activeUser bool) *RestoreGrant {
	if !activeUser {
		return &RestoreGrant{}
	}
	return rememberedGrant(compositor, "", credentialauthority.Default)
}

func rememberedGrant(compositor, ownerScope string, open func() (*credentialauthority.Authority, error)) *RestoreGrant {
	if os.Getenv("VROOLI_DESKTOP_REMEMBER_SHARING") == "0" {
		return &RestoreGrant{}
	}
	return &RestoreGrant{Store: portalPermissions{compositor: compositor, ownerScope: ownerScope, open: open}}
}

// OwnerGrant isolates the local operator, Portal accounts and companion.
// The signer is a validated public key and the actor comes from a signed lease.
func OwnerGrant(compositor, signer, actor string, open func() (*credentialauthority.Authority, error)) *RestoreGrant {
	if signer == "" || actor == "" {
		return nil
	}
	return rememberedGrant(compositor, signer+"\x00"+actor, open)
}
