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
	if strings.TrimSpace(p.ClientID) == "" || p.ClientID != strings.TrimSpace(p.ClientID) {
		return ErrInvalidProfile
	}
	if p.Kind != WebClient && p.Kind != DesktopClient {
		return ErrInvalidProfile
	}
	if p.Kind == WebClient && (strings.TrimSpace(p.ClientSecretRef) == "" || strings.TrimSpace(p.ClientSecretVersion) == "") {
		return ErrInvalidProfile
	}
	if p.Kind == DesktopClient && (p.ClientSecretRef != "" || p.ClientSecretVersion != "") {
		return ErrInvalidProfile
	}
	u, err := url.Parse(p.RedirectURI)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.Path == "" {
		return ErrInvalidProfile
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || strings.HasSuffix(host, ".") {
		return ErrInvalidProfile
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return ErrInvalidProfile
		}
	}
	loopback := host == "localhost"
	if ip := net.ParseIP(host); ip != nil {
		loopback = ip.IsLoopback()
	}
	if p.Kind == DesktopClient {
		// Desktop callbacks are served on a loopback IP by the local runtime.
		if u.Scheme != "http" || net.ParseIP(host) == nil || !loopback || u.Port() == "" {
			return ErrInvalidProfile
		}
	} else if u.Scheme != "https" && !(u.Scheme == "http" && loopback) {
		return ErrInvalidProfile
	}
	return nil
}
