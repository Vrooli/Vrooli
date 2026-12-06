package drafts

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
	"vrooli-mail/internal/accounts"
)

func TestServiceDerivesOwnerAndRequiresAccountGrant(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	for _, schema := range []string{accounts.Schema(), Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	if err = accounts.NewSQLRepository(db).Create(context.Background(), accounts.Account{ID: "account-a", Provider: "gmail", ProviderAccountID: "one", BindingID: "binding"}); err != nil {
		t.Fatal(err)
	}
	human := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Source: identity.SourceScenarioAuthenticator, Issuer: "issuer", Verified: true, Scopes: []string{"vrooli-mail:write"}}
	ctx := func(p identity.Principal) context.Context { return identity.WithPrincipal(context.Background(), p) }
	service := Service{Repository: NewSQLRepository(db), Grants: accounts.NewSQLGrantReader(db)}
	draft, err := service.Create(ctx(human), "", "draft", Content{TextBody: "unfinished"})
	if err != nil || draft.Scope.OwnerSubject != "owner" {
		t.Fatalf("create %+v %v", draft, err)
	}
	if _, err = service.Assign(ctx(human), "draft", 1, "account-a"); !errors.Is(err, ErrDenied) {
		t.Fatalf("assigned without grant: %v", err)
	}
	if _, err = db.Exec(`INSERT INTO mail_account_draft_grants VALUES (?,?,?,?,?,?,?)`, "account-a", "owner", string(human.Kind), string(human.Source), human.Issuer, human.Subject, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	draft, err = service.Assign(ctx(human), "draft", 1, "account-a")
	if err != nil || draft.Scope.AccountID != "account-a" {
		t.Fatalf("assign %+v %v", draft, err)
	}
	if _, err = service.Save(ctx(human), "account-a", "draft", draft.Revision, Content{AttachmentRefs: []string{"unknown"}}); !errors.Is(err, ErrDenied) {
		t.Fatalf("unverified attachment: %v", err)
	}
	blobs := blobstore.NewMemoryBlobStore()
	attachments := &AttachmentStore{Repository: NewSQLRepository(db), Blobs: func(context.Context) (blobstore.BlobStore, error) { return blobs, nil }}
	service.Attachments, service.AttachmentStorage = attachments, attachments
	if _, err = service.UploadAttachment(ctx(human), "account-b", "file.txt", "text/plain", []byte("test")); !errors.Is(err, ErrDenied) {
		t.Fatalf("upload without account grant: %v", err)
	}
	item, err := service.UploadAttachment(ctx(human), "account-a", "file.txt", "text/plain", []byte("test"))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	if _, err = service.Save(ctx(human), "account-a", "draft", draft.Revision, Content{AttachmentRefs: []string{item.Ref}}); err != nil {
		t.Fatalf("save authorized ref: %v", err)
	}
	other := human
	other.Subject = "other"
	if _, err = service.Get(ctx(other), "account-a", "draft"); !errors.Is(err, ErrDenied) {
		t.Fatalf("other owner: %v", err)
	}
	if _, err = service.Get(ctx(human), "account-b", "draft"); !errors.Is(err, ErrDenied) {
		t.Fatalf("other account: %v", err)
	}
	agent := human
	agent.Kind = identity.ActorAgent
	agent.Subject = "agent"
	agent.Owner = "owner"
	if _, err = service.Create(ctx(agent), "", "agent-unassigned", Content{}); !errors.Is(err, ErrDenied) {
		t.Fatalf("agent unassigned: %v", err)
	}
	if _, err = service.Get(ctx(agent), "account-a", "draft"); !errors.Is(err, ErrDenied) {
		t.Fatalf("agent without object grant: %v", err)
	}
	if _, err = db.Exec(`INSERT INTO mail_account_draft_grants VALUES (?,?,?,?,?,?,?)`, "account-a", "owner", string(agent.Kind), string(agent.Source), agent.Issuer, agent.Subject, time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Get(ctx(agent), "account-a", "draft"); !errors.Is(err, ErrDenied) {
		t.Fatalf("stale Mail-specific agent grant accepted: %v", err)
	}
	if _, err = db.Exec(`DELETE FROM mail_account_draft_grants`); err != nil {
		t.Fatal(err)
	}
	if _, err = service.Get(ctx(human), "account-a", "draft"); !errors.Is(err, ErrDenied) {
		t.Fatalf("revoked: %v", err)
	}
}
