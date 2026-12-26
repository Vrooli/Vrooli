package workspaceaccess

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
)

// PersonalWorkspace admits the private local surface and always addresses the
// installation owner's existing partition. Offered identities cannot select
// a different workspace. The API TCP listener is bound to loopback in this mode.
func PersonalWorkspace(bindings []authn.OwnerBinding, next http.Handler) http.Handler {
	owner := localOwner(bindings)
	key := InstallationOwnerKey(bindings)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		ctx := r.Context()
		if !localhttp.IsOwner(ctx) && !localhttp.IsPersonalBrowser(ctx) && !privateApplicationRequest(r) {
			refuse(w, r, connect.CodePermissionDenied, errors.New("open Personal Planner from this device or the local Portal"))
			return
		}
		// Domain rows still have one owner. Retain the passive request status so
		// the existing Test Genie lease boundary can detect offered credentials.
		ctx = context.WithValue(identity.WithPrincipal(ctx, owner), personalWorkspaceKey{}, key)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// InstallationOwnerKey is the workspace of this installation's owner: the
// partition the OS owner (and, when bound, the same person's verified sign-in)
// opens. Server-owned feeds about this machine are delivered only there.
func InstallationOwnerKey(bindings []authn.OwnerBinding) string {
	owner := localOwner(bindings)
	if owner.CanonicalSubject != "" {
		return PartitionKey("bound", "", owner.CanonicalSubject)
	}
	return PartitionKey(string(owner.Source), owner.Issuer, owner.Subject)
}

func privateApplicationRequest(r *http.Request) bool {
	peer, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(peer).IsLoopback() || r.URL.IsAbs() || !privateAuthority(r.Host) {
		return false
	}

	// The local UI/Portal proxy may forward private authorities. Public hosts
	// and externally supplied forwarding metadata cannot establish local access.
	forwarded := r.Header.Values("X-Forwarded-Host")
	if len(forwarded) > 1 || len(forwarded) == 1 && !privateAuthority(forwarded[0]) {
		return false
	}
	for _, header := range []string{"Forwarded", "Cf-Connecting-Ip", "Cf-Ray"} {
		if len(r.Header.Values(header)) != 0 {
			return false
		}
	}
	forwardedPeer := r.Header.Values("X-Forwarded-For")
	if len(forwardedPeer) == 0 {
		return true
	}
	if len(forwardedPeer) != 1 {
		return false
	}
	ip := net.ParseIP(forwardedPeer[0])
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func privateAuthority(authority string) bool {
	parsed, err := url.Parse("//" + authority)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" ||
		parsed.ForceQuery || parsed.Fragment != "" || strings.ContainsAny(authority, ",#") {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}
