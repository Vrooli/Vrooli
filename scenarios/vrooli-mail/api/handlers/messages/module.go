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
	"vrooli-mail/internal/mailtext"
	"vrooli-mail/internal/module"
)

var internetMessageID = regexp.MustCompile("^<[A-Za-z0-9.!#$%&'*+\\-/=?^_`{|}~]+@[A-Za-z0-9.-]+>$")

// Header matches are untrusted indications, not verified replies. Ignore sent
// messages and drafts, and match whole tokens instead of arbitrary substrings.
func referencesMessage(m gmail.Message, id string) bool {
	return gmail.PossibleReplyTo(m, id)
}

type Handler struct {
	Service     mailbox.ReadService
	Attachments *mailbox.AttachmentService
	Organizer   MessageOrganizer
	Semantic    *mailbox.SemanticSearch
	Codes       mailbox.VerificationCodeService
}

var _ messagesconnect.MessagesServiceHandler = Handler{}

func Module(db *database.RoutedDB, resolver accounts.BindingResolver) module.Module {
	return ModuleWithAttachments(db, resolver, nil)
}

type MessageOrganizer interface {
	Modify(context.Context, string, string, string) (gmail.ModifyReceipt, error)
}

func ModuleWithAttachments(db *database.RoutedDB, resolver accounts.BindingResolver, provider mailbox.AttachmentReader) module.Module {
	return ModuleWithOrganization(db, resolver, provider, nil)
}
func ModuleWithOrganization(db *database.RoutedDB, resolver accounts.BindingResolver, provider mailbox.AttachmentReader, modifier mailbox.MessageModifier) module.Module {
	grants := accounts.BindingAwareGrants{Local: accounts.NewSQLGrantReader(db), DB: db, Bindings: resolver}
	return ModuleWithPolicy(db, resolver, provider, modifier, grants)
}
func ModuleWithPolicy(db *database.RoutedDB, resolver accounts.BindingResolver, provider mailbox.AttachmentReader, modifier mailbox.MessageModifier, grants accounts.BindingAwareGrants) module.Module {
	service := mailbox.ReadService{DB: db, Grants: grants, Now: time.Now}
	attachments := &mailbox.AttachmentService{Messages: service, Accounts: accounts.NewSQLRepository(db), Provider: provider}
	semantic := &mailbox.SemanticSearch{Messages: service, Embedder: mailbox.NewGatewaySemanticEmbedder()}
	organizer := mailbox.Organizer{DB: db, Messages: service, Accounts: accounts.NewSQLRepository(db), Grants: service.Grants, Bindings: resolver, Provider: modifier, Now: time.Now}
	codes := mailbox.VerificationCodeService{DB: db, Grants: grants, Allow: mailbox.CodePolicyFunc(grants.CodesAllowed), Now: time.Now}
	path, handler := messagesconnect.NewMessagesServiceHandler(Handler{Service: service, Attachments: attachments, Organizer: organizer, Semantic: semantic, Codes: codes})
	return module.Module{Name: "messages", Mount: func(r *mux.Router) { connectx.RegisterServices(r, connectx.ServiceMount{Path: path, Handler: handler}) }, Endpoints: Endpoints}
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "messages_wait_verification_code", Path: messagesconnect.MessagesServiceWaitForVerificationCodeProcedure, Method: "POST", Summary: "Wait for a recent verification code", Description: "Searches recent captured mail for a sign-in or confirmation code under the separate code permission; returns only bounded code metadata.", Category: "messages"},
	{ID: "messages_semantic_search", Path: messagesconnect.MessagesServiceSemanticSearchProcedure, Method: "POST", Summary: "Search captured mail by meaning", Description: "Ranks one authorized capture page using local-only embeddings; ranking and coverage are page-limited.", Category: "messages"},
	{ID: "messages_list", Path: messagesconnect.MessagesServiceListMessagesProcedure, Method: "POST", Summary: "List cached messages", Description: "Lists authorized account-scoped captured messages with unknown coverage.", Category: "messages"},
	{ID: "messages_get", Path: messagesconnect.MessagesServiceGetMessageProcedure, Method: "POST", Summary: "Get a cached message", Description: "Retrieves an authorized untrusted MIME message.", Category: "messages"},
	{ID: "messages_organize", Path: messagesconnect.MessagesServiceOrganizeMessageProcedure, Method: "POST", Summary: "Organize a captured message", Description: "Applies a reversible provider action for the authorized owner; synchronization refreshes the capture.", Category: "messages"},
	{ID: "messages_get_attachment", Path: messagesconnect.MessagesServiceGetAttachmentProcedure, Method: "POST", Summary: "Get a captured message attachment", Description: "Retrieves an authorized untrusted attachment referenced by a captured message.", Category: "messages"},
}

