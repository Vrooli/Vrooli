package messages

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/identity"
	pb "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/gmail"
	"vrooli-mail/internal/mailbox"
)

type searchRevokingGrant struct{ calls int }

func (g *searchRevokingGrant) CanRead(_ context.Context, _ identity.Principal, _ string) (bool, error) {
	g.calls++
	return g.calls <= 2, nil
}
func TestSearchScansBoundedPagesWithoutSkippingOrCrossingAccounts(t *testing.T) {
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
	if _, err = db.Exec(`INSERT INTO mail_accounts VALUES ('a','gmail','pa','ba','a','a@example.test'),('b','gmail','pb','bb','b','b@example.test')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("m%02d", i)
		snippet := "unrelated"
		if i == 9 || i == 11 {
			snippet = "needle"
		}
		m := gmail.Message{ID: id, ThreadID: "thread", Snippet: snippet, Payload: &gmail.MessagePart{MimeType: "text/plain"}}
		raw, _ := json.Marshal(m)
		if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, "a", id, "thread", "history", raw, 100, 1); err != nil {
			t.Fatal(err)
		}
	}
	secret, _ := json.Marshal(gmail.Message{ID: "m00", ThreadID: "thread", Snippet: "needle other account", Payload: &gmail.MessagePart{MimeType: "text/plain"}})
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES (?,?,?,?,?,?,?)`, "b", "m00", "thread", "history", secret, 100, 1); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	h := Handler{Service: mailbox.ReadService{DB: db, Grants: grantFixture{}, Now: func() time.Time { return now }}}
	req := connect.NewRequest(&pb.ListMessagesRequest{AccountId: "a", Limit: 1, Query: "needle"})
	first, err := h.ListMessages(ctx, req)
	if err != nil || len(first.Msg.Messages) != 0 || first.Msg.Next.GetMessageId() != "m07" {
		t.Fatalf("bounded first %+v %v", first, err)
	}
	req.Msg.Cursor = first.Msg.Next
	second, err := h.ListMessages(ctx, req)
	if err != nil || len(second.Msg.Messages) != 1 || second.Msg.Messages[0].MessageId != "m09" || second.Msg.Messages[0].MatchSource != "snippet" || second.Msg.Next == nil {
		t.Fatalf("second %+v %v", second, err)
	}
	req.Msg.Cursor = second.Msg.Next
	third, err := h.ListMessages(ctx, req)
	if err != nil || len(third.Msg.Messages) != 1 || third.Msg.Messages[0].MessageId != "m11" || third.Msg.Next != nil {
		t.Fatalf("third %+v %v", third, err)
	}
	// The grant is checked on every page; a revocation cannot return earlier hits.
	grant := &searchRevokingGrant{}
	h.Service.Grants = grant
	req.Msg.Cursor = nil
	if _, err = h.ListMessages(ctx, req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("revocation during scan: %v", err)
	}
	h.Service.Grants = grantFixture{}
	req.Msg.AccountId = "b"
	req.Msg.Cursor = nil
	if _, err = h.ListMessages(ctx, req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("cross account: %v", err)
	}
}
