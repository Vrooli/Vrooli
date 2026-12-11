package messages

import (
	"context"
	"database/sql"
	"encoding/json"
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

type semanticEmbedFixture struct{}

func (semanticEmbedFixture) Embed(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i := range out {
		out[i] = []float64{1, 0}
	}
	return out, nil
}
func TestSemanticSearchReportsPageScopeAndRequiresAccountGrant(t *testing.T) {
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
	msg := gmail.Message{ID: "m", ThreadID: "t", Payload: &gmail.MessagePart{Headers: []gmail.MessageHeader{{Name: "Subject", Value: "synthetic"}}}}
	raw, _ := json.Marshal(msg)
	if _, err = db.Exec(`INSERT INTO mail_captured_messages VALUES ('a','m','t','h',?,100,1)`, raw); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	principal := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"vrooli-mail:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), principal)
	svc := mailbox.ReadService{DB: db, Grants: grantFixture{}, Now: func() time.Time { return now }}
	h := Handler{Semantic: &mailbox.SemanticSearch{Messages: svc, Embedder: semanticEmbedFixture{}}}
	req := connect.NewRequest(&pb.SemanticSearchRequest{AccountId: "a", Query: "find synthetic", Limit: 2})
	response, err := h.SemanticSearch(ctx, req)
	if err != nil || len(response.Msg.Hits) != 1 || response.Msg.Hits[0].Message.MessageId != "m" || response.Msg.RankScope != "capture_page" || response.Msg.CaptureCoverage != "unknown" {
		t.Fatalf("response %+v %v", response, err)
	}
	req.Msg.AccountId = "b"
	if _, err = h.SemanticSearch(ctx, req); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("wrong account %v", err)
	}
}
