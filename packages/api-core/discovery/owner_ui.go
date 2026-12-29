package discovery

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// OwnerUIResolver resolves links opened by a human outside the managed browser.
// Remote links must come from Tunnel Manager. Never guess an owner origin from
// a domain suffix or fall back to the remote operator's localhost.
func (r *Resolver) OwnerUIResolver(req *http.Request) func(context.Context, string) (string, error) {
	host := ExternalHost(req)
	// A tunnel can rewrite both Host and X-Forwarded-Host to loopback.
	for _, raw := range []string{req.Header.Get("Origin"), req.Referer()} {
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			host = u.Host
			break
		}
	}
	name := strings.ToLower(hostWithoutPort(host))
	ip := net.ParseIP(name)
	_, local := loopbackHosts[name]
	if local || ip.IsLoopback() || ip.IsPrivate() {
		return func(ctx context.Context, scenario string) (string, error) {
			return r.ResolveExternalURL(ctx, scenario, host)
		}
	}
	return func(ctx context.Context, scenario string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		public := r.publicURLFromTunnel(ctx, scenario)
		u, err := url.Parse(public)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return "", fmt.Errorf("no secure tunnel for %s", scenario)
		}
		return public, nil
	}
}
