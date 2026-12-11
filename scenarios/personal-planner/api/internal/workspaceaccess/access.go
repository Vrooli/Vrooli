// Package workspaceaccess selects a private Planner workspace before a request
// can reach any domain repository.
package workspaceaccess

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/provenance"

	"personal-planner/internal/httpx"
)

const (
	Resource          = "personal-planner"
	TestLeaseHeader   = "X-Vrooli-Test-Lease-ID"
	WorkspaceHeader   = "X-Personal-Planner-Workspace"
	TestSubject       = "personal-planner:test-fixtures"
	LocalOwnerSubject = "personal-planner:local-owner"
)

var ErrUnauthenticated = errors.New("open Planner from an authorized Vrooli session")
var ErrPermissionDenied = errors.New("this identity cannot open a private workspace")

type testWorkspaceKey struct{}
type personalWorkspaceKey struct{}

// OwnerKey is an opaque stable partition identifier. Only shared verifier
// evidence or a pinned synthetic test workspace can establish this identity.
func OwnerKey(ctx context.Context) (string, error) {
	if lease, ok := ctx.Value(testWorkspaceKey{}).(string); ok {
		return PartitionKey("test-lease", "", lease), nil
	}
	if key, ok := ctx.Value(personalWorkspaceKey{}).(string); ok {
		return key, nil
	}
	status, _ := identity.StatusFromContext(ctx)
	if status.FailureClass != "" {
		return "", ErrUnauthenticated
	}
	p, ok := identity.PrincipalFromContext(ctx)
	if !ok || !p.IsVerified() {
		return "", ErrUnauthenticated
	}
	if _, err := authn.RequireIndependentHuman(ctx); err != nil {
		return "", ErrPermissionDenied
	}
	if p.Source != identity.SourceScenarioAuthenticator && p.Source != identity.SourceCloudflareAccess && p.Source != identity.SourcePersonalLocal {
		return "", ErrPermissionDenied
	}
	if p.Source == identity.SourcePersonalLocal && !localhttp.IsOwner(ctx) && !localhttp.IsPersonalBrowser(ctx) {
		return "", ErrPermissionDenied
	}
	if p.CanonicalSubject != "" {
		return PartitionKey("bound", "", p.CanonicalSubject), nil
	}
	return PartitionKey(string(p.Source), p.Issuer, p.Subject), nil
}

// LocalWorkspace adopts the existing OS-owner ingress, including its bounded
// private browser role. The kernel-marked request context is the proof.
func LocalWorkspace(bindings []authn.OwnerBinding, next http.Handler) http.Handler {
	p := localOwner(bindings)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if localhttp.IsOwner(ctx) || localhttp.IsPersonalBrowser(ctx) {
			ctx = identity.WithStatus(identity.WithPrincipal(ctx, p), identity.Status{State: identity.StateVerified, Authenticated: true, Source: p.Source, Principal: p})
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func localOwner(bindings []authn.OwnerBinding) identity.Principal {
	p := identity.Principal{Kind: identity.ActorHuman, Subject: LocalOwnerSubject, Source: identity.SourcePersonalLocal, Verified: true}
	for _, binding := range bindings {
		if binding.Source == p.Source && binding.Subject == p.Subject {
			p.Subject, p.CanonicalSubject = binding.CanonicalSubject, binding.CanonicalSubject
			break
		}
	}
	return p
}

// PartitionKey encodes the same owner reference for runtime routing and offline
// adoption. A provider subject cannot collide with an explicitly bound owner.
func PartitionKey(source, issuer, subject string) string {
	digest := sha256.Sum256([]byte(source + "\x00" + issuer + "\x00" + subject))
	return hex.EncodeToString(digest[:])
}

// RequestKey verifies the caller as well as the browser's workspace pin.
func RequestKey(ctx context.Context, headers http.Header) (string, error) {
	key, err := OwnerKey(ctx)
	if err != nil {
		return "", err
	}
	if offered := headers.Values(WorkspaceHeader); len(offered) > 0 && (len(offered) != 1 || offered[0] != key) {
		return "", ErrWorkspaceChanged
	}
	return key, nil
}

var ErrWorkspaceChanged = errors.New("your Vrooli workspace changed")

func parsePartitionKey(key string) ([sha256.Size]byte, bool) {
	var digest [sha256.Size]byte
	if len(key) != hex.EncodedLen(len(digest)) {
		return digest, false
	}
	_, err := hex.Decode(digest[:], []byte(key))
	return digest, err == nil && hex.EncodeToString(digest[:]) == key
}

// BrowserBoundary requires same-origin browser requests. The OS-backed
// browser bridge already verifies its separate origin before forwarding.
func BrowserBoundary(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if localhttp.IsPersonalBrowser(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		site := r.Header.Get("Sec-Fetch-Site")
		if (site != "" && site != "same-origin" && site != "none") ||
			(len(r.Header.Values("Origin")) > 0 && !apihttp.MatchesWebSocketOrigin(r)) {
			refuse(w, r, connect.CodePermissionDenied, errors.New("open Personal Planner to use its private workspace"))
			return
		}
		// A cross-origin application relay strips Origin and Fetch Metadata.
		// An ambient Access assertion on that shared origin does not isolate
		// Planner from a sibling app. A direct browser or explicit API proof
		// retains its normal authority.
		ctx := r.Context()
		p, _ := identity.PrincipalFromContext(ctx)
		ambientSession := p.Source == identity.SourceScenarioAuthenticator || p.Source == identity.SourceCloudflareAccess
		if ambientSession && site == "" && r.Header.Get("Origin") == "" && r.Header.Get("X-Forwarded-Host") != "" && r.Header.Get("Authorization") == "" {
			ctx = identity.WithStatus(identity.WithPrincipal(ctx, identity.Principal{}), identity.Status{State: identity.StateSignedOut})
			r = r.WithContext(ctx)
		}
		next.ServeHTTP(w, r)
	})
}

// TestWorkspace confines development fixture access to the exact leased
// database. The callback cannot fall back to a live workspace when the lease
// disappears, and it never substitutes test authority for offered proof.
func TestWorkspace(db *database.RoutedDB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !database.IsTestMode(r.Context()) {
			next.ServeHTTP(w, r)
			return
		}
		status, _ := identity.StatusFromContext(r.Context())
		leases := r.Header.Values(TestLeaseHeader)
		if len(leases) != 1 || leases[0] == "" || provenance.FromContext(r.Context()).IsAgent() ||
			status.FailureClass != identity.FailureMissing {
			refuse(w, r, connect.CodePermissionDenied, errors.New("the synthetic test workspace requires its active lease"))
			return
		}
		lease := leases[0]
		ctx, err := db.PinTestPool(r.Context(), lease)
		if err != nil {
			refuse(w, r, connect.CodeUnavailable, errors.New("the synthetic test workspace lease is unavailable"))
			return
		}
		p := identity.Principal{Kind: identity.ActorHuman, Subject: TestSubject, Verified: true}
		ctx = identity.WithPrincipal(context.WithValue(ctx, testWorkspaceKey{}, lease), p)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

var connectErrors = connect.NewErrorWriter()

func refuse(w http.ResponseWriter, r *http.Request, code connect.Code, err error) {
	if connectErrors.IsSupported(r) {
		_ = connectErrors.Write(w, r, connect.NewError(code, err))
		return
	}
	status := http.StatusForbidden
	switch code {
	case connect.CodeUnauthenticated:
		status = http.StatusUnauthorized
	case connect.CodeUnavailable:
		status = http.StatusServiceUnavailable
	}
	httpx.WriteError(w, status, code.String(), err.Error())
}
