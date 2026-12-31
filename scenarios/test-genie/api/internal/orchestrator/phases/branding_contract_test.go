//go:build brand_manager_contract

package phases

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"test-genie/internal/orchestrator/phases/validationprovider"
	"test-genie/internal/orchestrator/workspace"
)

// TestBrandingContract in brand-manager/api/handlers/validation builds this
// consumer and supplies the isolated app directory and loopback provider.
func TestBrandingConsumer(t *testing.T) {
	apps, url := os.Getenv("BRAND_MANAGER_CONTRACT_APPS"), os.Getenv("BRAND_MANAGER_API_BASE_URL")
	if apps == "" || url == "" {
		t.Fatal("run TestBrandingContract from Brand Manager")
	}
	spec, ok := DefaultCatalog().Lookup("branding")
	if !ok || spec.Runner == nil {
		t.Fatal("branding descriptor has no runner")
	}
	old := validationprovider.ResolveBaseURL
	t.Cleanup(func() { validationprovider.ResolveBaseURL = old })
	validationprovider.ResolveBaseURL = func(_ context.Context, provider string) (string, error) {
		if provider != "brand-manager" {
			return "", fmt.Errorf("wrong provider %q", provider)
		}
		return url, nil
	}
	run := func(t *testing.T, app, wantStatus, wantClass string) RunReport {
		t.Helper()
		env := workspace.Environment{
			RunID: "branding-contract", ScenarioName: app, ScenarioDir: filepath.Join(apps, app), ArtifactRoot: t.TempDir(),
		}
		report := spec.Runner(t.Context(), env, io.Discard)
		if report.NotEvaluated || report.Skipped != (wantStatus == "skipped") || (report.Err != nil) != (wantStatus == "failed") || report.FailureClassification != wantClass {
			t.Fatalf("want %s %s, got skip=%v class=%q err=%v observations=%v", wantStatus, wantClass, report.Skipped, report.FailureClassification, report.Err, report.Observations)
		}
		// Check the persisted result as well as the in-memory phase outcome.
		data, err := os.ReadFile(filepath.Join(env.ArtifactRoot, "coverage", "runs", env.RunID, "phase-results", "branding.json"))
		if err != nil {
			t.Fatal(err)
		}
		var pointer struct {
			Status  string
			Count   int `json:"finding_count"`
			Summary validationprovider.Summary
		}
		if err := json.Unmarshal(data, &pointer); err != nil {
			t.Fatal(err)
		}
		if pointer.Status != wantStatus || pointer.Count != len(report.Findings) || pointer.Summary.Scenario != app {
			t.Fatalf("inconsistent phase pointer: %s", data)
		}
		if local := report.Assessment.GetLocal(); local != nil && (pointer.Summary.LocalUnknownCount != int(local.UnknownCount) || pointer.Summary.LocalClean != local.Clean) {
			t.Fatalf("phase pointer lost the coverage signal: %s", data)
		}
		return report
	}
	for _, tc := range []struct {
		app, status, class        string
		warnings, errors, unknown int32
	}{
		{"partial", "passed", "", 3, 0, 2},
		{"blocked", "failed", FailureClassTestFailure, 0, 3, 2},
		{"approved", "passed", "", 0, 0, 0},
		{"unlinked", "passed", "", 0, 0, 1},
		{"headless", "skipped", "", 0, 0, 5},
	} {
		t.Run(tc.app, func(t *testing.T) {
			r := run(t, tc.app, tc.status, tc.class)
			counts, local := r.FindingsSummary, r.Assessment.GetLocal()
			if r.NativeDetail == nil || local == nil || local.UnknownCount != tc.unknown || local.Clean != (tc.app == "approved") {
				t.Fatalf("unexpected coverage: local=%v, native=%t", local, r.NativeDetail != nil)
			}
			if counts == nil || counts.Warnings != tc.warnings || counts.Errors != tc.errors || len(r.Findings) != int(tc.warnings+tc.errors) {
				t.Fatalf("finding counts %v, normalized findings %v", counts, r.Findings)
			}
			if tc.warnings+tc.errors > 0 {
				want := map[string]bool{"name": true, "link": true, "icon": true}
				for _, f := range r.Findings {
					if !want[f.Code] || f.StableId == "" || f.Suggestion == "" {
						t.Fatalf("missing or duplicated remediation: %v", f)
					}
					delete(want, f.Code)
				}
			}
			if tc.errors > 0 && !strings.Contains(r.Remediation, "brand-manager provider validate "+tc.app) {
				t.Fatalf("missing CLI remediation: %s", r.Remediation)
			}
			for _, obs := range r.Observations {
				if tc.unknown > 0 && obs.Prefix == "SUCCESS" {
					t.Fatalf("incomplete evidence rendered as success: %s", obs.Text)
				}
			}
		})
	}
	for _, app := range []string{"absent", "missing", "malformed", "broken"} {
		t.Run(app, func(t *testing.T) {
			r := run(t, app, "failed", FailureClassMisconfiguration)
			if r.Assessment != nil || r.Remediation == "" || strings.Contains(r.Err.Error(), apps) {
				t.Fatalf("misleading or unsafe diagnostic: %v, remediation %q", r.Err, r.Remediation)
			}
		})
	}

	// Simulate failed discovery, leaving the real offline verifier in place.
	validationprovider.ResolveBaseURL = func(context.Context, string) (string, error) { return "", errors.New("offline") }
	t.Run("offline-approved", func(t *testing.T) {
		r := run(t, "approved", "skipped", "")
		if r.Assessment != nil || len(r.Findings) > 0 {
			t.Fatalf("offline verification invented an assessment or finding: %+v", r)
		}
	})
	t.Run("offline-drift", func(t *testing.T) {
		r := run(t, "drift", "failed", FailureClassTestFailure)
		if r.Assessment != nil || len(r.Findings) != 1 || r.Findings[0].Code != "ver" || r.Findings[0].StableId == "" || !strings.Contains(r.Findings[0].Message, "ui/public/book.png") {
			t.Fatalf("wrong offline evidence: %+v", r)
		}
	})
}
