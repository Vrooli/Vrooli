package apps

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/machineactivity"
)

// An app's route is a path inside its own interface ("/runs/abc"). Only the
// server can say where that interface is for the browser asking, so every
// response that shows a route also carries the absolute address it opens, or
// "" when the app cannot be resolved.

// URLResolver returns the browser-openable base URL of scenario's interface
// for a browser that reached Planner at requestHost. api-core's
// discovery.ResolveExternalURL is the supported implementation.
type URLResolver func(ctx context.Context, scenario, requestHost string) (string, error)

// linkTimeout bounds one app lookup so a slow control plane never holds a
// read; the lookup itself is cached by the discovery resolver.
const linkTimeout = time.Second

// Links resolves app routes for one response. Each app is looked up at most
// once, so a month of activity from one app costs one lookup.
type Links struct {
	ctx     context.Context
	resolve URLResolver
	host    string
	bases   map[string]string
}

// NewLinks reads the browser's host from ctx (api-core
// discovery.ExternalHostMiddleware records it). A nil resolver resolves
// nothing, so every address is "".
func NewLinks(ctx context.Context, resolve URLResolver) *Links {
	return &Links{ctx: ctx, resolve: resolve, host: discovery.ExternalHostFromContext(ctx), bases: map[string]string{}}
}

// OpenURL is the absolute address of route in app's interface: an absolute
// http(s) route is returned as it is; an in-app path is joined to the app's
// address. It is "" when the app has no interface, the route is neither, or
// the app cannot be resolved.
func (l *Links) OpenURL(appID, route string) string {
	if l == nil || route == "" {
		return ""
	}
	if absolute(route) {
		return route
	}
	if !machineactivity.ValidOwnerRoute(route) {
		return ""
	}
	app, ok := Get(appID)
	if !ok || app.Scenario == "" {
		return ""
	}
	base, seen := l.bases[app.Scenario]
	if !seen {
		base = l.base(app.Scenario)
		l.bases[app.Scenario] = base
	}
	if base == "" {
		return ""
	}
	return base + route
}

// ValidRoute reports whether route can be stored as an app route: an in-app
// path or an absolute http(s) address.
func ValidRoute(route string) bool {
	return route == "" || absolute(route) || machineactivity.ValidOwnerRoute(route)
}

func absolute(route string) bool {
	address, err := url.Parse(route)
	return err == nil && (address.Scheme == "http" || address.Scheme == "https") && address.Host != "" && address.User == nil
}

func (l *Links) base(scenario string) string {
	if l.resolve == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(l.ctx, linkTimeout)
	defer cancel()
	found, err := l.resolve(ctx, scenario, l.host)
	if err != nil {
		return ""
	}
	address, err := url.Parse(strings.TrimSpace(found))
	if err != nil || address.Host == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" ||
		(address.Scheme != "http" && address.Scheme != "https") {
		return ""
	}
	return strings.TrimRight(address.String(), "/")
}
