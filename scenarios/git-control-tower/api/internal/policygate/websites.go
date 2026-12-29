package policygate

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"slices"
	"strings"

	"connectrpc.com/connect"
)

// KeepWebsitesOut stands in front of authn.UIAvailabilityFallback, which takes
// whoever gets through for the operator. A website can point its own name at
// this computer, and its page then calls from here like the person's own. That
// page is refused. This computer, devices at home, and whoever Cloudflare let
// into the tunnel get through. /health stays open for whoever watches it.
func KeepWebsitesOut(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" || !fromWebsite(r) {
			next.ServeHTTP(w, r)
			return
		}
		_ = connect.NewErrorWriter().Write(w, r, connect.NewError(connect.CodePermissionDenied,
			errors.New("another website cannot use Git Control Tower")))
	})
}

// fromWebsite looks at the name that was asked for, which page servers on the
// way keep, and at the page that asks. A website's script can write any other
// header itself, Cloudflare's too.
func fromWebsite(r *http.Request) bool {
	asked := []string{r.Host}
	if names := strings.Join(r.Header.Values("X-Forwarded-Host"), ","); strings.TrimSpace(names) != "" {
		asked = append(asked, strings.Split(names, ",")...)
	}
	var names []string
	for _, authority := range asked {
		name, port := split(authority)
		// Every app here has a port of its own, so a page that reached one by a
		// website's name has it in that name. The tunnel's names have none.
		if port != "" && !ownName(name) {
			return true
		}
		names = append(names, name)
	}
	return slices.ContainsFunc(r.Header.Values("Origin"), func(origin string) bool {
		page, err := url.Parse(origin)
		if err != nil || page.Host == "" {
			return true
		}
		name, _ := split(page.Host)
		address, err := netip.ParseAddr(name)
		public := err == nil && !address.IsLoopback() && !address.IsPrivate() && !address.IsLinkLocalUnicast()
		return !slices.Contains(names, name) && (public || !ownName(name))
	})
}

func split(authority string) (name, port string) {
	name = strings.ToLower(strings.TrimSpace(authority))
	if host, number, err := net.SplitHostPort(name); err == nil {
		name, port = host, number
	}
	return strings.TrimSuffix(strings.Trim(name, "[]"), "."), port
}

// noWebsite are endings that nobody can register on the internet.
var noWebsite = []string{".localhost", ".local", ".lan", ".home", ".internal", ".home.arpa", ".localdomain"}

// ownName reports whether a name can only mean this computer once a request
// under it has arrived here: an address, or a name no website can have.
func ownName(name string) bool {
	if _, err := netip.ParseAddr(name); err == nil {
		return true
	}
	if name == "localhost" || slices.ContainsFunc(noWebsite, func(ending string) bool { return strings.HasSuffix(name, ending) }) {
		return true
	}
	own, err := os.Hostname()
	if err != nil || own == "" {
		return false
	}
	own = strings.ToLower(own)
	short, _, _ := strings.Cut(own, ".")
	ending, isShort := strings.CutPrefix(name, short+".")
	return name == own || name == short || isShort && slices.Contains(networkNames(), ending)
}

// networkNames are the endings the router gives to names in this network, some
// of them under a public domain of the internet provider.
func networkNames() []string {
	config, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		return nil // not every system has it
	}
	var names []string
	for line := range strings.Lines(string(config)) {
		if fields := strings.Fields(line); len(fields) > 1 && (fields[0] == "search" || fields[0] == "domain") {
			names = append(names, fields[1:]...)
		}
	}
	return names
}
