package messages

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	messagesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	messagesconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages/messages_v1connect"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

type grantFixture struct{}
type attachmentProvider struct{ calls int }

func TestSummaryDecodesInternationalHeadersAndKeepsUnknownSource(t *testing.T) {
	item := mailbox.CapturedMessage{AccountID: "a", Message: gmail.Message{ID: "id", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "From", Value: "=?UTF-8?B?5pel5pys?= <sender@example.test>"}, {Name: "Subject", Value: "=?windows-1252?Q?caf=E9?="}}}}}
	got := summary(item)
	if got.Subject != "café" || got.Sender != "日本 <sender@example.test>" {
		t.Fatalf("summary %+v", got)
	}
	item.Message.Payload.Headers[1].Value = "=?unknown?Q?value?="
	if got = summary(item); got.Subject != "=?unknown?Q?value?=" {
		t.Fatalf("unsupported source disappeared: %+v", got)
	}
}

func (f *attachmentProvider) GetAttachment(_ context.Context, binding, message, attachment string) ([]byte, error) {
	f.calls++
	if binding != "ba" || message != "id" || attachment != "part" {
		return nil, mailbox.ErrMessageDenied
	}
	return []byte("hello"), nil
}

func TestReferenceCandidatesRequireExactHeaderAndExcludeSentOrDraft(t *testing.T) {
	original := "<original@example.test>"
	for _, tc := range []struct {
		name          string
		labels        []string
		header, value string
		want          bool
	}{
		{"direct", nil, "In-Reply-To", original, true},
		{"chain", nil, "references", "<prior@example.test>\r\n\t" + original, true},
		{"substring", nil, "References", "<prefixoriginal@example.test>", false},
		{"subject only", nil, "Subject", original, false},
		{"sent", []string{"SENT"}, "References", original, false},
		{"draft", []string{"DRAFT"}, "References", original, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := gmail.Message{LabelIDs: tc.labels, Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: tc.header, Value: tc.value}}}}
			if got := referencesMessage(m, original); got != tc.want {
				t.Fatalf("got %t want %t", got, tc.want)
			}
		})
	}
}

