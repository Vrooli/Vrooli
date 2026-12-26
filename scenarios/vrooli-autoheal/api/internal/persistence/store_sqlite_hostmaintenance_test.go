package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/hostmaintenance"
)

func TestSQLiteStore_HostMaintenanceBaselineIsFirstObservationOfBoot(t *testing.T) {
	store := NewStore(openSQLiteTestDB(t))
	ctx := context.Background()
	observed := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

	first, err := store.EnsureMaintenanceBaseline(ctx, hostmaintenance.Baseline{
		BootID: "boot-1", Fingerprint: hostmaintenance.Fingerprint, Bytes: 900, ObservedAt: observed,
	})
	if err != nil {
		t.Fatalf("EnsureMaintenanceBaseline() error = %v", err)
	}
	if first.Bytes != 900 || first.Generation != 1 {
		t.Fatalf("first baseline = %+v", first)
	}
	second, err := store.EnsureMaintenanceBaseline(ctx, hostmaintenance.Baseline{
		BootID: "boot-1", Fingerprint: hostmaintenance.Fingerprint, Bytes: 5000, ObservedAt: observed.Add(time.Hour),
	})
	if err != nil {
		t.Fatalf("EnsureMaintenanceBaseline() repeat error = %v", err)
	}
	if second.Bytes != 900 || !second.ObservedAt.Equal(observed) {
		t.Fatalf("baseline was refreshed within a boot: %+v", second)
	}
	generation, err := store.AdvanceMaintenanceGeneration(ctx, "boot-1", hostmaintenance.Fingerprint)
	if err != nil {
		t.Fatalf("AdvanceMaintenanceGeneration() error = %v", err)
	}
	if generation != 2 {
		t.Fatalf("generation = %d, want 2", generation)
	}
}

func TestSQLiteStore_HostMaintenanceGrantRejectsReplay(t *testing.T) {
	store := NewStore(openSQLiteTestDB(t))
	ctx := context.Background()
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)
	grant := hostmaintenance.Grant{
		GrantID: "grant-1", BootID: "boot-1", Fingerprint: hostmaintenance.Fingerprint, Generation: 1,
		DecisionID: "ask-1", NotBefore: now.Add(15 * time.Minute), ExpiresAt: now.Add(72 * time.Hour),
		State: hostmaintenance.GrantStatePendingExecution, CreatedAt: now,
	}
	inserted, err := store.RecordMaintenanceGrant(ctx, grant)
	if err != nil || !inserted {
		t.Fatalf("RecordMaintenanceGrant() = %v, %v", inserted, err)
	}
	replay, err := store.RecordMaintenanceGrant(ctx, grant)
	if err != nil {
		t.Fatalf("RecordMaintenanceGrant() replay error = %v", err)
	}
	if replay {
		t.Fatal("replayed grant was recorded twice")
	}
	active, err := store.ActiveMaintenanceGrant(ctx, hostmaintenance.Fingerprint, "boot-1", 1, now)
	if err != nil || active == nil || active.GrantID != "grant-1" {
		t.Fatalf("ActiveMaintenanceGrant() = %+v, %v", active, err)
	}
	if err := store.RevokeMaintenanceGrants(ctx, hostmaintenance.Fingerprint, "boot-1", 1, now); err != nil {
		t.Fatalf("RevokeMaintenanceGrants() error = %v", err)
	}
	active, err = store.ActiveMaintenanceGrant(ctx, hostmaintenance.Fingerprint, "boot-1", 1, now)
	if err != nil || active != nil {
		t.Fatalf("revoked grant is still active: %+v, %v", active, err)
	}
}

func TestSQLiteStore_HostMaintenanceSuppressionBootScope(t *testing.T) {
	store := NewStore(openSQLiteTestDB(t))
	ctx := context.Background()
	now := time.Date(2026, 11, 24, 9, 0, 0, 0, time.UTC)

	if err := store.RecordMaintenanceSuppression(ctx, hostmaintenance.Suppression{
		Fingerprint: hostmaintenance.Fingerprint, BootID: "boot-1", Kind: hostmaintenance.SuppressionIgnore,
		Until: now.Add(7 * 24 * time.Hour), DecisionID: "ask-1", CreatedAt: now,
	}); err != nil {
		t.Fatalf("RecordMaintenanceSuppression() error = %v", err)
	}
	active, err := store.ActiveMaintenanceSuppression(ctx, hostmaintenance.Fingerprint, "boot-1", now)
	if err != nil || active == nil {
		t.Fatalf("boot-scoped suppression is not active on its boot: %+v, %v", active, err)
	}
	afterReboot, err := store.ActiveMaintenanceSuppression(ctx, hostmaintenance.Fingerprint, "boot-2", now)
	if err != nil || afterReboot != nil {
		t.Fatalf("boot-scoped suppression survived a reboot: %+v, %v", afterReboot, err)
	}

	if err := store.RecordMaintenanceSuppression(ctx, hostmaintenance.Suppression{
		Fingerprint: hostmaintenance.Fingerprint, Kind: hostmaintenance.SuppressionRemindLater,
		Until: now.Add(24 * time.Hour), DecisionID: "ask-2", CreatedAt: now,
	}); err != nil {
		t.Fatalf("RecordMaintenanceSuppression() remind error = %v", err)
	}
	remind, err := store.ActiveMaintenanceSuppression(ctx, hostmaintenance.Fingerprint, "boot-3", now)
	if err != nil || remind == nil || remind.Kind != hostmaintenance.SuppressionRemindLater {
		t.Fatalf("time-only suppression is not active after a reboot: %+v, %v", remind, err)
	}
}
