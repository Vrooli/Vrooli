package drafts

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

type concurrentSaveDB struct {
	*sql.DB
	intervened bool
}

func (d *concurrentSaveDB) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	result, err := d.DB.ExecContext(ctx, query, args...)
	if err == nil && !d.intervened && strings.HasPrefix(query, "UPDATE mail_drafts SET content=") {
		d.intervened = true
		_, err = d.DB.ExecContext(ctx, `UPDATE mail_drafts SET content=?,revision=revision+1 WHERE id=?`, `{"text_body":"other editor"}`, "draft")
	}
	return result, err
}

func TestSaveReceiptDescribesItsOwnCommittedRevision(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	scope := Scope{OwnerSubject: "owner"}
	if _, err = NewSQLRepository(db).Create(ctx, scope, "draft", Content{}); err != nil {
		t.Fatal(err)
	}
	tracing := &concurrentSaveDB{DB: db}
	repo := NewSQLRepository(tracing)
	receipt, err := repo.Save(ctx, scope, "draft", 1, Content{TextBody: "my edits"})
	if err != nil || !tracing.intervened || receipt.Revision != 2 || receipt.Content.TextBody != "my edits" {
		t.Fatalf("save receipt %+v, intervened=%v, err=%v", receipt, tracing.intervened, err)
	}
	current, err := repo.Get(ctx, scope, "draft")
	if err != nil || current.Revision != 3 || current.Content.TextBody != "other editor" {
		t.Fatalf("current draft %+v, err=%v", current, err)
	}
}

