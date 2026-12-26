package main

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"

	"secrets-manager-api/internal/vault"

	"github.com/vrooli/api-core/database"
)

// TestPlanetsPersistAcrossRestartInSQLite proves the planet registry reaches a
// real database: a planet made by one process is the same planet the next
// process reads, and the owner's name and the stopped status survive.
// [REQ:SEC-PLANET-001]
func TestPlanetsPersistAcrossRestartInSQLite(t *testing.T) {
	t.Setenv("SECRETS_MANAGER_VAULT_KEY", base64.RawStdEncoding.EncodeToString([]byte("01234567890123456789012345678901")))
	db, err := database.Open(context.Background(), database.Config{Driver: database.DriverSQLite, DSN: "file:" + filepath.Join(t.TempDir(), "planets.sqlite"), MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), vault.Schema()); err != nil {
		t.Fatal(err)
	}

	principal := newPlanetPrincipal("workspace-a", "claude-code", "conversation-1")
	first := newPasswordManager(db)
	if err := first.ensurePlanet(context.Background(), "workspace-a", principal, "claude-code", "conversation-1"); err != nil {
		t.Fatal(err)
	}
	// A second run of the same tool and project is a no-op, not a second planet.
	if err := first.ensurePlanet(context.Background(), "workspace-a", principal, "claude-code", "conversation-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := first.namePlanet(context.Background(), "workspace-a", principal, "Echo"); err != nil {
		t.Fatal(err)
	}

	second := newPasswordManager(db)
	agents, err := second.listPlanets(context.Background(), "workspace-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(agents) != 1 || agents[0].Name != "Echo" || agents[0].Status != "named" || agents[0].PrincipalID != principal {
		t.Fatalf("restarted agents = %+v", agents)
	}

	if _, err := second.stopPlanet(context.Background(), "workspace-a", principal); err != nil {
		t.Fatal(err)
	}
	stopped, err := newPasswordManager(db).getPlanet(context.Background(), "workspace-a", principal)
	if err != nil || stopped.Status != "stopped" {
		t.Fatalf("planet after stop = %+v, err=%v", stopped, err)
	}
}
