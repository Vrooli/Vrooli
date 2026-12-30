// Package access owns the remote owner boundary for Nooch's single kitchen.
//
// Local requests from this computer keep the existing anonymous single-person
// experience, including local agents and Test Genie's local test routing. A
// request forwarded from elsewhere (including through the UI proxy) is remote:
// it cannot inherit local anonymous access, local session proof, or dev/test
// routing. Full kitchen access requires the verified installation owner; a
// Cloudflare Access owner must also carry the exact nutrition-planner:write
// capability. The same single kitchen is served to the owner: Nooch has no
// per-user or shared-write partition.
package access

import (
	"errors"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

const (
	// Resource is the scenario's identity and scope namespace.
	Resource = "nutrition-planner"
	// WriteCapability is the exact capability a Cloudflare Access owner binding
	// must grant for the kitchen. A read-only or watcher scope is not enough.
	WriteCapability = "nutrition-planner:write"
)

var (
	errSignIn = errors.New("Sign in as the installation owner to use this kitchen.")
	errOwner  = errors.New("Only the owner of this installation can use this kitchen.")
	errOrigin = errors.New("Open Nooch directly to use this kitchen.")
)

// AuthConfig builds the deployment's existing authentication chain. Packaged
// personal_local installs keep only their local session provider; tunnel and
// hosted deployments accept the installation's owner sign-in and managed
// Cloudflare Access identity.
func AuthConfig(getenv func(string) string) (authn.Config, error) {
	cfg, err := authn.WithDesktopSessionFromEnvironment(getenv)
	if err != nil {
		return authn.Config{}, err
	}
	return cfg.WithOwnerSignIn(Resource), nil
}

// Boundary protects the single kitchen. Health stays available to probes;
// local requests keep their existing anonymous use; remote requests must carry
// a verified installation owner.
func Boundary(next http.Handler) http.Handler {
	refuse := connect.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL != nil && publicPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		if !apihttp.SameOriginOrNonBrowser(r) {
			_ = refuse.Write(w, r, connect.NewError(connect.CodePermissionDenied, errOrigin))
			return
		}
		if code, err := kitchenAccess(r); err != nil {
			_ = refuse.Write(w, r, connect.NewError(code, err))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func publicPath(path string) bool {
	return path == "/health" || path == "/api/v1/health"
}

func kitchenAccess(r *http.Request) (connect.Code, error) {
	ctx := r.Context()
	local := authn.FromThisComputer(r)
	claim := provenance.FromContext(ctx)
	if claim.VerificationStatus == provenance.VerificationInvalid || claim.VerificationStatus == provenance.VerificationUnavailable {
		return connect.CodeUnauthenticated, errSignIn
	}
	if claim.IsAgent() {
		if !local || !claim.IsVerifiedAgent() {
			return connect.CodeUnauthenticated, errSignIn
		}
		if _, err := authn.RequireCapability(ctx, WriteCapability); err != nil {
			return connect.CodePermissionDenied, errOwner
		}
		return 0, nil
	}
	// An explicit credential must stand on its own even at the local UI.
	// A missing credential on the trusted machine keeps offline use available.
	principal, _ := identity.PrincipalFromContext(ctx)
	if local && !principal.IsVerified() && !authn.HasExplicitCredentials(r) {
		return 0, nil
	}
	p, err := authn.RequireIndependentHuman(ctx)
	if err != nil || !p.IsHuman() || !p.Verified || (!p.ExpiresAt.IsZero() && !time.Now().Before(p.ExpiresAt)) {
		return connect.CodeUnauthenticated, errSignIn
	}
	// A local session proves the person at this computer, never a forwarded
	// caller that reaches the API through a local proxy.
	if !local && p.Source == identity.SourcePersonalLocal {
		return connect.CodeUnauthenticated, errSignIn
	}
	if !authn.ProvenOwner(p, WriteCapability) {
		return connect.CodePermissionDenied, errOwner
	}
	return 0, nil
}
