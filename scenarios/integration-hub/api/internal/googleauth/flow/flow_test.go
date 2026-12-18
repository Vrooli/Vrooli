package flow

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth"
	"github.com/vrooli/vrooli/scenarios/integration-hub/api/internal/googleauth/flow/generated"
	_ "modernc.org/sqlite"
)

func TestAttemptFormalReplayAgainstSQLiteAttempts(t *testing.T) {
	generated.RunReplay(t, func(status generated.Status, event generated.Event) (generated.Status, error) {
		return transitionSQLite(t, status, event)
	})
}

func TestSQLiteAttemptLateCompletionCannotCrossAttemptBoundary(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(googleauth.Schema()); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	now := time.Unix(1_800_000_000, 0).UTC()
	store := googleauth.NewSQLiteAttempts(db)
	attempts := []googleauth.Attempt{
		{ID: "first", Owner: "owner", ProfileID: "profile", SecretRef: "first-ref", StateDigest: [32]byte{1}, NonceDigest: [32]byte{2}, ProfileDigest: [32]byte{3}, ExpiresAt: now.Add(time.Minute)},
		{ID: "late", Owner: "owner", ProfileID: "profile", SecretRef: "late-ref", StateDigest: [32]byte{4}, NonceDigest: [32]byte{5}, ProfileDigest: [32]byte{6}, ExpiresAt: now.Add(time.Minute)},
	}
	for _, attempt := range attempts {
		if err = store.Create(ctx, attempt); err != nil {
			t.Fatal(err)
		}
	}

	first, err := store.Claim(ctx, attempts[0].StateDigest, attempts[0].Owner, now)
	if err != nil || first.ID != attempts[0].ID {
		t.Fatalf("first completion claimed %+v: %v", first, err)
	}
	late, err := store.Claim(ctx, attempts[1].StateDigest, attempts[1].Owner, now)
	if err != nil || late.ID != attempts[1].ID {
		t.Fatalf("late completion claimed %+v: %v", late, err)
	}

	// A late provider completion for the second state must not replay or
	// consume the already-approved first attempt, and each state remains
	// terminally claimed after its own completion.
	if _, err = store.Claim(ctx, attempts[0].StateDigest, attempts[0].Owner, now); !errors.Is(err, googleauth.ErrAttemptUnavailable) {
		t.Fatalf("first completion replay was accepted: %v", err)
	}
	if _, err = store.Claim(ctx, attempts[1].StateDigest, attempts[1].Owner, now); !errors.Is(err, googleauth.ErrAttemptUnavailable) {
		t.Fatalf("late completion replay was accepted: %v", err)
	}
	for _, attempt := range attempts {
		var status string
		if err = db.QueryRowContext(ctx, "SELECT status FROM google_authorization_attempts WHERE id = ?", attempt.ID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != string(generated.AttemptClaimed) {
			t.Fatalf("attempt %q status = %q, want claimed", attempt.ID, status)
		}
	}
}

func transitionSQLite(t *testing.T, status generated.Status, event generated.Event) (generated.Status, error) {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err = db.Exec(googleauth.Schema()); err != nil {
		t.Fatal(err)
	}
	expiry := time.Unix(1_800_000_000, 0).UTC()
	before := expiry.Add(-time.Second)
	afterGrace := expiry.Add(10 * time.Minute)
	store := googleauth.NewSQLiteAttempts(db)
	attempt := googleauth.Attempt{
		ID: "fixture", Owner: "owner", ProfileID: "profile", SecretRef: "vault-ref",
		StateDigest: [32]byte{1}, NonceDigest: [32]byte{2}, ProfileDigest: [32]byte{3}, ExpiresAt: expiry,
	}
	if err = store.Create(ctx, attempt); err != nil {
		t.Fatal(err)
	}
	switch status {
	case generated.AttemptPending:
	case generated.AttemptClaimed:
		if _, err = store.Claim(ctx, attempt.StateDigest, attempt.Owner, before); err != nil {
			t.Fatal(err)
		}
	case generated.AttemptExpired:
		if _, err = store.ExpireOne(ctx, expiry); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatalf("unrecognized initial state %q", status)
	}

	switch event {
	case generated.AttemptClaimOwnerBeforeExpiry:
		_, err = store.Claim(ctx, attempt.StateDigest, attempt.Owner, before)
	case generated.AttemptClaimWrongOwner:
		_, err = store.Claim(ctx, attempt.StateDigest, "different-owner", before)
	case generated.AttemptClaimAfterExpiry:
		_, err = store.Claim(ctx, attempt.StateDigest, attempt.Owner, expiry)
	case generated.AttemptCleanupBeforeExpiry:
		_, err = store.ExpireOne(ctx, before)
	case generated.AttemptCleanupAtExpiry:
		_, err = store.ExpireOne(ctx, expiry)
	case generated.AttemptCleanupAfterGrace:
		_, err = store.ExpireOne(ctx, afterGrace)
	default:
		t.Fatalf("unrecognized event %q", event)
	}
	if err != nil && !errors.Is(err, googleauth.ErrAttemptUnavailable) {
		t.Fatalf("unexpected store error: %v", err)
	}
	var stored string
	if readErr := db.QueryRowContext(ctx, "SELECT status FROM google_authorization_attempts WHERE id = ?", attempt.ID).Scan(&stored); readErr != nil {
		t.Fatal(readErr)
	}
	return generated.Status(stored), err
}
