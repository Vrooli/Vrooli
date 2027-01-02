package googleauth

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"
)

func TestGoogleOAuthMigrationIsVersionedAndBootSchemaUsesTheSameSource(t *testing.T) {
	provider := MigrationProvider()
	identity, err := database.DescribeMigrations(provider)
	if err != nil {
		t.Fatal(err)
	}
	if identity.DomainID != "integration_hub_googleauth" || identity.Mode != database.MigrationModeVersioned || identity.TargetVersion != 20261214090000 || len(identity.Files) != 1 {
		t.Fatalf("migration identity = %+v", identity)
	}
	files := provider.Migrations()
	contents, err := fs.ReadFile(files, identity.Files[0].Name)
	if err != nil {
		t.Fatal(err)
	}
	_, up, ok := strings.Cut(string(contents), "-- +goose Up\n")
	if !ok {
		t.Fatal("versioned migration is missing its Up section")
	}
	if got := strings.TrimSpace(up); got != Schema() {
		t.Fatalf("bootstrap schema and versioned migration differ\nbootstrap: %s\nmigration: %s", Schema(), got)
	}
}

type cleanupVault struct {
	fail    bool
	deletes int
}

func (*cleanupVault) Store(context.Context, string, string) (string, error) { return "", nil }
func (v *cleanupVault) Delete(_ context.Context, ref string) error {
	v.deletes++
	if v.fail {
		return errors.New("unavailable")
	}
	return nil
}

func TestSQLiteAttemptClaimSurvivesRestartAndIsAtomic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "attempts.db")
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
	now := time.Now()
	db := open()
	store := NewSQLiteAttempts(db)
	a := Attempt{ID: "attempt", Owner: "owner", ProfileID: "profile", SecretRef: "vault-ref", StateDigest: [32]byte{1}, NonceDigest: [32]byte{2}, ProfileDigest: [32]byte{3}, ExpiresAt: now.Add(time.Hour)}
	if err := store.Create(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Claim(ctx, a.StateDigest, "other", now); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("wrong owner: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	defer db.Close()
	store = NewSQLiteAttempts(db)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := store.Claim(ctx, a.StateDigest, "owner", now); err == nil {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("claims=%d", wins.Load())
	}
	if _, err := store.Claim(ctx, a.StateDigest, "owner", now); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("replay: %v", err)
	}
}

func TestExpiredAttemptCleanupRetriesWithoutMakingItClaimable(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	s := NewSQLiteAttempts(db)
	now := time.Now()
	ctx := context.Background()
	a := Attempt{ID: "expired", Owner: "owner", ProfileID: "profile", SecretRef: "vault-ref", StateDigest: [32]byte{1}, NonceDigest: [32]byte{2}, ProfileDigest: [32]byte{3}, ExpiresAt: now.Add(-time.Second)}
	if err = s.Create(ctx, a); err != nil {
		t.Fatal(err)
	}
	vault := &cleanupVault{fail: true}
	if n, err := CleanupExpired(ctx, s, vault, now, 10); n != 0 || err == nil {
		t.Fatalf("failed cleanup %d %v", n, err)
	}
	// Even a stale caller clock cannot claim a row once cleanup marked it.
	if _, err = s.Claim(ctx, a.StateDigest, "owner", now.Add(-time.Hour)); !errors.Is(err, ErrAttemptUnavailable) {
		t.Fatalf("claimed during cleanup: %v", err)
	}
	vault.fail = false
	if n, err := CleanupExpired(ctx, s, vault, now, 10); err != nil || n != 1 {
		t.Fatalf("retry cleanup %d %v", n, err)
	}
	if n, err := CleanupExpired(ctx, s, vault, now, 10); err != nil || n != 0 {
		t.Fatalf("empty cleanup %d %v", n, err)
	}
}

func TestClaimedAttemptCleanupWaitsForGrace(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	store := NewSQLiteAttempts(db)
	ctx := context.Background()
	now := time.Now()
	a := Attempt{ID: "claimed", Owner: "owner", ProfileID: "profile", SecretRef: "vault-ref", StateDigest: [32]byte{7}, NonceDigest: [32]byte{8}, ProfileDigest: [32]byte{9}, ExpiresAt: now.Add(time.Minute)}
	if err = store.Create(ctx, a); err != nil {
		t.Fatal(err)
	}
	if _, err = store.Claim(ctx, a.StateDigest, "owner", now); err != nil {
		t.Fatal(err)
	}
	vault := &cleanupVault{}
	if n, err := CleanupExpired(ctx, store, vault, now.Add(2*time.Minute), 10); err != nil || n != 0 {
		t.Fatalf("premature cleanup %d %v", n, err)
	}
	if n, err := CleanupExpired(ctx, store, vault, now.Add(12*time.Minute), 10); err != nil || n != 1 {
		t.Fatalf("abandoned claim cleanup %d %v", n, err)
	}
}

func TestAttemptSendIntentSurvivesSQLiteRoundTripWithoutUpgradingLegacy(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "attempts.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	vault := &memoryVault{values: map[string]string{}}
	manager := AttemptManager{Attempts: NewSQLiteAttempts(db), Vault: vault, Profiles: &fixtureProfiles{profile: Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:4444/callback"}}, Now: func() time.Time { return now }}
	for _, send := range []bool{false, true} {
		var result StartResult
		result, err = manager.StartWithPermissions(context.Background(), "owner", "profile", send, false, false)
		if err != nil {
			t.Fatal(err)
		}
		u, err := url.Parse(result.AuthorizationURL)
		if err != nil {
			t.Fatal(err)
		}
		// The SQL row does not persist the in-memory AllowSend boolean; it is
		// recovered only from the domain-separated persisted commitment.
		attempt, err := manager.ClaimCallback(context.Background(), "owner", u.Query().Get("state"))
		if err != nil || attempt.AllowSend != send {
			t.Fatalf("send=%t attempt=%+v err=%v", send, attempt, err)
		}
	}
}
