package messages

import (
	"context"
	"errors"
	"testing"

	"connectrpc.com/connect"
	messagesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

type organizerFixture struct {
	calls int
	err   error
}

func (f *organizerFixture) Modify(_ context.Context, account, message, action string) (gmail.ModifyReceipt, error) {
	f.calls++
	if account != "account" || message != "message" || action != "archive" {
		return gmail.ModifyReceipt{}, errors.New("wrong request")
	}
	if f.err != nil {
		return gmail.ModifyReceipt{}, f.err
	}
	return gmail.ModifyReceipt{MessageID: message, LabelIDs: []string{"STARRED"}}, nil
}
func TestOrganizeMessageReportsProviderAndUncertainty(t *testing.T) {
	f := &organizerFixture{}
	h := Handler{Organizer: f}
	request := connect.NewRequest(&messagesv1.OrganizeMessageRequest{AccountId: "account", MessageId: "message", Action: "archive"})
	got, err := h.OrganizeMessage(context.Background(), request)
	if err != nil || got.Msg.GetMessageId() != "message" || !got.Msg.GetCaptureRefreshRequired() || len(got.Msg.GetLabelIds()) != 1 || f.calls != 1 {
		t.Fatalf("response %+v %v", got, err)
	}
	f.err = mailbox.ErrOrganizeUncertain
	if _, err = h.OrganizeMessage(context.Background(), request); connect.CodeOf(err) != connect.CodeUnavailable || f.calls != 2 {
		t.Fatalf("uncertain %v", err)
	}
	f.err = mailbox.ErrOrganizeDenied
	if _, err = h.OrganizeMessage(context.Background(), request); connect.CodeOf(err) != connect.CodePermissionDenied || f.calls != 3 {
		t.Fatalf("denied %v", err)
	}
}
