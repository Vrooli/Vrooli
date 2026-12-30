package nodereach

import (
	"context"
	"errors"
	"time"

	"connectrpc.com/connect"
	livechangev1 "github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1"
	"github.com/vrooli/vrooli/packages/proto/gen/go/live-change/v1/livechangev1connect"
)

// rosterWatchPatience bounds one owner-channel roster watch. It matches the
// patience List callers allow and stays above the live change hold window so
// the owner returns the unchanged cursor before the transport deadline.
const rosterWatchPatience = 10 * time.Second

// WatchRoster waits once on Bridge's owner-channel roster change feed and
// returns the observed cursor. It uses the same Bridge endpoint and owner
// credential as List and leaves the hold to the owner; it never polls locally.
// Typed Connect errors stay wrapped so a forwarding change handler can keep
// their codes and sanitize their detail.
func (c *Client) WatchRoster(ctx context.Context, after string) (string, error) {
	if c == nil {
		return "", &Error{Kind: ErrBridgeUnavailable, Err: errors.New("Bridge roster is not configured")}
	}
	callCtx, cancel := c.requestContext(ctx, rosterWatchPatience)
	defer cancel()
	baseURL, err := c.endpoint(callCtx)
	if err != nil {
		return "", err
	}
	client := livechangev1connect.NewChangeFeedServiceClient(c.transport(callCtx, baseURL), baseURL)
	resp, err := client.WatchChanges(callCtx, connect.NewRequest(&livechangev1.WatchChangesRequest{After: after}))
	if err != nil {
		return "", &Error{Kind: ErrTransport, Err: err}
	}
	if resp == nil || resp.Msg == nil {
		return "", &Error{Kind: ErrTransport, Err: errors.New("Bridge returned no roster cursor")}
	}
	return resp.Msg.GetCursor(), nil
}
