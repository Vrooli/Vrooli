package library

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"

	"connectrpc.com/connect"
	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
)

// sharedPreflight resolves and authorizes the chosen non-local host for an
// app's shared dataset and confirms its existing canonical publication. It is
// read-only: it never mutates a request, wakes the app, or changes grants.
func sharedPreflight(ctx context.Context, authority *targetproxy.Authority, reach targetproxy.Reacher, app, host, authorization string) (targetproxy.Destination, string, error) {
	if isHere(host) {
		return targetproxy.Destination{}, "", connect.NewError(connect.CodeFailedPrecondition, errors.New("shared app data requires an explicit non-local host"))
	}
	if authority == nil {
		return targetproxy.Destination{}, "", connect.NewError(connect.CodeUnavailable, errors.New("shared app data authority is unavailable"))
	}
	destination, err := authority.Resolve(ctx, targetproxy.AuthorityRequest{App: app, Host: host})
	if err != nil {
		return targetproxy.Destination{}, "", err
	}
	published := publishedThere(ctx, reach, destination.Ref.HostNodeID, app, authorization)
	if published == "" {
		return targetproxy.Destination{}, "", sharedNotOpen()
	}
	return destination, published, nil
}

// Keep the route selected before the wake independent of the forwarded request.
type sharedRoute struct {
	app, host, published string
}

// routeSharedOpen handles an explicit shared_dataset OpenApp before forwarding.
// It requires a non-local picked host, authorizes it with the app's live-change
// read procedure and Bridge transport grant, verifies an existing published
// HTTPS destination before waking the app, then clears the origin-only shared
// directive so the receiving machine performs its normal local open without
// re-running authority checks against "local".
func routeSharedOpen(ctx context.Context, authority *targetproxy.Authority, reach targetproxy.Reacher, asked *libraryv1.OpenAppRequest, authorization string) (*sharedRoute, error) {
	destination, published, err := sharedPreflight(ctx, authority, reach, asked.GetAppId(), asked.GetTarget(), authorization)
	if err != nil {
		return nil, err
	}
	asked.Target = destination.Ref.HostNodeID
	asked.SharedDataset = false
	return &sharedRoute{app: asked.GetAppId(), host: asked.GetTarget(), published: published}, nil
}

// Waking an app can outlast a grant or a publication. Recheck both after the
// host answers and never substitute a different workspace during the handoff.
func (r *sharedRoute) answer(ctx context.Context, authority *targetproxy.Authority, reach targetproxy.Reacher, opened *libraryv1.OpenAppResponse, authorization string) (connect.AnyResponse, error) {
	if opened.GetDesktopWindow() {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("shared app data cannot open as a remote desktop window"))
	}
	if opened.GetComputer().GetId() != r.host || opened.GetComputer().GetTarget() != r.host {
		return nil, connect.NewError(connect.CodeDataLoss, errors.New("the shared app answer did not come from the chosen host"))
	}
	if opened.GetState() != libraryv1.AppState_APP_STATE_ON {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the app on that computer is not ready yet"))
	}
	destination, published, err := sharedPreflight(ctx, authority, reach, r.app, r.host, authorization)
	if err != nil {
		return nil, err
	}
	if destination.Ref.HostNodeID != r.host || published != r.published {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("the shared workspace changed while opening it. Check the app and try again"))
	}
	opened.Url = published
	return connect.NewResponse(opened), nil
}

func sharedNotOpen() error {
	return connect.NewError(connect.CodeFailedPrecondition, errors.New("publish this app on that computer before opening its shared data"))
}

// Tunnel Manager publishes DNS names. Require a qualified name with an
// alphabetic suffix rather than guessing whether a particular browser will
// interpret a hostname as a device address. International domains are carried
// on the wire in their ASCII form.
var publicationName = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

func canonicalPublishedURL(raw string) bool {
	address, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || address.Scheme != "https" || address.User != nil {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(address.Hostname(), "."))
	return len(host) <= 253 && publicationName.MatchString(host) &&
		!strings.HasSuffix(host, ".localhost") && !strings.HasSuffix(host, ".local")
}
