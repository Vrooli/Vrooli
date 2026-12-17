package recordings

import (
	"net/url"
	"regexp"
	"strings"
)

var sensitivePath = regexp.MustCompile(`(?i)^(?:api-key|auth|callback|challenge|confirmation|credential|invitation|invite|login-link|magic-link|oauth|password|recover|recovery|reset|reset-password|session|sso|token|verify)$`)

// NavigationEvent retains a reviewed destination without credentials, query, fragment or opaque token segments.
func NavigationEvent(address string) Event {
	v := Event{Action: "navigate", Redacted: true}
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return v
	}
	v.Redacted = u.RawQuery != "" || u.ForceQuery || u.Fragment != ""
	u.RawQuery, u.Fragment, u.RawFragment, u.ForceQuery = "", "", "", false
	// Never keep an opaque URL token as a replay destination.
	for _, segment := range strings.Split(u.Path, "/") {
		if len(segment) > 32 || sensitivePath.MatchString(segment) || strings.ContainsAny(segment, "@;=?#") {
			u.Path, u.RawPath, v.Redacted = "", "", true
			break
		}
	}
	v.URL = u.String()
	return v
}

// Restrict the sidecar hint to the same selector vocabulary allowed during
// collection, even when a hostile page overrides a DOM API.
var selectorAnchor = regexp.MustCompile(`^(?:#[a-zA-Z][a-zA-Z_-]{0,47}|\[data-testid="[a-zA-Z][a-zA-Z_-]{0,47}"\])$`)
var selectorStep = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}:nth-of-type\([1-9][0-9]{0,3}\)$`)

// The selected-tab recorder walks directly from body through at most 24
// children. No free-form tag, text, attribute or CSS is admitted here.
var selectedTabPath = regexp.MustCompile(`^body(?:>:nth-child\([1-9][0-9]{0,4}\)){0,24}$`)

// SafeSelector accepts only structural selectors and short, stable anchors.
func SafeSelector(selector string) bool {
	if len(selector) <= 436 && selectedTabPath.MatchString(selector) {
		return true
	}
	if selector == "" || len(selector) > 384 {
		return false
	}
	if selectorAnchor.MatchString(selector) {
		return true
	}
	parts := strings.Split(selector, " > ")
	if len(parts) > 8 {
		return false
	}
	for _, part := range parts {
		if !selectorStep.MatchString(part) {
			return false
		}
	}
	return true
}
