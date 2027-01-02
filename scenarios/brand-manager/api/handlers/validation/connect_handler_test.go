package validation

import (
	"context"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brand-manager/internal/workspace"

	"github.com/vrooli/api-core/storage/storagetest"
	svc "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1/scenariovalidationv1connect"

	"connectrpc.com/connect"
	brandingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/validation"

	"github.com/vrooli/maturity-go/assessment"
	scenariovalidationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-validation/v1"
)

func TestValidateScenarioAttachesMetrics(t *testing.T) {
	repoRoot := t.TempDir()
	root := filepath.Join(repoRoot, "scenarios", "demo")
	writeFile(t, root, ".vrooli/service.json", `{"service":{"name":"demo","displayName":"Demo","description":"Demo scenario."}}`)
	writeFile(t, root, "ui/index.html", `<!doctype html><html><head><title>Demo</title></head><body><main>Demo</main></body></html>`)
	handler := validationClient(t, repoRoot)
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

	handler := validationClient(t, repoRoot)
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

	revision := preview.Header().Get("X-Brand-Preview-Revision")
	if len(revision) != 64 {
		t.Fatalf("missing preview revision: %q", revision)
	}
	req.Header().Set("X-Brand-Preview-Revision", revision)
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

	handler := &Handler{scenarioDir: filepath.Join(repoRoot, "scenarios")}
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

// Exercise the descriptor and Connect wire format Test Genie consumes.
func validationClient(t *testing.T, repoRoot string) svc.ScenarioValidationServiceClient {
	t.Helper()
	src, err := os.ReadFile("../../../.vrooli/test-genie.json")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repoRoot, "scenarios", "brand-manager")
	writeFile(t, dir, ".vrooli/test-genie.json", string(src))
	describer, err := assessment.LoadDescriber(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, handler := svc.NewScenarioValidationServiceHandler(assessment.Serve(&Handler{scenarioDir: filepath.Join(repoRoot, "scenarios")}, describer))
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return svc.NewScenarioValidationServiceClient(server.Client(), server.URL)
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
	handler := validationClient(t, base)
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
		var native brandingv1.BrandingScanResponse
		if err := resp.Msg.NativeDetail.UnmarshalTo(&native); err != nil {
			t.Fatal(err)
		}
		if native.Status != "issues_found" || native.Summary.Errors+native.Summary.Warnings != 3 || (native.Summary.Errors > 0) != (tc.status == scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_FAILED) {
			t.Fatalf("settings %s: native %s, %v", tc.settings, native.Status, native.Summary)
		}
		if resp.Msg.Status != tc.status || len(resp.Msg.Assessment.Findings) != 3 {
			t.Fatalf("settings %s: %s, %v", tc.settings, resp.Msg.Status, resp.Msg.Assessment.Findings)
		}
	}
}

func TestNoApplicableChecksSkipBothProjections(t *testing.T) {
	base := t.TempDir()
	writeFile(t, base, "scenarios/books/.vrooli/service.json", `{"service":{"displayName":"Books"}}`)
	resp, err := validationClient(t, base).ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: "books"}))
	if err != nil {
		t.Fatal(err)
	}
	var detail brandingv1.BrandingScanResponse
	if err := resp.Msg.NativeDetail.UnmarshalTo(&detail); err != nil {
		t.Fatal(err)
	}
	if resp.Msg.Status != scenariovalidationv1.ValidationStatus_VALIDATION_STATUS_SKIPPED || detail.Status != "skipped" || len(detail.Findings) != 0 {
		t.Fatalf("shared %v native %s (%d findings)", resp.Msg.Status, detail.Status, len(detail.Findings))
	}
	if err := assessment.ValidatePhasePresentation(resp.Msg.Assessment); err != nil {
		t.Fatal(err)
	}
}

func TestValidationAndFixShareTargetErrors(t *testing.T) {
	base := t.TempDir()
	writeFile(t, base, "scenarios/broken/.vrooli/service.json", "{")
	h := validationClient(t, base)
	for _, tc := range []struct {
		name string
		code connect.Code
	}{
		{"../demo", connect.CodeInvalidArgument},
		{"absent", connect.CodeNotFound},
		{"broken", connect.CodeFailedPrecondition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, scanErr := h.ValidateScenario(context.Background(), connect.NewRequest(&scenariovalidationv1.ValidateScenarioRequest{Scenario: tc.name}))
			_, fixErr := h.PreviewFix(context.Background(), connect.NewRequest(&scenariovalidationv1.FixRequest{Scenario: tc.name}))
			if strings.Contains(fmt.Sprint(scanErr, fixErr), base) {
				t.Fatalf("leaked repository directory: %v %v", scanErr, fixErr)
			}
			if connect.CodeOf(scanErr) != tc.code || connect.CodeOf(fixErr) != tc.code {
				t.Fatalf("want %v for both, got %v and %v", tc.code, scanErr, fixErr)
			}
		})
	}
}

func TestStalePreviewDoesNotOverwriteNewPage(t *testing.T) {
	base := t.TempDir()
	target := t.TempDir()
	writeFile(t, target, ".vrooli/service.json", `{"service":{"displayName":"Books"}}`)
	writeFile(t, target, "ui/index.html", "<head><title>Books</title></head>")
	h := validationClient(t, base)
	req := connect.NewRequest(&scenariovalidationv1.FixRequest{Scenario: "books", Path: target, RuleIds: []string{"name"}})
	preview, err := h.PreviewFix(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	const newer = "<head><title>Edited independently</title></head>"
	writeFile(t, target, "ui/index.html", newer)
	req.Header().Set("X-Brand-Preview-Revision", preview.Header().Get("X-Brand-Preview-Revision"))
	if _, err := h.ApplyFix(context.Background(), req); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("stale preview should abort, got %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(target, "ui/index.html")); err != nil || string(got) != newer {
		t.Fatalf("concurrent edit lost: %q, %v", got, err)
	}
}
