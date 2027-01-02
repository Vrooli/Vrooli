package duework

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSeededWorkStaleWithdrawalAndReplay(t *testing.T) {
	dataDir := t.TempDir()
	store := NewStore(dataDir)
	old, err := store.Read(time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if old.SnapshotRevision != 1 || old.Freshness != "stale" || len(old.Items) != 1 || old.Items[0].ID != "seo-canonical-live" {
		t.Fatalf("seed should be a stale projection of the real due item: %#v", old)
	}

	withdrawn := old.Items[0]
	withdrawn.Revision++
	withdrawn.Status = "withdrawn"
	withdrawn.Summary = "Withdrawn in synthetic lifecycle proof"
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	updated, err := store.Apply(old.SnapshotRevision, withdrawn, "partial", now)
	if err != nil {
		t.Fatal(err)
	}
	if updated.SnapshotRevision != 2 || updated.Items[0].Status != "withdrawn" || updated.Completeness != "partial" {
		t.Fatalf("withdrawal must remain an explicit tombstone in a partial snapshot: %#v", updated)
	}
	withdrawn = updated.Items[0]

	// Replaying the same item revision is idempotent and does not add another
	// snapshot revision; an older writer cannot overwrite the tombstone.
	replayed, err := store.Apply(updated.SnapshotRevision, withdrawn, "partial", now.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if replayed.SnapshotRevision != updated.SnapshotRevision {
		t.Fatalf("identical replay advanced snapshot revision: %d", replayed.SnapshotRevision)
	}
	_, err = store.Apply(1, old.Items[0], "complete", now.Add(2*time.Minute))
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("stale writer should conflict, got %v", err)
	}
	resurrected := withdrawn
	resurrected.Revision++
	resurrected.Status = "proposed"
	if _, err := store.Apply(updated.SnapshotRevision, resurrected, "complete", now.Add(2*time.Minute)); err == nil {
		t.Fatal("withdrawn work must be terminal")
	}

	// A fresh Store instance proves that the ledger, rather than process memory,
	// is the source of truth after restart.
	restarted := NewStore(dataDir)
	loaded, err := restarted.Read(now.Add(2*time.Minute), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SnapshotRevision != 2 || loaded.Items[0].Status != "withdrawn" || loaded.Freshness != "fresh" {
		t.Fatalf("restart replay lost the latest tombstone: %#v", loaded)
	}
	contents, err := os.ReadFile(filepath.Join(dataDir, "due-work", "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(contents) == 0 {
		t.Fatal("expected durable append-only event ledger")
	}
}

func TestValidateItemDueTimezoneContract(t *testing.T) {
	base := Item{
		ID:            "timezone-contract",
		Revision:      1,
		Status:        "proposed",
		SemanticType:  "work_intent",
		Summary:       "Synthetic timezone validation case",
		DueAt:         "2026-12-09",
		DueMeaning:    "wanted_by",
		DatePrecision: "date",
		OwnerRoute:    "/work/timezone-contract",
	}

	tests := []struct {
		name    string
		mutate  func(*Item)
		wantErr bool
	}{
		{name: "missing date timezone", wantErr: true},
		{name: "unknown date timezone", mutate: func(item *Item) { item.Timezone = "Mars/Olympus_Mons" }, wantErr: true},
		{name: "non-named local timezone", mutate: func(item *Item) { item.Timezone = "Local" }, wantErr: true},
		{name: "valid named date timezone", mutate: func(item *Item) { item.Timezone = "America/New_York" }},
		{name: "UTC date timezone", mutate: func(item *Item) { item.Timezone = "UTC" }},
		{name: "RFC3339 instant without timezone field", mutate: func(item *Item) {
			item.DueAt = "2026-12-09T15:04:05Z"
			item.DatePrecision = "instant"
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := base
			if tt.mutate != nil {
				tt.mutate(&item)
			}
			err := ValidateItem(item)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ValidateItem() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}