func (grantFixture) CanRead(_ context.Context, _ identity.Principal, id string) (bool, error) {
	return id == "a", nil
}
func TestMessageTransportEnforcesAccountAndReturnsUntrustedMIME(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), mailbox.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','pa','ba','a','a@example.test'); INSERT INTO mail_accounts VALUES ('b','gmail','pb','bb','b','b@example.test')`); err != nil {
		t.Fatal(err)
	}
	for _, account := range []string{"a", "b"} {
		m := gmail.Message{ID: "id", ThreadID: "thread", Snippet: "<script>untrusted</script>", Payload: &gmail.MessagePart{MimeType: "text/html", Headers: []gmail.MessageHeader{{Name: "Subject", Value: "Hello"}}, Body: gmail.PartBody{Data: "PGI-aGk8L2I-"}, Parts: []gmail.MessagePart{{Filename: "note.txt", MimeType: "text/plain", Body: gmail.PartBody{AttachmentID: "part", Size: 5}}}}}
		raw, e := json.Marshal(m)
		if e != nil {
			t.Fatal(e)
		}
		if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, account, "id", "thread", "history", raw, 100, 1); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	service := mailbox.ReadService{DB: db, Grants: grantFixture{}, Now: func() time.Time { return now }}
	provider := &attachmentProvider{}
	attachments := &mailbox.AttachmentService{Messages: service, Accounts: accounts.NewSQLRepository(db), Provider: provider}
	_, handler := messagesconnect.NewMessagesServiceHandler(Handler{Service: service, Attachments: attachments})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Fixture-Human") == "yes" {
			r = r.WithContext(identity.WithPrincipal(r.Context(), p))
		}
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	client := messagesconnect.NewMessagesServiceClient(server.Client(), server.URL)
	ctx := context.Background()
	attachment := connect.NewRequest(&messagesv1.GetAttachmentRequest{AccountId: "a", MessageId: "id", AttachmentId: "part"})
	if _, err = client.GetAttachment(ctx, attachment); connect.CodeOf(err) != connect.CodePermissionDenied || provider.calls != 0 {
		t.Fatalf("anonymous attachment %v", err)
	}
	attachment.Header().Set("X-Fixture-Human", "yes")
	fetched, err := client.GetAttachment(ctx, attachment)
	if err != nil || string(fetched.Msg.Content) != "hello" || fetched.Msg.Filename != "note.txt" {
		t.Fatalf("attachment %+v %v", fetched, err)
	}
	attachment.Msg.AttachmentId = "other"
	if _, err = client.GetAttachment(ctx, attachment); connect.CodeOf(err) != connect.CodePermissionDenied || provider.calls != 1 {
		t.Fatalf("unreferenced attachment %v", err)
	}
	if _, err = client.GetMessage(ctx, connect.NewRequest(&messagesv1.GetMessageRequest{AccountId: "a", MessageId: "id"})); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("anonymous %v", err)
	}
	wrong := connect.NewRequest(&messagesv1.GetMessageRequest{AccountId: "b", MessageId: "id"})
	wrong.Header().Set("X-Fixture-Human", "yes")
	if _, err = client.GetMessage(ctx, wrong); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross-account %v", err)
	}
	list := connect.NewRequest(&messagesv1.ListMessagesRequest{AccountId: "a"})
	list.Header().Set("X-Fixture-Human", "yes")
	response, err := client.ListMessages(ctx, list)
	if err != nil || len(response.Msg.Messages) != 1 || response.Msg.Messages[0].Subject != "Hello" || response.Msg.CaptureCoverage != "unknown" {
		t.Fatalf("list %+v %v", response, err)
	}
	get := connect.NewRequest(&messagesv1.GetMessageRequest{AccountId: "a", MessageId: "id"})
	get.Header().Set("X-Fixture-Human", "yes")
	result, err := client.GetMessage(ctx, get)
	if err != nil || result.Msg.Message.Payload.MimeType != "text/html" || result.Msg.Message.Payload.BodyBase64Url != "PGI-aGk8L2I-" || result.Msg.Message.HtmlText != "hi" {
		t.Fatalf("get %+v %v", result, err)
	}
	latin := []byte{'c', 'a', 'f', 0xe9}
	encoded := gmail.Message{ID: "encoded", ThreadID: "thread", Payload: &gmail.MessagePart{MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "Content-Type", Value: "text/plain; charset=windows-1252"}}, Body: gmail.PartBody{Data: base64.RawURLEncoding.EncodeToString(latin), Size: int64(len(latin))}}}
	raw, err := json.Marshal(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, "a", "encoded", "thread", "history", raw, 101, 1); err != nil {
		t.Fatal(err)
	}
	decodedReq := connect.NewRequest(&messagesv1.GetMessageRequest{AccountId: "a", MessageId: "encoded"})
	decodedReq.Header().Set("X-Fixture-Human", "yes")
	decoded, err := client.GetMessage(ctx, decodedReq)
	if err != nil || !decoded.Msg.Message.PlainTextAvailable || decoded.Msg.Message.PlainText != "café" {
		t.Fatalf("decoded %+v err=%v", decoded, err)
	}
	if _, err = db.Exec(`DELETE FROM mail_captured_messages WHERE account_id='a' AND provider_message_id='encoded'`); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct{ id, thread string }{{"reply", "thread"}, {"unrelated", "other"}} {
		data, e := json.Marshal(gmail.Message{ID: item.id, ThreadID: item.thread, Payload: &gmail.MessagePart{MimeType: "text/plain"}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, "a", item.id, item.thread, "history", data, 100, 1); e != nil {
			t.Fatal(e)
		}
	}
	thread := connect.NewRequest(&messagesv1.ListMessagesRequest{AccountId: "a", ThreadId: "thread", Limit: 1})
	thread.Header().Set("X-Fixture-Human", "yes")
	page, err := client.ListMessages(ctx, thread)
	if err != nil || len(page.Msg.Messages) != 1 || page.Msg.Messages[0].MessageId != "id" || page.Msg.Next == nil || page.Msg.CaptureCoverage != "unknown" {
		t.Fatalf("thread first %+v %v", page, err)
	}
	thread.Msg.Cursor = page.Msg.Next
	page, err = client.ListMessages(ctx, thread)
	if err != nil || len(page.Msg.Messages) != 1 || page.Msg.Messages[0].MessageId != "reply" || page.Msg.Next != nil {
		t.Fatalf("thread next %+v %v", page, err)
	}
	// A filtered page may be empty while a cursor still advances through the
	// captured thread. Matching later pages must not be silently lost.
	data, e := json.Marshal(gmail.Message{ID: "reply", ThreadID: "thread", Payload: &gmail.MessagePart{MimeType: "text/plain", Headers: []gmail.MessageHeader{{Name: "In-Reply-To", Value: "<original@example.test>"}}}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='a' AND provider_message_id='reply'`, data); e != nil {
		t.Fatal(e)
	}
	thread.Msg.Cursor = nil
	thread.Msg.ReferencesMessageId = "<original@example.test>"
	page, err = client.ListMessages(ctx, thread)
	if err != nil || len(page.Msg.Messages) != 0 || page.Msg.Next == nil {
		t.Fatalf("empty candidate page %+v %v", page, err)
	}
	thread.Msg.Cursor = page.Msg.Next
	page, err = client.ListMessages(ctx, thread)
	if err != nil || len(page.Msg.Messages) != 1 || page.Msg.Messages[0].MessageId != "reply" {
		t.Fatalf("candidate page %+v %v", page, err)
	}
	for _, item := range []struct{ id, thread, label string }{{"id", "thread", "INBOX"}, {"reply", "thread", "SENT"}, {"unrelated", "other", "INBOX"}} {
		encoded, e := json.Marshal(gmail.Message{ID: item.id, ThreadID: item.thread, LabelIDs: []string{item.label}, Payload: &gmail.MessagePart{MimeType: "text/plain"}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='a' AND provider_message_id=?`, encoded, item.id); e != nil {
			t.Fatal(e)
		}
	}
	inbox := connect.NewRequest(&messagesv1.ListMessagesRequest{AccountId: "a", LabelId: "INBOX", Limit: 1})
	inbox.Header().Set("X-Fixture-Human", "yes")
	filtered, err := client.ListMessages(ctx, inbox)
	if err != nil || len(filtered.Msg.Messages) != 1 || filtered.Msg.Messages[0].MessageId != "id" || filtered.Msg.Next == nil {
		t.Fatalf("inbox first %+v %v", filtered, err)
	}
	inbox.Msg.Cursor = filtered.Msg.Next
	filtered, err = client.ListMessages(ctx, inbox)
	if err != nil || len(filtered.Msg.Messages) != 1 || filtered.Msg.Messages[0].MessageId != "unrelated" || filtered.Msg.Next != nil {
		t.Fatalf("inbox second %+v %v", filtered, err)
	}
	inbox.Msg.Cursor = nil
	inbox.Msg.ThreadId = "thread"
	filtered, err = client.ListMessages(ctx, inbox)
	if err != nil || len(filtered.Msg.Messages) != 1 || filtered.Msg.Messages[0].MessageId != "id" || filtered.Msg.Next != nil {
		t.Fatalf("thread inbox %+v %v", filtered, err)
	}
	searchBody, e := json.Marshal(gmail.Message{ID: "unrelated", ThreadID: "other", LabelIDs: []string{"INBOX"}, Payload: &gmail.MessagePart{MimeType: "text/plain", Body: gmail.PartBody{Data: "bmVlZGxl"}}})
	if e != nil {
		t.Fatal(e)
	}
	if _, e = db.Exec(`UPDATE mail_captured_messages SET payload_json=? WHERE account_id='a' AND provider_message_id='unrelated'`, searchBody); e != nil {
		t.Fatal(e)
	}
	inbox.Msg.ThreadId = ""
	inbox.Msg.Query = "needle"
	filtered, err = client.ListMessages(ctx, inbox)
	if err != nil || len(filtered.Msg.Messages) != 1 || filtered.Msg.Messages[0].MessageId != "unrelated" || filtered.Msg.Next != nil {
		t.Fatalf("bounded search %+v %v", filtered, err)
	}

	thread.Msg.AccountId = "b"
	if _, err = client.ListMessages(ctx, thread); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross-account thread %v", err)
	}
}
