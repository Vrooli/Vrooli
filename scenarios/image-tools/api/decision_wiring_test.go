package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"image-tools/internal/access"
	"image-tools/internal/models"
	"image-tools/internal/quarantine"
	"image-tools/internal/safety"
)

func TestDecisionUpgradeRetainsLegacyOwnerAndExcludesOldRefusals(t *testing.T) {
	db := dbtest.NewSQLite(t)
	ctx := t.Context()
	// The two original tables predate owner scoping. The production schema
	// reconciler must preserve their rows and assign them to the home owner.
	for _, definition := range []string{safety.Schema(), quarantine.Schema()} {
		old := strings.Builder{}
		for _, line := range strings.Split(strings.Split(definition, "-- A decision contains")[0], "\n") {
			if !strings.Contains(line, "owner_key") {
				old.WriteString(line + "\n")
			}
		}
		if _, err := db.Exec(old.String()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`
        INSERT INTO safety_feedback (job_id,label,recorded_at) VALUES('old','uncertain','2026-01-01T00:00:00Z');
        INSERT INTO safety_quarantine(storage_key,job_id,original_ref,reason_code,created_at,expires_at)
        VALUES('quarantine/legacy','old','out/old.png','sexual_minor_face','2026-01-01T00:00:00Z','2199-01-01T00:00:00Z');
    `); err != nil {
		t.Fatal(err)
	}
	schemas := []apidb.SchemaProvider{apidb.SchemaProviderFunc(safety.Schema), apidb.SchemaProviderFunc(quarantine.Schema)}
	for range 2 {
		if err := apidb.ApplySchemas(ctx, db, schemas...); err != nil {
			t.Fatal(err)
		}
		if err := apidb.ReconcileDeclaredColumns(ctx, db, schemas...); err != nil {
			t.Fatal(err)
		}
	}
	feedback := safety.NewFeedbackStore(db)
	if _, found, err := feedback.Get(ctx, "old", ""); err != nil || !found {
		t.Fatalf("missing feedback %v", err)
	}
	if _, found, err := feedback.Get(access.WithOwner(ctx, "second"), "old", ""); err != nil || found {
		t.Fatalf("foreign feedback %v", err)
	}
	q := quarantine.New(db, nil, time.Hour)
	if _, n, err := q.List(ctx, 10, 0); err != nil || n != 0 {
		t.Fatalf("legacy refusal visible %d %v", n, err)
	}
	var owner string
	if err := db.QueryRow("SELECT owner_key FROM safety_quarantine").Scan(&owner); err != nil || owner != access.LocalOwner {
		t.Fatalf("legacy owner %q %v", owner, err)
	}
}

func TestModelRightsAndInstalledHashAreResolvedIndependently(t *testing.T) {
	db := dbtest.NewSQLite(t)
	ctx := t.Context()
	if _, err := db.Exec(models.Schema()); err != nil {
		t.Fatal(err)
	}
	catalog, err := models.Load()
	if err != nil {
		t.Fatal(err)
	}
	store := models.NewInstallStore(db)
	installer := &models.Installer{Reg: catalog, State: store}
	read := modelFacts(installer, func(ctx context.Context, raw json.RawMessage, use string) (models.RightsDecision, error) {
		return models.RightsDecision{Status: "allowed"}, nil
	})
	row, err := read(ctx, "juggernaut-xl-v9")
	if err != nil || row.Run != "yes" || row.Sell != "no" || row.InstalledHash == nil {
		t.Fatalf("rights %+v %v", row, err)
	}
	if got, err := row.InstalledHash(ctx); err != nil || got != "" {
		t.Fatalf("fabricated digest %q %v", got, err)
	}
	sum := strings.Repeat("a", 64)
	if err := store.Set(ctx, models.InstallRecord{ID: "juggernaut-xl-v9", Installed: true, Checksum: sum}); err != nil {
		t.Fatal(err)
	}
	if got, err := row.InstalledHash(ctx); err != nil || got != sum {
		t.Fatalf("missing installed digest %q %v", got, err)
	}
	if _, err := read(ctx, "unknown-model"); err == nil {
		t.Fatal("missing model treated as granted")
	}
}
