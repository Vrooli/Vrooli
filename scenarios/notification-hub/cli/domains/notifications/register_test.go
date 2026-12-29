package notifications

import (
	"context"
	"io"
	"testing"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	connectv1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
)

type recordingClient struct {
	connectv1.NotificationsServiceClient
	sent *v1.SendRequest
}

func (c *recordingClient) Send(_ context.Context, r *connect.Request[v1.SendRequest]) (*connect.Response[v1.SendResponse], error) {
	c.sent = r.Msg
	return connect.NewResponse(&v1.SendResponse{}), nil
}

func TestSendCarriesContextUrl(t *testing.T) {
	const link = "https://web-studio.itsagitime.com/#/work/work_123"
	c := &recordingClient{}
	h := &handlers{client: c}
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{
			{Name: "title"},
			{Name: "body"},
			{Name: "urgency"},
			{Name: "sensitivity-label"},
			{Name: "idempotency-key"},
			{Name: "dedupe-key"},
			{Name: "scheduled-at"},
			{Name: "digest-window-seconds"},
			{Name: "context-url"},
		}},
		Flags: map[string]string{
			"body":              "body",
			"sensitivity-label": "private",
			"idempotency-key":   "key",
			"context-url":       link,
		},
		Stdout: io.Discard,
	})
	if err := h.send(ctx); err != nil {
		t.Fatal(err)
	}
	if got := c.sent.GetContextUrl(); got != link {
		t.Fatalf("ContextUrl = %q, want %q", got, link)
	}
}
