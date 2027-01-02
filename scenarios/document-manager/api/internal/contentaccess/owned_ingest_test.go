package contentaccess

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"testing"
	"time"

	"document-manager/internal/intake"
	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

type intakeFixture struct {
	calls   int
	badHash bool
}

func (f *intakeFixture) Ingest(_ context.Context, in intake.IngestInput) (intake.Document, bool, error) {
	f.calls++
	sum := sha256.Sum256(in.Content)
	hash := hex.EncodeToString(sum[:])
	if f.badHash {
		hash = string(make([]byte, 64))
	}
	return intake.Document{ID: "doc", ContentSHA256: hash, DetectedMIME: "text/plain"}, f.calls > 1, nil
}
func TestOwnedIngestRequiresHumanBytesAndDoesNotExtendReplayGrant(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"document-manager:write", "document-manager:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	fixture := &intakeFixture{}
	grants := SQLGrants{DB: db, Now: func() time.Time { return now }}
	svc := OwnedIngest{Intake: fixture, Grants: grants, Now: func() time.Time { return now }}
	if _, err = svc.Ingest(context.Background(), []byte("file"), "evidence.txt", "internal", now.Add(time.Hour)); !errors.Is(err, ErrUnavailable) || fixture.calls != 0 {
		t.Fatalf("anonymous %v calls=%d", err, fixture.calls)
	}
	agent := p
	agent.Kind = identity.ActorService
	if _, err = svc.Ingest(identity.WithPrincipal(context.Background(), agent), []byte("file"), "evidence.txt", "internal", now.Add(time.Hour)); !errors.Is(err, ErrUnavailable) || fixture.calls != 0 {
		t.Fatalf("service %v calls=%d", err, fixture.calls)
	}
	if _, err = svc.Ingest(ctx, nil, "evidence.txt", "internal", now.Add(time.Hour)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("empty %v", err)
	}
	result, err := svc.Ingest(ctx, []byte("file"), "evidence.txt", "internal", now.Add(24*time.Hour))
	if err != nil || result.ID != "doc" {
		t.Fatalf("ingest %+v %v", result, err)
	}
	allowed, err := grants.CanRead(ctx, p, "doc")
	if err != nil || !allowed {
		t.Fatalf("grant %v %v", allowed, err)
	}
	other := p
	other.Subject = "other"
	allowed, err = grants.CanRead(ctx, other, "doc")
	if err != nil || allowed {
		t.Fatalf("other %v %v", allowed, err)
	}
	if _, err = svc.Ingest(ctx, []byte("file"), "evidence.txt", "internal", now.Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var expiry int64
	if err = db.QueryRow(`SELECT expires_at_unix FROM document_content_grants WHERE document_id='doc'`).Scan(&expiry); err != nil || expiry != now.Add(24*time.Hour).Unix() {
		t.Fatalf("grant extended %d %v", expiry, err)
	}
	fixture.badHash = true
	if _, err = svc.Ingest(ctx, []byte("other"), "x", "internal", now.Add(time.Hour)); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("bad hash %v", err)
	}
}
