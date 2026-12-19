package sourceintake

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/machineactivity"
)

// A source's owner route is a path inside the source's own app (for example
// "/runs/abc"). Only the server can say where that app is for the browser
// asking, so every response that shows an owner route also carries the
// absolute address it opens, or "" when the app cannot be resolved.

// URLResolver returns the browser-openable base URL of scenario's interface
// for a browser that reached Planner at requestHost. api-core's
// discovery.ResolveExternalURL is the supported implementation.
type URLResolver func(ctx context.Context, scenario, requestHost string) (string, error)

// ownerLinkTimeout bounds one app lookup so a slow control plane never holds a
// read; the lookup itself is cached by the discovery resolver.
const ownerLinkTimeout = time.Second

// OwnerLinks resolves owner routes for one response. Each app is looked up at
// most once, so a month of activity from one app costs one lookup.
type OwnerLinks struct {
	ctx     context.Context
	resolve URLResolver
	host    string
	bases   map[string]string
}

// NewOwnerLinks reads the browser's host from ctx (api-core
// discovery.ExternalHostMiddleware records it). A nil resolver resolves
// nothing, so every address is "".
func NewOwnerLinks(ctx context.Context, resolve URLResolver) *OwnerLinks {
	return &OwnerLinks{ctx: ctx, resolve: resolve, host: discovery.ExternalHostFromContext(ctx), bases: map[string]string{}}
}

// OpenURL is the absolute address of route inside source's app, or "" when
// the source has no app, the route is not an in-app path, or the app cannot be
// resolved.
func (l *OwnerLinks) OpenURL(source, route string) string {
	if l == nil || route == "" || !machineactivity.ValidOwnerRoute(route) {
		return ""
	}
	capability, ok := capabilityFor(source)
	if !ok || capability.Scenario == "" {
		return ""
	}
	base, seen := l.bases[capability.Scenario]
	if !seen {
		base = l.base(capability.Scenario)
		l.bases[capability.Scenario] = base
	}
	if base == "" {
		return ""
	}
	return base + route
}

func (l *OwnerLinks) base(scenario string) string {
	if l.resolve == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(l.ctx, ownerLinkTimeout)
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

// Activities fills OpenURL on each job.
func (l *OwnerLinks) Activities(items []Activity) []Activity {
	for i := range items {
		items[i].OpenURL = l.OpenURL(items[i].Source, items[i].OwnerRoute)
	}
	return items
}

// Entries fills OpenURL on each intent of source.
func (l *OwnerLinks) Entries(source string, items []Entry) []Entry {
	for i := range items {
		items[i].OpenURL = l.OpenURL(source, items[i].Intent.OwnerRoute)
	}
	return items
}
