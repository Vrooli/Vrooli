// Package operator resolves the human Studio and workbench owner. Agent
// Manager and service gateways use their own narrower admissions.
package operator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/workspaceipc"
)

// Resolve once per process, as Web Console does. A local operator can
// always open Studio. A locked or malformed external workspace stays
// separate, as does a standalone desktop bundle.
var localOwner = sync.OnceValue(resolveLocalOwner)

func resolveLocalOwner() string {
	if workspaceipc.PrivateEnabled() && os.Getenv("VROOLI_DESKTOP_MODE") != "true" {
		if owner, err := workspaceipc.PersonalOwner(); err == nil && owner != "" {
			return key(owner)
		}
	}
	return key("device-control:local-owner")
}

// Authorize derives the same owner partition as the Web Console gateway.
// Neither identity nor a session grant may be selected by the caller.
func Authorize(r *http.Request) (string, bool) {
	return authorize(r, r.Method == http.MethodGet || r.Method == http.MethodHead)
}

// AuthorizeRead applies the same owner admission as Authorize for a read-only
// procedure carried over POST, such as a Connect RPC. The procedure's declared
// effect determines the required capability, never its HTTP method alone.
func AuthorizeRead(r *http.Request) (string, bool) {
	return authorize(r, true)
}

func authorize(r *http.Request, read bool) (string, bool) {
	ctx := r.Context()
	if r.URL.IsAbs() || delegated(r) {
		return "", false
	}
	// Accept the local operator only after Open or a verified owner
	// transport. A desktop request has already changed from an approved
	// window origin to the private socket's synthetic HTTP authority.
	if Local(ctx) {
		return localOwner(), true
	}
	status, _ := identity.StatusFromContext(ctx)
	if failedIdentity(status) || !sameOrigin(r) {
		return "", false
	}
	if principal, ok := identity.PrincipalFromContext(ctx); ok {
		if _, err := authn.RequireIndependentHuman(ctx); err != nil ||
			principal.OwnerSubject() == "" || (!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) {
			return "", false
		}
		required := "device-control:read"
		if !read {
			required = "device-control:write"
		}
		if _, err := authn.RequireCapability(ctx, required); err != nil {
			return "", false
		}
		// Ambient account cookies need positive browser-origin evidence.
		if r.Header.Get("Sec-Fetch-Site") == "" && !offered(r, "Origin", "Authorization", "X-Vrooli-Local-Session") && offered(r, "Cookie", "Cf-Access-Jwt-Assertion") {
			return "", false
		}
		return key(principal.OwnerSubject()), true
	}
	// TCP loopback and browser metadata are not proof of OS ownership.
	return "", false
}

func key(subject string) string {
	digest := sha256.Sum256([]byte(subject))
	return hex.EncodeToString(digest[:])
}

// SubjectKey returns the stable operator partition for a verified human
// subject. Web Console and Device Control use the same derivation.
func SubjectKey(subject string) string {
	if subject == "" {
		return ""
	}
	return key(subject)
}

func offered(r *http.Request, headers ...string) bool {
	for _, name := range headers {
		if len(r.Header.Values(name)) != 0 {
			return true
		}
	}
	return false
}

// LocalOwner returns the local operator partition only when the request
// context already carries verified local-operator proof. It does not authorize
// an arbitrary request and must not be called with an unverified context.
func LocalOwner(ctx context.Context) (string, bool) {
	if !Local(ctx) {
		return "", false
	}
	return localOwner(), true
}

// IsLocalOwner identifies the local operator partition of an existing grant.
// It does not authorize a request or stand in for the grant itself.
func IsLocalOwner(owner string) bool { return owner == localOwner() }