func (h Handler) WaitForVerificationCode(ctx context.Context, req *connect.Request[messagesv1.WaitForVerificationCodeRequest]) (*connect.Response[messagesv1.WaitForVerificationCodeResponse], error) {
	result, err := h.Codes.Wait(ctx, req.Msg.GetAccountId(), req.Msg.GetSenderQuery(), req.Msg.GetPurpose(), req.Msg.GetSinceUnix(), int(req.Msg.GetTimeoutSeconds()), req.Msg.GetExcludeCode())
	if errors.Is(err, mailbox.ErrInvalid) {
		return nil, connect.NewError(connect.CodeInvalidArgument, errors.New("invalid verification code request"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("verification code unavailable"))
	}
	return connect.NewResponse(&messagesv1.WaitForVerificationCodeResponse{
		Found: result.Found, AccountId: result.AccountID, MessageId: result.MessageID, ThreadId: result.ThreadID,
		Code: result.Code, Sender: result.Sender, Subject: result.Subject, ReceivedUnix: result.ReceivedAt, SearchScope: result.SearchScope,
	}), nil
}

func (h Handler) SemanticSearch(ctx context.Context, req *connect.Request[messagesv1.SemanticSearchRequest]) (*connect.Response[messagesv1.SemanticSearchResponse], error) {
	if h.Semantic == nil {
		return nil, connect.NewError(connect.CodeUnavailable, mailbox.ErrSemanticUnavailable)
	}
	limit := int(req.Msg.GetLimit())
	if limit == 0 {
		limit = 20
	}
	var cursor *mailbox.MessageCursor
	if c := req.Msg.GetCursor(); c != nil {
		cursor = &mailbox.MessageCursor{CapturedUnixMS: c.GetCapturedUnixMs(), ID: c.GetMessageId()}
	}
	page, err := h.Semantic.Search(ctx, req.Msg.GetAccountId(), req.Msg.GetQuery(), limit, cursor)
	if errors.Is(err, mailbox.ErrSemanticUnavailable) {
		return nil, connect.NewError(connect.CodeUnavailable, mailbox.ErrSemanticUnavailable)
	}
	if err != nil {
		return nil, messageErr(err)
	}
	out := &messagesv1.SemanticSearchResponse{RankScope: "capture_page", CaptureCoverage: "unknown"}
	for _, hit := range page.Hits {
		out.Hits = append(out.Hits, &messagesv1.SemanticHit{Message: summary(hit.Message), Score: hit.Score})
	}
	if page.Next != nil {
		out.Next = &messagesv1.Cursor{CapturedUnixMs: page.Next.CapturedUnixMS, MessageId: page.Next.ID}
	}
	return connect.NewResponse(out), nil
}

func (h Handler) OrganizeMessage(ctx context.Context, req *connect.Request[messagesv1.OrganizeMessageRequest]) (*connect.Response[messagesv1.OrganizeMessageResponse], error) {
	if h.Organizer == nil {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("mail organization unavailable"))
	}
	receipt, err := h.Organizer.Modify(ctx, req.Msg.GetAccountId(), req.Msg.GetMessageId(), req.Msg.GetAction())
	if errors.Is(err, mailbox.ErrOrganizeUncertain) {
		return nil, connect.NewError(connect.CodeUnavailable, errors.New("mail organization outcome unknown; synchronize before retrying"))
	}
	if err != nil {
		return nil, connect.NewError(connect.CodePermissionDenied, errors.New("mail organization unavailable"))
	}
	return connect.NewResponse(&messagesv1.OrganizeMessageResponse{MessageId: receipt.MessageID, LabelIds: receipt.LabelIDs, CaptureRefreshRequired: true}), nil
}

