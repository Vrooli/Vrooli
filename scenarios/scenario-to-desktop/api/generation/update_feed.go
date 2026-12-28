package generation

import (
	"net"
	"net/url"
	"strings"
)

// FeedURL returns the self-hosted feed base baked into the packaged app, before
// the channel is appended. It is empty when the app does not use one.
func (c *UpdateConfig) FeedURL() string {
	if c == nil || c.Generic == nil || (c.Provider != "" && c.Provider != "generic") {
		return ""
	}
	return strings.TrimRight(strings.TrimSpace(c.Generic.URL), "/")
}

// HasLocalFeed reports whether the packaged app would look for updates on the
// computer it is running on. Validation runs need that. A customer's copy of
// such an app can never update.
func (c *UpdateConfig) HasLocalFeed() bool {
	parsed, err := url.Parse(c.FeedURL())
	if err != nil {
		return false
	}
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
