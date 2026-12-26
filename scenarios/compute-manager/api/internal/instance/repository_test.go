package instance

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"compute-manager/internal/store"
	_ "modernc.org/sqlite"
)

func TestFormatRoundTripUsesUTC(t *testing.T) {
	if got := format(parse("2026-09-03T21:00:00Z")); got != "2026-09-03T21:00:00Z" {
		t.Fatalf("got %q", got)
	}
}

func TestRepositoryPersistsSSHLocator(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 23, 23, 0, 0, 0, time.UTC)
	repo := Repository{DB: db}
	input := Record{ID: "qemu-1", Provider: "local-qemu", ProviderInstanceID: "qemu-1", State: "running", Address: "127.0.0.1", SSHUser: "vrooli", SSHPort: 2222, CreatedAt: now, RunningAt: now}
	if err := repo.Save(context.Background(), input); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(context.Background(), input.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.SSHUser != input.SSHUser || got.SSHPort != input.SSHPort {
		t.Fatalf("locator = %s@%s:%d, want %s@%s:%d", got.SSHUser, got.Address, got.SSHPort, input.SSHUser, input.Address, input.SSHPort)
	}
}

func TestReconciliationSettlesOnceAndPreservesFailure(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(store.Schema()); err != nil {
		t.Fatal(err)
	}
	repo := Repository{DB: db}
	ctx := context.Background()
	end := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	item := Record{ID: "cm-1", Tenant: "account", Provider: "fake", ProviderInstanceID: "7", State: "running", ReservationID: "reservation", CreatedAt: end.Add(-10 * time.Minute)}
	if err := repo.Save(ctx, item); err != nil {
		t.Fatal(err)
	}
	calls := 0
	closeUsage := func(_ context.Context, id string, amount float64) error {
		calls++
		if id != "reservation" || amount != 10 {
			t.Fatalf("unexpected settlement %s %v", id, amount)
		}
		return context.DeadlineExceeded
	}
	if err := repo.ReconcileAbsent(ctx, item, end, closeUsage); err == nil {
		t.Fatal("missing settlement failure")
	}
	if err := repo.ReconcileAbsent(ctx, item, end.Add(time.Hour), closeUsage); err == nil {
		t.Fatal("stale reconciliation accepted")
	}
	var action, state string
	if err := db.QueryRow("SELECT action,state FROM release_operations WHERE instance_id='cm-1'").Scan(&action, &state); err != nil {
		t.Fatal(err)
	}
	got, err := repo.Get(ctx, item.ID)
	if err != nil || calls != 1 || action != "reconcile" || state != "failed" || got.State != "destroyed" || !got.DestroyedAt.Equal(end) {
		t.Fatalf("calls=%d action=%s state=%s record=%v err=%v", calls, action, state, got, err)
	}
}
