package drafts

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/blobstore"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"
)

func TestAttachmentStoreScopesAndVerifiesImmutableBytes(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	repo := NewSQLRepository(db)
	blobs := blobstore.NewMemoryBlobStore()
	store := AttachmentStore{Repository: repo, Blobs: func(context.Context) (blobstore.BlobStore, error) { return blobs, nil }}
	scope := Scope{OwnerSubject: "owner", AccountID: "account-a"}
	item, err := store.Put(ctx, scope, "evidence.pdf", "application/pdf", []byte("synthetic"))
	if err != nil {
		t.Fatal(err)
	}
	again, err := store.Put(ctx, scope, "evidence.pdf", "application/pdf", []byte("synthetic"))
	if err != nil || again != item {
		t.Fatalf("idempotent upload: %+v %v", again, err)
	}
	otherName, err := store.Put(ctx, scope, "different.pdf", "application/pdf", []byte("synthetic"))
	if err != nil || otherName.Ref == item.Ref {
		t.Fatalf("metadata not bound: %+v %v", otherName, err)
	}
	got, data, err := store.Read(ctx, scope, item.Ref)
	if err != nil || got != item || !bytes.Equal(data, []byte("synthetic")) {
		t.Fatalf("read: %+v %q %v", got, data, err)
	}
	for _, other := range []Scope{{OwnerSubject: "other", AccountID: "account-a"}, {OwnerSubject: "owner", AccountID: "account-b"}} {
		if _, _, err = store.Read(ctx, other, item.Ref); !errors.Is(err, ErrAttachmentUnavailable) {
			t.Fatalf("cross-scope read: %v", err)
		}
	}
	p := identity.Principal{Kind: identity.ActorAgent, Subject: "run", Owner: "owner", Verified: true}
	if ok, err := store.CanUseDraftAttachments(ctx, p, "account-a", []string{item.Ref}); err != nil || !ok {
		t.Fatalf("scoped reference: %v %v", ok, err)
	}
	if ok, _ := store.CanUseDraftAttachments(ctx, p, "account-b", []string{item.Ref}); ok {
		t.Fatal("cross-account reference accepted")
	}
	_, key, err := repo.GetAttachment(ctx, scope, item.Ref)
	if err != nil {
		t.Fatal(err)
	}
	if err = blobs.Put(ctx, key, bytes.NewReader([]byte("tampered")), "application/pdf"); err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.Read(ctx, scope, item.Ref); !errors.Is(err, ErrAttachmentUnavailable) {
		t.Fatalf("corrupt bytes accepted: %v", err)
	}
	if _, err = store.Put(ctx, scope, "../bad", "text/plain", nil); !errors.Is(err, ErrAttachmentUnavailable) {
		t.Fatalf("unsafe filename: %v", err)
	}
}

func TestRoutedAttachmentStoreDoesNotFallBackToPrimary(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	primary := t.TempDir()
	testRoot := t.TempDir()
	roots := filerouting.New(storage.Paths{DataDir: primary})
	store := NewRoutedAttachmentStore(NewSQLRepository(db), roots)
	ctx := database.WithTestMode(context.Background())
	scope := Scope{OwnerSubject: "owner", AccountID: "account"}
	if _, err = store.Put(ctx, scope, "file.txt", "text/plain", []byte("test")); !errors.Is(err, ErrAttachmentUnavailable) {
		t.Fatalf("missing lease: %v", err)
	}
	if err = roots.InstallTestRoots(storage.Paths{DataDir: testRoot}, "lease", time.Minute); err != nil {
		t.Fatal(err)
	}
	item, err := store.Put(ctx, scope, "file.txt", "text/plain", []byte("test"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = store.Read(ctx, scope, item.Ref); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(filepath.Join(primary, "outgoing-attachments")); !os.IsNotExist(err) {
		t.Fatalf("primary files touched: %v", err)
	}
	if stats := roots.LeaseStats(); stats.TestRootWrites != 1 || stats.PrimaryWritesDuringTestMode != 0 {
		t.Fatalf("lease stats: %+v", stats)
	}
}