func (h Handler) GetAttachment(ctx context.Context, req *connect.Request[messagesv1.GetAttachmentRequest]) (*connect.Response[messagesv1.GetAttachmentResponse], error) {
	if h.Attachments == nil {
		return nil, messageErr(mailbox.ErrMessageDenied)
	}
	item, err := h.Attachments.Get(ctx, req.Msg.GetAccountId(), req.Msg.GetMessageId(), req.Msg.GetAttachmentId())
	if err != nil {
		return nil, messageErr(err)
	}
	return connect.NewResponse(&messagesv1.GetAttachmentResponse{Filename: item.Filename, MediaType: item.MediaType, Content: item.Bytes}), nil
}

func summary(item mailbox.CapturedMessage) *messagesv1.MessageSummary {
	m := item.Message
	subject, sender := "", ""
	if m.Payload != nil {
		for _, h := range m.Payload.Headers {
			if strings.EqualFold(h.Name, "subject") && subject == "" {
				subject = displayHeader(h.Value)
			}
			if strings.EqualFold(h.Name, "from") && sender == "" {
				sender = displayHeader(h.Value)
			}
		}
	}
	return &messagesv1.MessageSummary{AccountId: item.AccountID, MessageId: m.ID, ThreadId: m.ThreadID, Subject: subject, Sender: sender, Snippet: m.Snippet, LabelIds: m.LabelIDs, ProviderInternalDate: m.InternalDate, CapturedUnixMs: item.CapturedUnixMS}
}
func displayHeader(value string) string {
	if decoded, ok := mailtext.DecodeHeader(value); ok {
		return decoded
	}
	return value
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
	// Search inspects a bounded number of account-scoped capture pages. Each
	// page is independently authorized, and its remaining capacity prevents
	// matching rows from being skipped at a continuation boundary.
	scanPages := 1
	if query != "" {
		scanPages = 8
	}
	out := &messagesv1.ListMessagesResponse{CaptureCoverage: "unknown"}
	for scanned := 0; scanned < scanPages; scanned++ {
		remaining := limit - len(out.Messages)
		var page mailbox.MessagePage
		var err error
		if req.Msg.GetLabelId() != "" {
			page, err = h.Service.ListFiltered(ctx, req.Msg.GetAccountId(), req.Msg.GetThreadId(), req.Msg.GetLabelId(), remaining, cursor)
		} else if req.Msg.GetThreadId() != "" {
			page, err = h.Service.ListThread(ctx, req.Msg.GetAccountId(), req.Msg.GetThreadId(), remaining, cursor)
		} else {
			page, err = h.Service.List(ctx, req.Msg.GetAccountId(), remaining, cursor)
		}
		if err != nil {
			return nil, messageErr(err)
		}
		for _, item := range page.Messages {
			if reference != "" && !referencesMessage(item.Message, reference) {
				continue
			}
			entry := summary(item)
			if query != "" {
				match, ok := mailbox.MatchCaptured(item.Message, query)
				if !ok {
					continue
				}
				entry.MatchSource = match.Source
				entry.MatchPartPath = match.PartPath
			}
			out.Messages = append(out.Messages, entry)
		}
		cursor = page.Next
		if cursor == nil || len(out.Messages) >= limit {
			break
		}
	}
	if cursor != nil {
		out.Next = &messagesv1.Cursor{CapturedUnixMs: cursor.CapturedUnixMS, MessageId: cursor.ID}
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
	plain, plainAvailable := mailbox.PlainText(item.Message.Payload)
	htmlText := ""
	if !plainAvailable {
		htmlText, _ = mailbox.HTMLTextFallback(item.Message.Payload)
	}
	return connect.NewResponse(&messagesv1.GetMessageResponse{Message: &messagesv1.Message{Summary: summary(item), Payload: part, HtmlText: htmlText, PlainText: plain, PlainTextAvailable: plainAvailable}}), nil
}
