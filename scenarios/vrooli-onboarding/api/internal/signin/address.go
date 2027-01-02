package signin

import (
	"errors"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/identity"
	authconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/auth/authv1connect"
)

var ErrUnknownAddress = errors.New("open this page on the computer itself, at its home network address, or through your signed-in address")

// RequireAddress runs after authentication. At a named address outside the
// home network even a read takes proof. A website can point its name here,
// and a browser need not send Origin on a read. Check names, never DNS results.
// Handlers still decide who can make a change or reach a joined computer.
func RequireAddress(next http.Handler) http.Handler {
	write := connect.NewErrorWriter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// These routes must work before sign-in. Neither lists anything here.
		probe := r.Method == http.MethodGet && (r.URL.Path == "/health" || r.URL.Path == "/api/v1/health")
		login := r.Method == http.MethodPost && r.URL.Path == authconnect.AuthServiceLoginProcedure
		status, _ := identity.StatusFromContext(r.Context())
		if probe || login || (status.Authenticated && status.Principal.IsVerified()) || atHome(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		_ = write.Write(w, r, connect.NewError(connect.CodeUnauthenticated, ErrUnknownAddress))
	})
}

func atHome(r *http.Request) bool {
	if !homeAddress(r.Host) {
		return false
	}
	for _, hosts := range r.Header.Values("X-Forwarded-Host") {
		for host := range strings.SplitSeq(hosts, ",") {
			if !homeAddress(host) {
				return false
			}
		}
	}
	for _, raw := range r.Header.Values("Origin") {
		page, err := discovery.ParseHTTPOrigin(raw)
		if err != nil || !homeAddress(page.Host) {
			return false
		}
	}
	return true
}

// Portal's home certificate covers this machine's name, its .local name,
// LAN addresses and the exact home name the operator set for Portal.
func homeAddress(authority string) bool {
	authority = strings.TrimSpace(authority)
	address, err := discovery.ParseHTTPOrigin("http://" + authority)
	if err != nil || strings.Contains(authority, "/") {
		return false
	}
	host := address.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		ip = ip.Unmap()
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	if strings.EqualFold(host, "localhost") || strings.EqualFold(host, strings.TrimSpace(os.Getenv("PORTAL_HOME_HOST"))) {
		return true
	}
	name, err := os.Hostname()
	return err == nil && name != "" && (strings.EqualFold(host, name) || strings.EqualFold(host, name+".local"))
}
