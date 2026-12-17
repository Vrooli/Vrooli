// Package urlpolicy contains small, shared validators for public HTTPS targets.
package urlpolicy

import (
	"net"
	"net/url"
	"strings"
)

// IsPublicHTTPSPage accepts a bounded HTTPS URL whose host looks publicly
// routable. It rejects literal IPs and local-use DNS suffixes. This is input
// hygiene, not a DNS-rebinding or server-side request forgery boundary; callers
// must keep their outbound destination fixed and apply network egress controls.
func IsPublicHTTPSPage(raw string, maxBytes int) bool {
	if raw == "" || maxBytes <= 0 || len(raw) > maxBytes || strings.ContainsAny(raw, "\r\n\x00#") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".test"} {
		if host == strings.TrimPrefix(suffix, ".") || strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}
