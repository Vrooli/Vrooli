package replycapture

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications"
	connectnotifications "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/notifications/notifications_v1connect"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/notification-hub/v1/shared"
)

type noticeHubFixture struct {
	connectnotifications.UnimplementedNotificationsServiceHandler
	request       *v1.SendScopedRequest
	authorization string
	wrongOwner    bool
	failure       error
}

func (f *noticeHubFixture) SendScoped(_ context.Context, r *connect.Request[v1.SendScopedRequest]) (*connect.Response[v1.SendResponse], error) {
	f.request, f.authorization = r.Msg, r.Header().Get("Authorization")
	if f.failure != nil {
		return nil, f.failure
	}
	owner := r.Msg.ExpectedRecipient
	if f.wrongOwner {
		owner = "another-owner"
	}
	return connect.NewResponse(&v1.SendResponse{Notification: &shared.Notification{Id: "notice", RequestedBy: owner, IdempotencyKey: "vrooli-mail/scoped/" + r.Msg.Notice.IdempotencyKey}}), nil
}

func TestHubNoticeAssertsRecipientAndUsesPrivateGenericContent(t *testing.T) {
	f := &noticeHubFixture{}
	_, handler := connectnotifications.NewNotificationsServiceHandler(f)
	server := httptest.NewServer(handler)
	defer server.Close()
	sender := HubNoticeSender{Resolve: func(context.Context) (string, error) { return server.URL, nil }, Authorization: func(context.Context) (string, error) { return "Bearer fixture", nil }, Client: server.Client()}
	id, err := sender.SendPossibleReply(context.Background(), "owner", "key", time.Unix(10000, 0))
	if err != nil || id != "notice" || f.authorization != "Bearer fixture" || f.request.ExpectedRecipient != "owner" || f.request.Notice.SensitivityLabel != "private" || f.request.Notice.IdempotencyKey != "key" {
		t.Fatalf("notice id=%q request=%+v err=%v", id, f.request, err)
	}
	f.wrongOwner = true
	if _, err = sender.SendPossibleReply(context.Background(), "owner", "key", time.Unix(10000, 0)); err == nil {
		t.Fatal("wrong-recipient receipt accepted")
	}
	f.failure = connect.NewError(connect.CodeNotFound, errors.New("expired scoped notice was not accepted"))
	if _, err = sender.SendPossibleReply(context.Background(), "owner", "key", time.Unix(10000, 0)); !errors.Is(err, ErrExpiredNoticeAbsent) {
		t.Fatalf("missing absence proof: %v", err)
	}
	f.failure = connect.NewError(connect.CodeNotFound, errors.New("unrelated missing endpoint"))
	if _, err = sender.SendPossibleReply(context.Background(), "owner", "key", time.Unix(10000, 0)); errors.Is(err, ErrExpiredNoticeAbsent) || err == nil {
		t.Fatalf("unrelated missing endpoint treated as proof: %v", err)
	}
}
