package shared

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ServiceOrigin accepts a local service or an explicitly configured HTTPS
// origin. Request data belongs in the path and query, never in the authority.
func ServiceOrigin(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.Contains(u.Path, "..") || strings.ContainsAny(u.Path, "?#\\") {
		return "", errors.New("invalid service address")
	}
	if u.Scheme != "https" && (u.Scheme != "http" || !(u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())) {
		return "", errors.New("service credentials require HTTPS outside loopback")
	}
	return strings.TrimSuffix(u.String(), "/"), nil
}
