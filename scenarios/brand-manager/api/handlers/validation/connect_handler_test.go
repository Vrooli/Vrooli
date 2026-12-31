package validation

import (
	"brand-manager/internal/workspace"
	"context"
	"encoding/json"
	"github.com/vrooli/api-core/storage/storagetest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/maturity-go/assessment"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

func TestValidateScenarioAttachesMetrics(t *testing.T) {
	repoRoot := t.TempDir()
	root := filepath.Join(repoRoot, "scenarios", "demo")
	writeFile(t, root, ".vrooli/service.json", `{"service":{"name":"demo","displayName":"Demo","description":"Demo scenario."}}`)
	writeFile(t, root, "ui/index.html", `<!doctype html><html><head><title>Demo</title></head><body><main>Demo</main></body></html>`)
	writeMaturitySpec(t, repoRoot)

	handler := &Handler{repoRoot: repoRoot}
	resp, err := handler.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo"}))
	if err != nil {
		t.Fatalf("ValidateScenario returned error: %v", err)
	}
	if resp.Msg.GetMetrics() == nil {
		t.Fatal("ValidateScenario must attach execution metrics")
	}
	if resp.Msg.GetMetrics().GetWallClockMs() < 0 {
		t.Fatalf("wall_clock_ms = %d, want non-negative", resp.Msg.GetMetrics().GetWallClockMs())
	}
	if err := assessment.ValidatePhasePresentation(resp.Msg.GetAssessment()); err != nil {
		t.Fatalf("direct response must carry canonical phase presentation: %v", err)
	}
}

func TestFixRPCPreviewAndApply(t *testing.T) {
	repoRoot := t.TempDir()
	root := filepath.Join(repoRoot, "scenarios", "demo")
	writeFile(t, root, ".vrooli/service.json", `{"service":{"name":"demo","displayName":"Demo","description":"Demo scenario."}}`)
	writeFile(t, root, "ui/index.html", `<!doctype html><html><head><title>Demo</title></head><body></body></html>`)

	handler := &Handler{repoRoot: repoRoot}
	req := connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: "demo",
		RuleIds:  []string{"name"},
	})

	preview, err := handler.PreviewFix(context.Background(), req)
	if err != nil {
		t.Fatalf("PreviewFix returned error: %v", err)
	}
	if got := len(preview.Msg.GetCandidates()); got != 1 {
		t.Fatalf("PreviewFix candidates = %d, want 1", got)
	}
	if preview.Msg.GetCandidates()[0].GetApplied() {
		t.Fatal("PreviewFix candidate must not be marked applied")
	}
	if b, err := os.ReadFile(filepath.Join(root, "ui/index.html")); err != nil || strings.Contains(string(b), "apple-mobile-web-app-title") {
		t.Fatalf("PreviewFix wrote phone labels or unexpected stat error: %v", err)
	}

	applied, err := handler.ApplyFix(context.Background(), req)
	if err != nil {
		t.Fatalf("ApplyFix returned error: %v", err)
	}
	if got := len(applied.Msg.GetCandidates()); got != 1 {
		t.Fatalf("ApplyFix candidates = %d, want 1", got)
	}
	if !applied.Msg.GetCandidates()[0].GetApplied() {
		t.Fatal("ApplyFix candidate must be marked applied")
	}
	if b, err := os.ReadFile(filepath.Join(root, "ui/index.html")); err != nil || !strings.Contains(string(b), "apple-mobile-web-app-title") {
		t.Fatalf("ApplyFix did not write phone labels: %v", err)
	}
}

func TestApplyFixWithoutCandidatesDoesNotClaimAWrite(t *testing.T) {
	repoRoot := t.TempDir()
	root := filepath.Join(repoRoot, "scenarios", "demo")
	writeFile(t, root, ".vrooli/service.json", `{"service":{"name":"demo","displayName":"Demo","description":"Demo scenario."}}`)
	// This already has the only requested deterministic artifact, so ApplyFix
	// returns no candidates and must not describe the operation as a write.
	writeFile(t, root, "ui/index.html", `<head><title>Demo</title><meta name="application-name" content="Demo"></head>`)

	handler := &Handler{repoRoot: repoRoot}
	resp, err := handler.ApplyFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{
		Scenario: "demo",
		RuleIds:  []string{"name"},
	}))
	if err != nil {
		t.Fatalf("ApplyFix returned error: %v", err)
	}
	if resp.Msg.GetApplied() || len(resp.Msg.GetCandidates()) != 0 {
		t.Fatalf("empty apply = %+v, want applied=false with no candidates", resp.Msg)
	}
}

func writeMaturitySpec(t *testing.T, repoRoot string) {
	t.Helper()
	spec := assessment.Spec{
		Provider: "brand-manager",
		Phase:    "branding",
		Version:  "test",
		Levels: []assessment.Level{
			{ID: "L0", Name: "base"},
			{ID: "L1", Name: "ready"},
		},
		Findings: map[string]assessment.FindingMapping{},
		Fallback: assessment.FallbackPolicy{
			LocalLevelImpact: "L1",
			GlobalImpact:     assessment.ImpactHardeningGap,
			Dimension:        "branding",
			SeverityDefault:  "SEVERITY_WARNING",
		},
	}
	raw, err := json.Marshal(map[string]any{
		"scenario": "brand-manager",
		"phase":    "branding",
		"maturity": spec,
	})
	if err != nil {
		t.Fatalf("marshal descriptor: %v", err)
	}
	writeFile(t, filepath.Join(repoRoot, "scenarios", "brand-manager"), ".vrooli/test-genie.json", string(raw))
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	abs := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(abs), 0o750); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(abs), err)
	}
	if err := os.WriteFile(abs, []byte(content), 0o600); err != nil {
		t.Fatalf("write %s: %v", abs, err)
	}
}
func TestMain(m *testing.M) { os.Exit(storagetest.RunWithIsolatedStorage(m)) }

func TestReleaseStatusUsesOnlyExplicitAudience(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "scenarios", "demo")
	writeFile(t, root, ".vrooli/service.json", `{"service":{"displayName":"Demo"}}`)
	writeFile(t, root, "ui/index.html", "<head><title>Demo</title></head>")
	src, err := os.ReadFile("../../../.vrooli/test-genie.json")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, base, "scenarios/brand-manager/.vrooli/test-genie.json", string(src))
	handler := &Handler{repoRoot: base}
	home, err := workspace.Root()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(filepath.Join(home, "settings.json"))
	for _, tc := range []struct {
		settings string
		status   scenariovalidationv1.ValidationStatus
	}{
		{`{}`, scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED},
		{`{"outside":["demo"]}`, scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED},
		{`{"outside":["demo"],"stop":false}`, scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_PASSED},
	} {
		writeFile(t, home, "settings.json", tc.settings)
		resp, e := handler.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "demo"}))
		if e != nil {
			t.Fatal(e)
		}
		if resp.Msg.Status != tc.status || len(resp.Msg.Assessment.Findings) != 3 {
			t.Fatalf("settings %s: %s, %v", tc.settings, resp.Msg.Status, resp.Msg.Assessment.Findings)
		}
	}
}
