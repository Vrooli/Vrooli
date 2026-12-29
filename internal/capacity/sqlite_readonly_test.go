package capacity

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReadOnlyLedgerSeesLiveCommitsAndRejectsWrites(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "capacity.db")
	writer, err := NewSQLiteStore(ctx, Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	claim, err := writer.CreateClaim(ctx, sampleClaim(), DefaultHeartbeatTTL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + "-wal"); err != nil {
		t.Fatal("missing active WAL", err)
	}
	reader, err := NewSQLiteStore(ctx, Config{DBPath: path, ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	observe := func(want string) {
		t.Helper()
		claims, err := reader.ListClaims(ctx, ClaimFilter{OwnerID: claim.OwnerID})
		if err != nil || len(claims) != 1 || claims[0].ClaimID != claim.ClaimID || claims[0].ActivityState != want {
			t.Fatalf("read active WAL, expected %s: claims=%v err=%v", want, claims, err)
		}
	}
	observe(ActivityIdle)
	if _, err := reader.ReleaseClaim(ctx, claim.ClaimID); err == nil {
		t.Fatal("read-only observer released a grant")
	}
	if _, err := writer.ReportActivity(ctx, claim.ClaimID, claim.Generation, ActivityActive); err != nil {
		t.Fatal(err)
	}
	observe(ActivityActive)
}
