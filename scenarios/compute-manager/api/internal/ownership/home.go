package ownership

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/nodecaller"
)

// System Monitor has the same functions, in api/internal/server/auth_policy.go.
// TestBothAppsKnowTheSameHome fails when one of the two changes alone.

// fromHome says whether a request comes from a device in the home network, or
// from this computer under its network address. It is asked through our page
// server, which states the caller and the name the browser used, or directly.
//
// The name must be a private number or this computer's own name. A website can
// point any other name here, and would then pass for our page. A tunnel or proxy
// shows in its headers, in the public address of its caller, or in a second
// address. A browser names the asking page on every request that changes
// something, so one without a page only looks.
//
// It never says who asks: a guest's phone on the same network looks the same.
func fromHome(r *http.Request) bool {
	if nodecaller.Carried(r) {
		return false
	}
	for name := range r.Header {
		if strings.HasPrefix(name, "Cf-") || name == "Forwarded" || name == "X-Real-Ip" || name == "Via" {
			return false
		}
	}
	if len(r.Header.Values("Origin")) == 0 {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return false
		}
	} else if !apihttp.MatchesWebSocketOrigin(r) {
		return false
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	caller, name := peer.Addr().Unmap(), r.Host
	callers, names := r.Header.Values("X-Forwarded-For"), r.Header.Values("X-Forwarded-Host")
	if len(callers) != 0 || len(names) != 0 {
		// Only a page server on this computer is believed about its caller.
		if !caller.IsLoopback() || len(callers) != 1 || len(names) != 1 {
			return false
		}
		if caller, err = netip.ParseAddr(strings.TrimSpace(callers[0])); err != nil {
			return false
		}
		caller, name = caller.Unmap(), names[0]
	}
	return (caller.IsLoopback() || atHome(caller)) && namesThisComputerAtHome(name)
}

// atHome says whether an address exists only inside a local network.
func atHome(address netip.Addr) bool {
	return address.IsPrivate() || address.IsLinkLocalUnicast()
}

func namesThisComputerAtHome(authority string) bool {
	name := strings.TrimSpace(authority)
	if host, _, err := net.SplitHostPort(name); err == nil {
		name = host
	}
	if address, err := netip.ParseAddr(strings.Trim(name, "[]")); err == nil {
		return atHome(address.Unmap())
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return false
	}
	own, _, _ := strings.Cut(hostname, ".")
	name = strings.TrimSuffix(name, ".")
	return strings.EqualFold(name, own) || strings.EqualFold(name, own+".local")
}
