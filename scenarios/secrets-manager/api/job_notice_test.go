package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	hub "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
)

type jobNoticeRecorder struct {
	hub.NotificationsServiceClient
	sent      *connect.Request[pb.SendScopedRequest]
	recipient string
}

func (r *jobNoticeRecorder) SendScoped(_ context.Context, req *connect.Request[pb.SendScopedRequest]) (*connect.Response[pb.SendResponse], error) {
	r.sent = req
	return connect.NewResponse(&pb.SendResponse{Notification: &shared.Notification{Id: "notice", RequestedBy: r.recipient, IdempotencyKey: "secrets-manager/scoped/" + req.Msg.Notice.IdempotencyKey}}), nil
}

// [REQ:SEC-NOTICE-001]
func TestJobNoticeIsPrivateBoundAndRequiresMatchingReceipt(t *testing.T) {
	recorder := &jobNoticeRecorder{recipient: "operator"}
	req := accessRequest{ID: "job", ItemID: "private-item", RequestedBy: "private-agent", Reason: "private-message", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	send := func() error {
		return sendJobNotice(context.Background(), recorder, "Bearer fixture", "operator", "https://example.invalid/access", req)
	}
	if err := send(); err != nil {
		t.Fatal(err)
	}
	msg := recorder.sent.Msg
	if strings.Contains(msg.String(), "private-") || msg.Notice.SensitivityLabel != "private" || msg.Notice.ContextUrl != "https://example.invalid/access#request=job" || msg.Notice.IdempotencyKey != "job" || msg.ExpectedRecipient != "operator" || msg.ExpiresAt != req.ExpiresAt.Format(time.RFC3339) || recorder.sent.Header().Get("Authorization") != "Bearer fixture" {
		t.Fatal("incorrect notice or private detail exposed")
	}
	recorder.recipient = "other"
	if send() == nil {
		t.Fatal("accepted receipt for another operator")
	}
}

// [REQ:SEC-NOTICE-001]
func TestReminderLinkCannotCarryLoginMaterial(t *testing.T) {
	for _, target := range []string{"http://example.invalid/access", "https://owner@example.invalid/access", "https://example.invalid/access?session=unused", "https://example.invalid/access#old"} {
		if _, err := jobReviewLink(target, "job"); err == nil {
			t.Errorf("accepted %s", target)
		}
	}
	if link, err := jobReviewLink("", "job"); err != nil || link != "" {
		t.Fatal("reminders without a link should still work")
	}
}
