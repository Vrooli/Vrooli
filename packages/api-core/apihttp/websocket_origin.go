package apihttp

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// SameOriginOrNonBrowser accepts a same-origin browser request or a client
// without browser metadata, such as a CLI. It only checks the request origin.
// Callers must separately verify identity and any trusted-device requirement.
func SameOriginOrNonBrowser(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	sites := req.Header.Values("Sec-Fetch-Site")
	if len(sites) > 1 || len(sites) == 1 && sites[0] != "same-origin" && sites[0] != "none" {
		return false
	}
	return len(req.Header.Values("Origin")) == 0 || MatchesWebSocketOrigin(req)
}

// MatchesWebSocketOrigin verifies a browser Origin against the direct host
// or the authority preserved by a loopback scenario UI proxy.
func MatchesWebSocketOrigin(req *http.Request) bool {
	if req == nil || len(req.Header.Values("Origin")) != 1 {
		return false
	}
	origin := req.Header.Get("Origin")
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.Opaque != "" ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return false
	}

	forwardedHost := strings.TrimSpace(req.Header.Get("X-Forwarded-Host"))
	if remote, _, err := net.SplitHostPort(req.RemoteAddr); err == nil && net.ParseIP(remote).IsLoopback() && forwardedHost != "" {
		if strings.Contains(forwardedHost, ",") {
			return false
		}
		originAuthority, ok := webSocketAuthority(parsed.Host, parsed.Scheme)
		if !ok {
			return false
		}
		forwardedAuthority, ok := webSocketAuthority(forwardedHost, parsed.Scheme)
		return ok && originAuthority == forwardedAuthority
	}

	scheme := strings.TrimSpace(req.URL.Scheme)
	if scheme == "" {
		if req.TLS != nil {
			scheme = "https"
		} else {
			scheme = "http"
		}
	}
	if !strings.EqualFold(parsed.Scheme, scheme) {
		return false
	}
	originAuthority, ok := webSocketAuthority(parsed.Host, parsed.Scheme)
	if !ok {
		return false
	}
	requestAuthority, ok := webSocketAuthority(req.Host, parsed.Scheme)
	return ok && originAuthority == requestAuthority
}

func webSocketAuthority(authority, scheme string) (string, bool) {
	parsed, err := url.Parse("//" + authority)
	if err != nil || parsed.Hostname() == "" || parsed.User != nil || parsed.Path != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false
	}
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return host + ":" + port, true
	}
	return host, true
}
