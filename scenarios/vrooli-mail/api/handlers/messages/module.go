package messages

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"
	"github.com/vrooli/api-core/database"
	messagesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	messagesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages/messages_v1connect"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/module"
)

var internetMessageID = regexp.MustCompile("^<[A-Za-z0-9.!#$%&'*+\\-/=?^_`{|}~]+@[A-Za-z0-9.-]+>$")

// Header matches are untrusted indications, not verified replies. Ignore sent
// messages and drafts, and match whole tokens instead of arbitrary substrings.
func referencesMessage(m gmail.Message, id string) bool {
	return gmail.PossibleReplyTo(m, id)
}

type Handler struct{ Service mailbox.ReadService }

var _ messagesconnect.MessagesServiceHandler = Handler{}

func Module(db *database.RoutedDB, resolver accounts.BindingResolver) module.Module {
	service := mailbox.ReadService{DB: db, Grants: accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: resolver}, Now: time.Now}
	path, handler := messagesconnect.NewMessagesServiceHandler(Handler{Service: service})
	return module.Module{Name: "messages", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "messages_list", Path: messagesconnect.MessagesServiceListMessagesProcedure, Method: "POST", Summary: "List cached messages", Description: "Lists authorized account-scoped captured messages with unknown coverage.", Category: "messages"},
	{ID: "messages_get", Path: messagesconnect.MessagesServiceGetMessageProcedure, Method: "POST", Summary: "Get a cached message", Description: "Retrieves an authorized untrusted MIME message.", Category: "messages"},
}

func summary(item mailbox.CapturedMessage) *messagesv1.MessageSummary {
	m := item.Message
	subject, sender := "", ""
	if m.Payload != nil {
		for _, h := range m.Payload.Headers {
			if strings.EqualFold(h.Name, "subject") && subject == "" {
				subject = h.Value
			}
			if strings.EqualFold(h.Name, "from") && sender == "" {
				sender = h.Value
			}
		}
	}
	return &messagesv1.MessageSummary{AccountId: item.AccountID, MessageId: m.ID, ThreadId: m.ThreadID, Subject: subject, Sender: sender, Snippet: m.Snippet, LabelIds: m.LabelIDs, ProviderInternalDate: m.InternalDate, CapturedUnixMs: item.CapturedUnixMS}
}
func mimePart(part *gmail.MessagePart, depth int, count *int) (*messagesv1.MimePart, error) {
	if part == nil || depth > 50 || *count >= 10000 {
		return nil, errors.New("MIME structure unavailable")
	}
	*count++
	out := &messagesv1.MimePart{PartId: part.PartID, MimeType: part.MimeType, Filename: part.Filename, BodyBase64Url: part.Body.Data, AttachmentId: part.Body.AttachmentID, SizeBytes: part.Body.Size}
	for _, h := range part.Headers {
		out.Headers = append(out.Headers, &messagesv1.Header{Name: h.Name, Value: h.Value})
	}
	for i := range part.Parts {
		child, err := mimePart(&part.Parts[i], depth+1, count)
		if err != nil {
			return nil, err
		}
		out.Parts = append(out.Parts, child)
	}
	return out, nil
}
func messageErr(err error) error {
	if errors.Is(err, mailbox.ErrInvalid) {
		return connect.NewError(connect.CodeInvalidArgument, errors.New("invalid message request"))
	}
	return connect.NewError(connect.CodePermissionDenied, errors.New("message unavailable"))
}
func (h Handler) ListMessages(ctx context.Context, req *connect.Request[messagesv1.ListMessagesRequest]) (*connect.Response[messagesv1.ListMessagesResponse], error) {
	query := strings.TrimSpace(req.Msg.GetQuery())
	if len(query) > 256 || !utf8.ValidString(query) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid search query"))
	}
	reference := req.Msg.GetReferencesMessageId()
	if reference != "" && (req.Msg.GetThreadId() == "" || len(reference) > 256 || !internetMessageID.MatchString(reference)) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid thread reference"))
	}
	limit := int(req.Msg.GetLimit())
	if limit == 0 {
		limit = 25
	}
	var cursor *mailbox.MessageCursor
	if c := req.Msg.GetCursor(); c != nil {
		cursor = &mailbox.MessageCursor{CapturedUnixMS: c.GetCapturedUnixMs(), ID: c.GetMessageId()}
	}
	var page mailbox.MessagePage
	var err error
	if req.Msg.GetLabelId() != "" {
		page, err = h.Service.ListFiltered(ctx, req.Msg.GetAccountId(), req.Msg.GetThreadId(), req.Msg.GetLabelId(), limit, cursor)
	} else if req.Msg.GetThreadId() != "" {
		page, err = h.Service.ListThread(ctx, req.Msg.GetAccountId(), req.Msg.GetThreadId(), limit, cursor)
	} else {
		page, err = h.Service.List(ctx, req.Msg.GetAccountId(), limit, cursor)
	}
	if err != nil {
		return nil, messageErr(err)
	}
	out := &messagesv1.ListMessagesResponse{CaptureCoverage: "unknown"}
	for _, item := range page.Messages {
		if reference != "" && !referencesMessage(item.Message, reference) {
			continue
		}
		if query != "" && !mailbox.MatchesCaptured(item.Message, query) {
			continue
		}
		out.Messages = append(out.Messages, summary(item))
	}
	if page.Next != nil {
		out.Next = &messagesv1.Cursor{CapturedUnixMs: page.Next.CapturedUnixMS, MessageId: page.Next.ID}
	}
	return connect.NewResponse(out), nil
}
func (h Handler) GetMessage(ctx context.Context, req *connect.Request[messagesv1.GetMessageRequest]) (*connect.Response[messagesv1.GetMessageResponse], error) {
	item, err := h.Service.Get(ctx, req.Msg.GetAccountId(), req.Msg.GetMessageId())
	if err != nil {
		return nil, messageErr(err)
	}
	count := 0
	part, err := mimePart(item.Message.Payload, 0, &count)
	if err != nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("message content unavailable"))
	}
	return connect.NewResponse(&messagesv1.GetMessageResponse{Message: &messagesv1.Message{Summary: summary(item), Payload: part}}), nil
}
