package communication

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
	"vrooli-mail/internal/drafts"
)

func TestDraftLinkIsImmutableAndRequiresCurrentScopedRevision(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "links.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, schema := range []string{Schema(), drafts.Schema()} {
		if _, err = db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	scope := ProposalScope{OwnerSubject: "owner", AccountID: "account"}
	repo := drafts.NewSQLRepository(db)
	d, err := repo.Create(ctx, drafts.Scope{OwnerSubject: "owner", AccountID: "account"}, "draft", drafts.Content{Sender: "from@example.test", To: []string{"to@example.test"}, Subject: "Subject", TextBody: "Body"})
	if err != nil {
		t.Fatal(err)
	}
	links := NewSQLDraftLinks(db)
	link := DraftLink{DraftID: d.ID, Revision: d.Revision, Digest: strings.Repeat("a", 64)}
	if _, err = db.Exec(`INSERT INTO mail_communication_proposals (proposal_id,owner_subject,account_id,idempotency_key,request_bytes,status) VALUES ('legacy','owner','account','legacy-key',X'00','reserved')`); err != nil {
		t.Fatal(err)
	}
	if err = links.Link(ctx, scope, "legacy", link); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("legacy proposal gained new link: %v", err)
	}
	if err = links.Link(ctx, scope, "proposal", link); err != nil {
		t.Fatal(err)
	}
	if err = links.Link(ctx, scope, "proposal", link); err != nil {
		t.Fatalf("retry %v", err)
	}
	changed := link
	changed.Digest = strings.Repeat("b", 64)
	if err = links.Link(ctx, scope, "proposal", changed); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("changed link %v", err)
	}
	if _, err = links.Get(ctx, ProposalScope{OwnerSubject: "other", AccountID: "account"}, "proposal"); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("other owner %v", err)
	}
	d.Content.Subject = "Changed"
	if _, err = repo.Save(ctx, d.Scope, d.ID, d.Revision, d.Content); err != nil {
		t.Fatal(err)
	}
	if err = links.Link(ctx, scope, "proposal", link); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("stale revision %v", err)
	}
	if err = links.Link(ctx, scope, "new-proposal", link); !errors.Is(err, ErrProposalConflict) {
		t.Fatalf("new link to stale revision %v", err)
	}
}
