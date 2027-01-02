package ai_service

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func apiModuleRoot(t *testing.T) string {
	t.Helper()
	root, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			return root
		}
		parent := filepath.Dir(root)
		if parent == root {
			t.Fatal("could not locate API module root")
		}
		root = parent
	}
}

// Verify the executable journey detects a missing feature check. The
// overlay changes a single decision in a temporary copy of the router.
func TestBrowserExecutableJourneyRejectsGateRemovalMutation(t *testing.T) {
	apiDir := apiModuleRoot(t)
	productionSource := filepath.Join(apiDir, "browser", "handlers", "ai", "route.go")
	source, err := os.ReadFile(productionSource)
	if err != nil {
		t.Fatal(err)
	}
	const check = "!CanUseBrowserCredits(ctx)"
	if strings.Count(string(source), check) != 1 {
		t.Fatal("expected a single browser credit decision to mutate")
	}
	mutant := strings.Replace(string(source), check, "false", 1)

	tmp := t.TempDir()
	mutantPath := filepath.Join(tmp, "route.go")
	if err := os.WriteFile(mutantPath, []byte(mutant), 0o600); err != nil {
		t.Fatal(err)
	}
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{productionSource: mutantPath}})
	if err != nil {
		t.Fatal(err)
	}
	overlayPath := filepath.Join(tmp, "overlay.json")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "go", "test", "-overlay", overlayPath, "-run", "^TestBrowserExecutableLeaseAttackJourney$", "-count=1")
	command.Dir = filepath.Join(apiDir, "browser", "handlers", "ai_service")
	output, err := command.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("mutated integration test did not finish: %v\n%s", ctx.Err(), output)
	}
	if err == nil {
		t.Fatalf("production journey passed after removing the feature check:\n%s", output)
	}
	if !strings.Contains(string(output), "--- FAIL: TestBrowserExecutableLeaseAttackJourney") ||
		!strings.Contains(string(output), "forged entitlement must not authorize paid inference") {
		t.Fatalf("mutation did not fail at the forged-lease denial assertion:\n%s", output)
	}
}
