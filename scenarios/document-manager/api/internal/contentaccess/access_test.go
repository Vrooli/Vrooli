package contentaccess

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/vrooli/api-core/identity"
	_ "modernc.org/sqlite"
)

type metadataFixture struct {
	value Metadata
	calls int
}

func (m *metadataFixture) GetContentMetadata(_ context.Context, id string) (Metadata, error) {
	m.calls++
	if id != m.value.ID {
		return Metadata{}, errors.New("missing")
	}
	return m.value, nil
}

type originalFixture struct {
	data  []byte
	after func()
}

func (o originalFixture) ReadOriginal(context.Context, Metadata) ([]byte, error) {
	if o.after != nil {
		o.after()
	}
	return o.data, nil
}
func TestContentAccessRequiresExactGrantAndRechecks(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	p := identity.Principal{Kind: identity.ActorHuman, Subject: "owner", Issuer: "issuer", Source: identity.SourceScenarioAuthenticator, Verified: true, Scopes: []string{"document-manager:read"}, ExpiresAt: now.Add(time.Hour)}
	ctx := identity.WithPrincipal(context.Background(), p)
	content := []byte("synthetic file")
	digest := sha256.Sum256(content)
	meta := &metadataFixture{value: Metadata{ID: "doc", Hash: hex.EncodeToString(digest[:]), MediaType: "text/plain"}}
	grants := SQLGrants{DB: db, Now: func() time.Time { return now }}
	svc := Service{Documents: meta, Originals: originalFixture{data: content}, Grants: grants, Now: func() time.Time { return now }}
	if _, err = svc.Read(ctx, "doc"); !errors.Is(err, ErrUnavailable) || meta.calls != 0 {
		t.Fatalf("ungranted %v lookups=%d", err, meta.calls)
	}
	if _, err = db.Exec(`INSERT INTO document_content_grants VALUES (?,?,?,?,?,?,?)`, "doc", "owner", string(p.Kind), string(p.Source), p.Issuer, p.Subject, now.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	result, err := svc.Read(ctx, "doc")
	if err != nil || string(result.Content) != "synthetic file" || result.Hash != meta.value.Hash {
		t.Fatalf("authorized %+v %v", result, err)
	}
	other := p
	other.Subject = "other"
	if _, err = svc.Read(identity.WithPrincipal(context.Background(), other), "doc"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("other actor %v", err)
	}
	svc.Originals = originalFixture{data: []byte("modified")}
	if _, err = svc.Read(ctx, "doc"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("modified bytes %v", err)
	}
	svc.Originals = originalFixture{data: content, after: func() {
		if _, e := db.Exec(`DELETE FROM document_content_grants`); e != nil {
			t.Fatal(e)
		}
	}}
	if _, err = svc.Read(ctx, "doc"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("revoked during read %v", err)
	}
}
func TestRoutedOriginalsConstrainHashAndSymlinks(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	content := []byte("synthetic")
	sum := sha256.Sum256(content)
	hash := hex.EncodeToString(sum[:])
	reader := RoutedOriginals{Directory: func(context.Context) (string, error) { return root, nil }}
	if err := os.WriteFile(filepath.Join(root, hash), content, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := reader.ReadOriginal(context.Background(), Metadata{Hash: hash, MediaType: "text/plain"})
	if err != nil || string(got) != "synthetic" {
		t.Fatalf("read %q %v", got, err)
	}
	if _, err = reader.ReadOriginal(context.Background(), Metadata{Hash: "../secret"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("path %v", err)
	}
	if err = os.Remove(filepath.Join(root, hash)); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(outside, "secret"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, hash)); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, err = reader.ReadOriginal(context.Background(), Metadata{Hash: hash}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("symlink escape %v", err)
	}
}