func TestLocalDraftRecoveryIsolationAndOptimisticConcurrency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "drafts.db")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		db.SetMaxOpenConns(1)
		if _, err = db.Exec(Schema()); err != nil {
			t.Fatal(err)
		}
		return db
	}
	ctx := context.Background()
	db := open()
	repo := NewSQLRepository(db)
	unassigned := Scope{OwnerSubject: "owner"}
	original, err := repo.Create(ctx, unassigned, "draft", Content{Subject: "A draft", TextBody: "first"})
	if err != nil || original.Revision != 1 {
		t.Fatalf("create %+v: %v", original, err)
	}
	retry, err := repo.Create(ctx, unassigned, "draft", Content{Subject: "A draft", TextBody: "first"})
	if err != nil || retry.Revision != original.Revision || retry.UpdatedUnixMS != original.UpdatedUnixMS {
		t.Fatalf("retry %+v: %v", retry, err)
	}
	if _, err = repo.Create(ctx, unassigned, "draft", Content{Subject: "Different"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("different terms: %v", err)
	}
	if _, err = repo.Create(ctx, Scope{OwnerSubject: "other"}, "draft", Content{Subject: "A draft", TextBody: "first"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-owner retry: %v", err)
	}
	if _, err = repo.Create(ctx, Scope{OwnerSubject: "owner", AccountID: "other"}, "draft", Content{Subject: "A draft", TextBody: "first"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross-account retry: %v", err)
	}
	if _, err = repo.Create(ctx, unassigned, "with-file", Content{AttachmentRefs: []string{"other-account/file"}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unassigned file: %v", err)
	}
	edited, err := repo.Save(ctx, unassigned, "draft", 1, Content{Subject: "A draft", TextBody: "unsent edits"})
	if err != nil || edited.Revision != 2 {
		t.Fatalf("save %+v: %v", edited, err)
	}
	if _, err = repo.Create(ctx, unassigned, "draft", Content{Subject: "A draft", TextBody: "first"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("retry after edit: %v", err)
	}
	if _, err = repo.Save(ctx, unassigned, "draft", 1, Content{TextBody: "stale write"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale write: %v", err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	defer db.Close()
	repo = NewSQLRepository(db)
	restored, err := repo.Get(ctx, unassigned, "draft")
	if err != nil || restored.Content.TextBody != "unsent edits" {
		t.Fatalf("recovery %+v: %v", restored, err)
	}
	if _, err = repo.Get(ctx, Scope{OwnerSubject: "other"}, "draft"); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross owner: %v", err)
	}
	assigned, err := repo.Assign(ctx, "owner", "draft", 2, "account-a")
	if err != nil || assigned.Scope.AccountID != "account-a" || assigned.Revision != 3 {
		t.Fatalf("assign %+v: %v", assigned, err)
	}
	if _, err = repo.Get(ctx, unassigned, "draft"); !errors.Is(err, ErrConflict) {
		t.Fatalf("unassigned access after move: %v", err)
	}
	if _, err = repo.Get(ctx, Scope{OwnerSubject: "owner", AccountID: "account-b"}, "draft"); !errors.Is(err, ErrConflict) {
		t.Fatalf("cross account: %v", err)
	}
	if _, err = repo.Assign(ctx, "owner", "draft", 3, "account-b"); !errors.Is(err, ErrConflict) {
		t.Fatalf("implicit rescope: %v", err)
	}
	discarded, err := repo.SetDiscarded(ctx, assigned.Scope, "draft", 3, true)
	if err != nil || !discarded.Discarded {
		t.Fatalf("discard %+v: %v", discarded, err)
	}
	if _, err = repo.Save(ctx, assigned.Scope, "draft", 4, Content{TextBody: "bad"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("save discarded: %v", err)
	}
	restored, err = repo.SetDiscarded(ctx, assigned.Scope, "draft", 4, false)
	if err != nil || restored.Discarded || restored.Content.TextBody != "unsent edits" {
		t.Fatalf("restore %+v: %v", restored, err)
	}
}

func TestConcurrentDraftCreateRetriesConverge(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "drafts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	scope := Scope{OwnerSubject: "owner", AccountID: "account"}
	start := make(chan struct{})
	results := make(chan error, 12)
	var wg sync.WaitGroup
	for i := 0; i < cap(results); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			draft, err := repo.Create(context.Background(), scope, "stable", Content{Subject: "same"})
			if err == nil && (draft.Revision != 1 || draft.Content.Subject != "same") {
				err = ErrConflict
			}
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatalf("concurrent retry: %v", err)
		}
	}
	var count int
	if err = db.QueryRow(`SELECT count(*) FROM mail_drafts`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
}

func TestDraftPreservesInlineAttachmentMapping(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	r := NewSQLRepository(db)
	scope := Scope{OwnerSubject: "owner", AccountID: "account"}
	content := Content{HTMLBody: `<img src="cid:logo@example.test">`, AttachmentRefs: []string{"image", "file"}, AttachmentContentIDs: []string{"logo@example.test", ""}}
	created, err := r.Create(context.Background(), scope, "inline", content)
	if err != nil || len(created.Content.AttachmentContentIDs) != 2 || created.Content.AttachmentContentIDs[0] != "logo@example.test" {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	content.Subject = "updated"
	saved, err := r.Save(context.Background(), scope, "inline", 1, content)
	if err != nil || saved.Content.AttachmentContentIDs[0] != "logo@example.test" || saved.Content.AttachmentContentIDs[1] != "" {
		t.Fatalf("saved=%+v err=%v", saved, err)
	}
	content.AttachmentContentIDs = []string{"logo@example.test"}
	if _, err = r.Save(context.Background(), scope, "inline", 2, content); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mismatched mapping accepted: %v", err)
	}
}

func TestDraftListScopePaginationAndDiscardRecovery(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	repo.now = func() time.Time { return time.Unix(200, 0) }
	ctx := context.Background()
	scope := Scope{OwnerSubject: "owner", AccountID: "a"}
	for _, item := range []struct {
		id    string
		scope Scope
	}{{"a", scope}, {"b", scope}, {"c", scope}, {"other-account", Scope{OwnerSubject: "owner", AccountID: "b"}}, {"other-owner", Scope{OwnerSubject: "other", AccountID: "a"}}} {
		if _, err = repo.Create(ctx, item.scope, item.id, Content{Subject: item.id}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = repo.SetDiscarded(ctx, scope, "a", 1, true); err != nil {
		t.Fatal(err)
	}
	page, err := repo.List(ctx, scope, false, 1, nil)
	if err != nil || len(page.Drafts) != 1 || page.Drafts[0].ID != "c" || page.Next == nil {
		t.Fatalf("first %+v %v", page, err)
	}
	page, err = repo.List(ctx, scope, false, 1, page.Next)
	if err != nil || len(page.Drafts) != 1 || page.Drafts[0].ID != "b" || page.Next != nil {
		t.Fatalf("second %+v %v", page, err)
	}
	page, err = repo.List(ctx, scope, true, 10, nil)
	if err != nil || len(page.Drafts) != 3 || !page.Drafts[2].Discarded {
		t.Fatalf("recovery %+v %v", page, err)
	}
	if _, err = repo.List(ctx, scope, false, 51, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized page: %v", err)
	}
}
