package activity

import (
	"context"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/plain"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hub "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
)

// HubSender sends through Notification Hub, which owns delivery and the
// person's preferences.
type HubSender struct {
	// Auth returns this app's sender Authorization header.
	Auth    func(context.Context) (string, error)
	Resolve func(context.Context) (string, error)
	Client  *http.Client
}

// Send delivers one notice and checks the receipt.
func (h HubSender) Send(ctx context.Context, n Notice) error {
	ctx, cancel := context.WithTimeout(provenance.WithoutCallerIdentity(ctx), 15*time.Second)
	defer cancel()
	if h.Auth == nil {
		return plain.New("this app has no sender credential")
	}
	auth, err := h.Auth(ctx)
	if err != nil || auth == "" {
		return plain.New("this app has no sender credential")
	}
	resolve := h.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context) (string, error) {
			return discovery.ResolveScenarioURLDefault(ctx, "notification-hub")
		}
	}
	base, err := resolve(ctx)
	if err != nil {
		return plain.New("Notification Hub is not running")
	}
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	}
	req := connect.NewRequest(&v1.SendScopedRequest{
		ExpectedRecipient: n.Recipient, Category: "compute",
		ExpiresAt: time.Now().Add(recentEnd).UTC().Format(time.RFC3339),
		Notice:    &v1.SendRequest{Title: n.Title, Body: n.Body, SensitivityLabel: "private", IdempotencyKey: n.Key},
	})
	req.Header().Set("Authorization", auth)
	response, err := hub.NewNotificationsServiceClient(client, strings.TrimRight(base, "/")).SendScoped(ctx, req)
	if err != nil {
		return err
	}
	if got := response.Msg.GetNotification(); got.GetRequestedBy() != n.Recipient || got.GetId() == "" || got.GetIdempotencyKey() != "compute-manager/scoped/"+n.Key {
		return plain.New("Notification Hub returned a receipt for something else")
	}
	return nil
}
