// Package googleauth contains Google connection domain rules. It does not
// store credentials, connect accounts, or authorize provider operations.
package googleauth

import (
	"errors"
	"net"
	"net/url"
	"strconv"
	"strings"
)

type ClientKind string

const (
	WebClient     ClientKind = "web"
	DesktopClient ClientKind = "desktop"
)

// Profile is trusted installation configuration, not request-supplied data.
// ClientSecretRef points to credential authority, never to a secret value.
type Profile struct {
	Kind            ClientKind
	ClientID        string
	ClientSecretRef string
	// ClientSecretVersion is Credential Authority's opaque active version.
	ClientSecretVersion string
	RedirectURI         string
}

var ErrInvalidProfile = errors.New("invalid Google client profile")

// Validate enforces the transport and custody boundaries. Google registration
// and public reachability must be checked separately; valid syntax is not proof
// that a callback is registered or reachable.
func (p Profile) Validate() error {
	if !validClientConfiguration(p) {
		return ErrInvalidProfile
	}
	if !validRedirectURI(p.Kind, p.RedirectURI) {
		return ErrInvalidProfile
	}
	return nil
}

func validClientConfiguration(p Profile) bool {
	if strings.TrimSpace(p.ClientID) == "" || p.ClientID != strings.TrimSpace(p.ClientID) {
		return false
	}
	switch p.Kind {
	case WebClient:
		return strings.TrimSpace(p.ClientSecretRef) != "" && strings.TrimSpace(p.ClientSecretVersion) != ""
	case DesktopClient:
		return p.ClientSecretRef == "" && p.ClientSecretVersion == ""
	default:
		return false
	}
}

func validRedirectURI(kind ClientKind, raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || !wellFormedRedirect(u) {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(host, ".") || !validRedirectPort(u.Port()) {
		return false
	}
	return validRedirectTransport(kind, u, host)
}

func wellFormedRedirect(u *url.URL) bool {
	return u != nil && u.Host != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == "" && u.Path != ""
}

func validRedirectPort(port string) bool {
	if port == "" {
		return true
	}
	n, err := strconv.Atoi(port)
	return err == nil && n >= 1 && n <= 65535
}

func validRedirectTransport(kind ClientKind, u *url.URL, host string) bool {
	ip := net.ParseIP(host)
	loopback := host == "localhost" || ip != nil && ip.IsLoopback()
	if kind == DesktopClient {
		// Desktop callbacks are served on a loopback IP by the local runtime.
		return u.Scheme == "http" && ip != nil && loopback && u.Port() != ""
	}
	return kind == WebClient && (u.Scheme == "https" || u.Scheme == "http" && loopback)
}
