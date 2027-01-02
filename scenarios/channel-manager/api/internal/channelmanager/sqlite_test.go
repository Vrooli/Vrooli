package channelmanager

import (
	"context"
	"database/sql"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestStoreRoundTrip(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "channel-manager.db")
	db, e := sql.Open("sqlite", dbPath)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	if _, e = db.Exec(Schema()); e != nil {
		t.Fatal(e)
	}
	s, e := New([]Platform{{ID: "x", DailyCeiling: 1, ActionKinds: []string{"engage", "publish"}, Formats: testFormats()}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.CreateIdentity(Identity{ID: "i", PlatformID: "x", Purpose: "brand", EnvironmentRef: "env", CredentialRef: "authority://x", LaneGrants: []string{"main"}, Status: "active"}); e != nil {
		t.Fatal(e)
	}
	at := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	receipt, e := s.ReleaseWithOptions("i", "main", "draft-7", "release-7", ReleaseOptions{DraftRevisionID: "approved-revision-7"}, at)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = s.RecordProviderReleaseState(receipt.ID, "provider_scheduled", "provider-schedule-7", at.Add(time.Hour), at.Add(time.Hour+time.Minute)); e != nil {
		t.Fatal(e)
	}
	if _, e = s.RecordVerifiedReleaseOutcome(receipt.ActionID, "provider-post-7", "https://example.test/7", "not_requested", "", at.Add(time.Hour+2*time.Minute)); e != nil {
		t.Fatal(e)
	}
	store := NewStore(db)
	if e = store.Save(context.Background(), s); e != nil {
		t.Fatal(e)
	}
	if e = db.Close(); e != nil {
		t.Fatal(e)
	}

	// Reopen the file-backed owner store as a new scenario process would after
	// downtime. The provider schedule and outcome must remain locally readable.
	db, e = sql.Open("sqlite", dbPath)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	store = NewStore(db)
	reloaded, e := New([]Platform{{ID: "x", DailyCeiling: 1, ActionKinds: []string{"engage", "publish"}, Formats: testFormats()}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = store.Load(context.Background(), reloaded); e != nil {
		t.Fatal(e)
	}
	if reloaded.Identities["i"].CredentialRef != "authority://x" {
		t.Fatal("persisted identity not restored")
	}
	got := reloaded.Releases["release-7"]
	if got == nil || got.DraftRevisionID != "approved-revision-7" || got.ProviderState != "provider_scheduled" || got.ProviderScheduledFor != at.Add(time.Hour) || got.OutcomeSource != "verified_provider_receipt" || len(got.ProviderStateHistory) != 1 {
		t.Fatalf("provider schedule and receipt lifecycle did not persist: %+v", got)
	}
}

// TestStoreProcessBoundaryRoundTrip writes a synthetic release ledger in a
// separate test process, lets that process exit, then loads the same file in
// the parent process. This exercises a real process boundary without starting
// or mutating the managed scenario runtime.
func TestStoreProcessBoundaryRoundTrip(t *testing.T) {
	const dbPathEnv = "CHANNEL_MANAGER_PROCESS_BOUNDARY_DB"
	if dbPath := os.Getenv(dbPathEnv); dbPath != "" {
		if err := writeSyntheticReleaseLedger(dbPath); err != nil {
			t.Fatal(err)
		}
		return
	}

	dbPath := filepath.Join(t.TempDir(), "channel-manager-process-boundary.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(Schema()); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	cmd := exec.Command(os.Args[0], "-test.run=^TestStoreProcessBoundaryRoundTrip$")
	cmd.Env = append(os.Environ(), dbPathEnv+"="+dbPath)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("synthetic writer process failed: %v\n%s", err, output)
	}

	// The writer process has exited. A fresh owner process can reconstruct the
	// exact revision-bound schedule and verified outcome from the same ledger.
	db, err = sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	reloaded, err := New([]Platform{{ID: "x", DailyCeiling: 1, ActionKinds: []string{"engage", "publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := NewStore(db).Load(context.Background(), reloaded); err != nil {
		t.Fatal(err)
	}
	got := reloaded.Releases["release-process-boundary"]
	wantAt := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	if got == nil || got.DraftRevisionID != "approved-revision-process-boundary" || got.ProviderState != "provider_scheduled" || got.ProviderScheduledFor != wantAt.Add(time.Hour) || got.OutcomeSource != "verified_provider_receipt" || len(got.ProviderStateHistory) != 1 {
		t.Fatalf("process-boundary release lifecycle did not persist: %+v", got)
	}
}

func writeSyntheticReleaseLedger(dbPath string) error {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return err
	}
	defer db.Close()

	s, err := New([]Platform{{ID: "x", DailyCeiling: 1, ActionKinds: []string{"engage", "publish"}, Formats: testFormats()}}, nil)
	if err != nil {
		return err
	}
	if err = s.CreateIdentity(Identity{ID: "i", PlatformID: "x", Purpose: "synthetic", EnvironmentRef: "test://env", LaneGrants: []string{"main"}, Status: "active"}); err != nil {
		return err
	}
	at := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	receipt, err := s.ReleaseWithOptions("i", "main", "draft-process-boundary", "release-process-boundary", ReleaseOptions{DraftRevisionID: "approved-revision-process-boundary"}, at)
	if err != nil {
		return err
	}
	if _, err = s.RecordProviderReleaseState(receipt.ID, "provider_scheduled", "synthetic-provider-schedule", at.Add(time.Hour), at.Add(time.Hour+time.Minute)); err != nil {
		return err
	}
	if _, err = s.RecordVerifiedReleaseOutcome(receipt.ActionID, "synthetic-provider-post", "https://example.test/process-boundary", "not_requested", "", at.Add(time.Hour+2*time.Minute)); err != nil {
		return err
	}
	return NewStore(db).Save(context.Background(), s)
}
