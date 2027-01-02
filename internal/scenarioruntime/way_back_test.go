package scenarioruntime

import (
	"errors"
	"testing"
	"time"
)

func TestTheWayBackPutsTheCopyInPlaceAndKeepsTheNewer(t *testing.T) {
	path := previousRegistry(t)
	store, err := NewSQLiteStore(t.Context(), Config{DBPath: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.ExecContext(t.Context(), `
INSERT INTO runtime_instances (instance_id, scenario, phase, status, generation, schema_version, started_at, updated_at)
VALUES ('two', 'reader', 'api', 'running', 1, 18, '2026-12-26T00:00:00Z', '2026-12-26T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	back, err := findWayBack(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	if back.From != SchemaVersion || back.To != 17 || time.Since(back.CopiedAt) > time.Minute {
		t.Errorf("the way back: %+v", back)
	}
	if len(back.NotInCopy) != 1 || back.NotInCopy[0] != "reader" {
		t.Errorf("apps that only the newer one knows: %v", back.NotInCopy)
	}

	if _, err := back.Take(t.Context()); !errors.Is(err, ErrRegistryOpen) {
		t.Fatalf("somebody has it open, and it said %v", err)
	}
	if version, _ := look(t, path); version != SchemaVersion {
		t.Fatalf("a refusal changed the registry to version %d", version)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	aside, err := back.Take(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if version, apps := look(t, path); version != 17 || apps != 1 {
		t.Errorf("in place now: version %d with %d apps", version, apps)
	}
	if version, _ := look(t, aside); version != SchemaVersion {
		t.Errorf("set aside: version %d", version)
	}
	if _, err := findWayBack(t.Context(), path); !errors.Is(err, ErrNoWayBack) {
		t.Errorf("a second time: %v", err)
	}
}
