package notifications

import (
	"context"
	"errors"
	"strings"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"

	"notification-hub/internal/hub"
)

const scopedKeySeparator = "/scoped/"

// SendScoped grants a verified source an assertion on the configured
// recipient, never the authority to select a different one.
func (h *handler) SendScoped(ctx context.Context, req *connect.Request[v1.SendScopedRequest]) (*connect.Response[v1.SendResponse], error) {
	producer, err := h.producer(ctx, req.Header())
	if err != nil {
		return nil, err
	}
	if producer.Source == "" {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("scoped notices require a verified sender service"))
	}
	if expected := req.Msg.GetExpectedRecipient(); expected == "" || expected != producer.Recipient {
		return nil, connect.NewError(connect.CodeFailedPrecondition, errors.New("notification recipient is not available for this scope"))
	}
	notice := req.Msg.GetNotice()
	expires, err := time.Parse(time.RFC3339Nano, req.Msg.GetExpiresAt())
	category := strings.TrimSpace(req.Msg.GetCategory())
	if err != nil || len(category) == 0 || len(category) > 64 || notice.GetIdempotencyKey() == "" ||
		len(notice.GetIdempotencyKey()) > 128 || strings.TrimSpace(notice.GetBody()) == "" ||
		notice.GetSensitivityLabel() != "private" || notice.GetScheduledAt() != "" ||
		notice.GetUrgency() != "" || notice.GetDedupeKey() != "" ||
		notice.GetDedupeWindowSeconds() != 0 || notice.GetDigestWindowSeconds() != 0 {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid scoped notice terms"))
	}
	if err := hub.ValidateContextURL(notice.GetContextUrl()); err != nil {
		return nil, SendError(err)
	}
	// Source-prefix the key before using the existing per-recipient index.
	// The public direct-send ingress is still unable to route a scoped replay.
	n, err := h.service.SendScopedFrom(ctx, producer.Key, hub.SendInput{
		RequestedBy: producer.Recipient, Title: notice.GetTitle(), Body: notice.GetBody(),
		SensitivityLabel: notice.GetSensitivityLabel(), IdempotencyKey: producer.Source + scopedKeySeparator + notice.GetIdempotencyKey(),
		Category: category, SourceScenario: producer.Source, ContextURL: notice.GetContextUrl(),
	}, expires)
	switch {
	case errors.Is(err, hub.ErrInvalidArgument):
		return nil, SendError(err)
	case err != nil:
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("scoped notice acceptance is temporarily unavailable"))
	}
	return connect.NewResponse(&v1.SendResponse{Notification: ToProto(n)}), nil
}
