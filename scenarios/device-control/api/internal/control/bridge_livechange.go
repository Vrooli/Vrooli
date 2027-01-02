package control

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"connectrpc.com/connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	livechangev1connect "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

// ChangeWatcher reads Bridge's dataset-level change cursor behind the owner
// session. Device Control never selects a scope, URL, or credential from the
// caller; Bridge derives all of them from its own authenticated transport
// context.
type ChangeWatcher interface {
	WatchChanges(ctx context.Context, after string) (string, error)
}

// NewBridgeChangeWatcher builds Bridge's generated ChangeFeedService client on
// the same owner-session HTTP client and dynamic scenario discovery used by
// the other Bridge readers.
func NewBridgeChangeWatcher(httpClient *http.Client, resolveURL func(context.Context, string) (string, error), credentials BridgeCredentialConfig) ChangeWatcher {
	return newLazyBridgeNodeReader(httpClient, resolveURL, credentials)
}

// WatchChanges makes exactly one bounded WatchChanges call to Bridge.
func (r *lazyBridgeNodeReader) WatchChanges(ctx context.Context, after string) (string, error) {
	if r == nil || r.httpClient == nil || r.resolveURL == nil {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("bridge change watch is not configured"))
	}
	base, err := r.resolveURL(ctx, "vrooli-bridge")
	if err != nil {
		return "", fmt.Errorf("resolve bridge changes: %w", err)
	}
	client := livechangev1connect.NewChangeFeedServiceClient(r.httpClient, strings.TrimRight(base, "/"))
	resp, err := client.WatchChanges(ctx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	if err != nil {
		return "", fmt.Errorf("watch bridge changes: %w", err)
	}
	if resp == nil || resp.Msg == nil {
		return "", connect.NewError(connect.CodeUnavailable, errors.New("bridge returned no change cursor"))
	}
	return resp.Msg.GetCursor(), nil
}
