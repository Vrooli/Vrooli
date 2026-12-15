package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/localhttp"
)

const (
	Resource        = "image-tools"
	ReadCapability  = "image-tools:read"
	WriteCapability = "image-tools:write"
	localOwnerKey   = "personal-local-owner"
	OwnerKeySize    = sha256.Size
)

var (
	ErrUnauthenticated  = errors.New("open Image Tools through a verified human session")
	ErrPermissionDenied = errors.New("this identity cannot access the photo library")
)

// OwnerKey derives the storage partition from shared identity evidence. The
// caller never supplies an owner identifier. The private local ingress maps
// the OS owner and its restricted browser lease to one installation owner.
func OwnerKey(ctx context.Context, capability string) (string, error) {
	if localhttp.IsOwner(ctx) || localhttp.IsPersonalBrowser(ctx) {
		return localOwnerKey, nil
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil {
		return "", ErrUnauthenticated
	}
	if _, err := authn.RequireCapability(ctx, capability); err != nil {
		return "", ErrPermissionDenied
	}
	identityKey := strings.TrimSpace(p.CanonicalSubject)
	if identityKey == "" {
		subject := p.ProviderSubject
		if subject == "" {
			subject = p.Subject
		}
		source, issuer := strings.TrimSpace(string(p.Source)), strings.TrimSpace(p.Issuer)
		if source == "" || issuer == "" || strings.TrimSpace(subject) == "" {
			return "", ErrUnauthenticated
		}
		identityKey = source + "\x00" + issuer + "\x00" + strings.TrimSpace(subject)
	} else {
		identityKey = "canonical\x00" + identityKey
	}
	if identityKey == "" {
		return "", ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(identityKey))
	return hex.EncodeToString(digest[:]), nil
}
