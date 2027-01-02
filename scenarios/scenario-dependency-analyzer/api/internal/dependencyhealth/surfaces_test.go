package dependencyhealth

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFallbackSurfaceInventoryDoesNotPromoteGuessesToEvidence(t *testing.T) {
	root := t.TempDir()
	api := filepath.Join(root, "api")
	if err := os.MkdirAll(api, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(api, "go.mod"), []byte("module example.test/api\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	inventory := fallbackSurfaceInventory(root, "Code Facts unavailable")
	if inventory.DegradedReason == "" || len(inventory.Surfaces) != 1 {
		t.Fatalf("fallback inventory = %#v; want one diagnostic surface and a degraded reason", inventory)
	}
	surface := inventory.Surfaces[0]
	if surface.GetLanguage() != "go" || surface.GetRootPath() != api {
		t.Fatalf("fallback diagnostics = language %q, root %q; want inferred Go path %q", surface.GetLanguage(), surface.GetRootPath(), api)
	}
	if surface.GetStatus() != "unknown" || surface.GetConfidence() != 0 {
		t.Fatalf("fallback evidence = status %q confidence %v; want unknown/zero", surface.GetStatus(), surface.GetConfidence())
	}
	if !skipReadinessSurface(surface) {
		t.Fatal("degraded fallback surface should not trigger authoritative readiness checks")
	}
	handler := &connectHandler{
		surfaceDiscoverer: fakeSurfaceDiscoverer{inventory: inventory},
		commandLookup:     func(name string) (string, error) { return "/fixture/" + name, nil },
	}
	_, _, readiness, _, commands, _ := handler.evaluateReadiness(t.Context(), "demo", false)
	if readiness.GetStatus() != "degraded" || !strings.Contains(readiness.GetSummary(), "still need validation") {
		t.Fatalf("fallback readiness claims too much: %v", readiness)
	}
	for _, command := range commands {
		if command.GetCommand() == "go" {
			t.Fatal("fallback inferred Go was used as a required tool")
		}
	}
}
