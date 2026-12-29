package checkup

import (
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
)

func doReadiness(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	response, err := Readiness(context.Background(), "local")
	if err != nil {
		t.Fatalf("build readiness: %v", err)
	}
	w := httptest.NewRecorder()
	w.Code = http.StatusOK
	if err := json.NewEncoder(w).Encode(response); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestV2ReadinessReportsOnlyMetadata(t *testing.T) {
	root := testutil.Root(t)
	if err := os.MkdirAll(filepath.Join(root, "scenarios", "alpha", ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "resources", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"},"dependencies":{"resources":{"demo":{"required":true}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "resources", "demo", "resource.json"), []byte(`{"credentials":{"descriptors":[{"logical_id":"vrooli/demo","field":"api-key","label":"Demo API key","required":true}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prior := keystore.StatusCommand
	keystore.StatusCommand = func(context.Context, string, string) ([]byte, error) {
		return []byte(`{"identity":"vrooli/demo","field":"api-key","configured":true,"provider":"native-secure-store"}`), nil
	}
	t.Cleanup(func() { keystore.StatusCommand = prior })
	releasePrior := ReleaseStatusCommand
	ReleaseStatusCommand = func(context.Context, string) ([]byte, error) {
		return []byte(`{"configured":true,"trust_anchor_match":true,"provider":"native-secure-store"}`), nil
	}
	t.Cleanup(func() { ReleaseStatusCommand = releasePrior })
	w := doReadiness(t)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); !strings.Contains(body, `"status":`) || !strings.Contains(body, `"logical_id":"vrooli/demo"`) || !strings.Contains(body, `"name":"release-authority"`) || strings.Contains(body, "secret-value") {
		t.Fatalf("readiness response = %s", body)
	}
}

func TestV2ReadinessBlocksWhenCredentialDiagnosisIsUnavailable(t *testing.T) {
	root := testutil.Root(t)
	for _, path := range []string{filepath.Join(root, "scenarios", "alpha", ".vrooli"), filepath.Join(root, ".vrooli")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	previousDoctor := keystore.DoctorCommand
	keystore.DoctorCommand = func(context.Context) ([]byte, error) {
		return nil, fmt.Errorf("diagnosis provider timed out")
	}
	t.Cleanup(func() { keystore.DoctorCommand = previousDoctor })
	previousRelease := ReleaseStatusCommand
	ReleaseStatusCommand = func(context.Context, string) ([]byte, error) {
		return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
	}
	t.Cleanup(func() { ReleaseStatusCommand = previousRelease })

	response, err := Readiness(context.Background(), "local")
	if err != nil {
		t.Fatal(err)
	}
	if response.Status == "ready" || !containsCompletionBlocker(response.Blockers, "recovery", "credential-diagnosis") {
		t.Fatalf("readiness = %+v, want an actionable credential-diagnosis blocker", response)
	}
	for _, blocker := range response.Blockers {
		if blocker.Kind == "recovery" && blocker.Name == "credential-diagnosis" && !strings.Contains(blocker.Remediation, "Retry readiness") {
			t.Fatalf("credential diagnosis blocker remediation = %q, want retry guidance", blocker.Remediation)
		}
	}
}

func TestV2ReadinessBoundsSlowCredentialDiagnosis(t *testing.T) {
	root := testutil.Root(t)
	for _, path := range []string{filepath.Join(root, "scenarios", "alpha", ".vrooli"), filepath.Join(root, ".vrooli")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	previousDoctor := keystore.DoctorCommand
	keystore.DoctorCommand = func(ctx context.Context) ([]byte, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > keystore.DoctorBudget+100*time.Millisecond {
			t.Errorf("doctor deadline = %v, want a bounded readiness budget near %v", deadline, keystore.DoctorBudget)
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}
	t.Cleanup(func() { keystore.DoctorCommand = previousDoctor })
	previousRelease := ReleaseStatusCommand
	ReleaseStatusCommand = func(context.Context, string) ([]byte, error) {
		return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
	}
	t.Cleanup(func() { ReleaseStatusCommand = previousRelease })

	startedAt := time.Now()
	response, err := Readiness(context.Background(), "local")
	if err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(startedAt); elapsed > 500*time.Millisecond {
		t.Fatalf("readiness waited %s for the slow recovery doctor, want a pending response", elapsed)
	}
	if response.Status == "ready" || !containsCompletionBlocker(response.Blockers, "recovery", "credential-diagnosis") {
		t.Fatalf("readiness = %+v, want a retryable diagnosis blocker", response)
	}
}

func containsCompletionBlocker(items []readinessdomain.CompletionBlocker, kind, name string) bool {
	for _, item := range items {
		if item.Kind == kind && item.Name == name {
			return true
		}
	}
	return false
}

func TestReleaseAuthorityReadinessNamesRemediation(t *testing.T) {
	cases := []struct {
		name   string
		output string
		status string
		want   string
	}{
		{name: "missing", output: `{"configured":false}`, status: "missing", want: "vrooli release-authority init"},
		{name: "mismatched", output: `{"configured":true,"trust_anchor_match":false}`, status: "degraded", want: "--replace-trust-anchor"},
		{name: "ready", output: `{"configured":true,"trust_anchor_match":true}`, status: "ready", want: "synchronized"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			item, _, _ := releaseAuthorityResult([]byte(tc.output), nil)
			if item.Status != tc.status || !strings.Contains(item.Detail+item.Remediation, tc.want) {
				t.Fatalf("item = %+v, want status %q and %q", item, tc.status, tc.want)
			}
		})
	}
}

func TestReleaseAuthorityReadinessCachesAvailableStatus(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32
		testutil.Swap(t, &ReleaseStatusCommand, func(context.Context, string) ([]byte, error) {
			calls.Add(1)
			return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
		})
		root := t.TempDir()
		if item, _, known := releaseAuthorityReadinessWithStatusContext(t.Context(), root); known || item.Status != "deferred" {
			t.Fatalf("first readiness item = %+v", item)
		}
		synctest.Wait()
		for range 2 {
			if item, _, known := releaseAuthorityReadinessWithStatusContext(t.Context(), root); !known || item.Status != "ready" {
				t.Fatalf("cached readiness item = %+v", item)
			}
		}
		if got := calls.Load(); got != 1 {
			t.Fatalf("status calls = %d, want one", got)
		}
	})
}

func TestReleaseAuthorityDoesNotReuseOtherRootsOrLateResults(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		first, second := t.TempDir(), t.TempDir()
		release := make(chan struct{})
		var calls atomic.Int32
		testutil.Swap(t, &ReleaseStatusCommand, func(_ context.Context, root string) ([]byte, error) {
			if root == second {
				<-release
				return []byte(`{"configured":false}`), nil
			}
			if calls.Add(1) == 1 {
				return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
			}
			return nil, fmt.Errorf("unavailable")
		})
		check := func(root, want string, known bool) {
			t.Helper()
			item, status, ok := releaseAuthorityReadinessWithStatusContext(t.Context(), root)
			if item.Status != want || ok != known || (!ok && status.Configured) {
				t.Fatalf("root %s: got %+v, %+v, %v, want %s, %v", root, item, status, ok, want, known)
			}
		}
		check(first, "deferred", false)
		synctest.Wait()
		check(first, "ready", true)
		check(second, "deferred", false)
		synctest.Wait()
		check(second, "deferred", false)
		check(first, "deferred", false)
		synctest.Wait()
		check(first, "unsupported", false)
		close(release)
		synctest.Wait()
		check(first, "unsupported", false)
	})
}

func TestV2ReadinessReportsMissingRequiredHostTool(t *testing.T) {
	root := testutil.Root(t)
	for _, path := range []string{filepath.Join(root, "scenarios", "alpha", ".vrooli"), filepath.Join(root, "internal", "tools", "missing-tool"), filepath.Join(root, ".vrooli")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"},"hostTools":[{"name":"missing_tool","required":true,"reason":"required for test"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "internal", "tools", "missing-tool", "tool.json"), []byte(`{"name":"missing_tool","commands":["vrooli-test-intentionally-missing-command"],"platforms":["linux","macos","windows"],"bundling":"host-required"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	w := doReadiness(t)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{`"status":"missing"`, `"name":"missing_tool"`, `"kind":"tool"`, `"name":"release-authority"`} {
		if !strings.Contains(body, want) {
			t.Errorf("readiness missing %s: %s", want, body)
		}
	}
	if strings.Contains(body, "integration-hub") {
		t.Fatalf("readiness fabricated an integration provider: %s", body)
	}
}

func TestV2ReadinessReportsDeclaredIntegrationsWithoutFabricatingProviders(t *testing.T) {
	root := testutil.Root(t)
	for _, path := range []string{filepath.Join(root, "scenarios", "alpha", ".vrooli"), filepath.Join(root, ".vrooli")} {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"},"integrations":[{"connector":"github-oauth","scopes":["repo:read"],"purpose":"Read project issues","required":true}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	releasePrior := ReleaseStatusCommand
	ReleaseStatusCommand = func(context.Context, string) ([]byte, error) {
		return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
	}
	t.Cleanup(func() { ReleaseStatusCommand = releasePrior })
	w := doReadiness(t)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"alpha/github-oauth"`) || !strings.Contains(w.Body.String(), "Read project issues") || !strings.Contains(w.Body.String(), "repo:read") {
		t.Fatalf("readiness = %d: %s", w.Code, w.Body.String())
	}
}

func TestV2ReadinessIncludesScenarioCredentialDeclarations(t *testing.T) {
	root := testutil.Root(t)
	if err := os.MkdirAll(filepath.Join(root, ".vrooli"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []struct {
		name   string
		fields []string
	}{
		{name: "landing-page-business-suite", fields: []string{"session-secret", "service-secret", "api-key-encryption-key", "remote-profile-encryption-key", "admin-default-password"}},
		{name: "demo-alpha", fields: []string{"first-id", "second-id", "operator-token"}},
	} {
		dir := filepath.Join(root, "scenarios", scenario.name, ".vrooli")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		descriptors := make([]string, 0, len(scenario.fields))
		for _, field := range scenario.fields {
			descriptors = append(descriptors, fmt.Sprintf(`{"logical_id":"vrooli/%s","field":"%s","label":"%s","required":true}`, scenario.name, field, field))
		}
		manifest := fmt.Sprintf(`{"service":{"name":"%s"},"credentials":{"descriptors":[%s]}}`, scenario.name, strings.Join(descriptors, ","))
		if err := os.WriteFile(filepath.Join(dir, "service.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"landing-page-business-suite":{"mode":"always_on"},"demo-alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prior := keystore.StatusCommand
	keystore.StatusCommand = func(context.Context, string, string) ([]byte, error) { return []byte(`{"configured":true}`), nil }
	t.Cleanup(func() { keystore.StatusCommand = prior })
	w := doReadiness(t)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, field := range []string{"session-secret", "service-secret", "api-key-encryption-key", "remote-profile-encryption-key", "admin-default-password", "first-id", "second-id", "operator-token"} {
		if !strings.Contains(body, `"field":"`+field+`"`) {
			t.Errorf("readiness missing scenario credential field %q: %s", field, body)
		}
	}
}

func TestV2ReadinessElevatesRequiredAbsentRecoveryToMissing(t *testing.T) {
	root := testutil.Root(t)
	for _, dir := range []string{filepath.Join(root, "scenarios", "alpha", ".vrooli"), filepath.Join(root, ".vrooli")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"},"credentials":{"descriptors":[{"logical_id":"vrooli/example","field":"api-key","required":true}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	previousDoctor := keystore.DoctorCommand
	keystore.DoctorCommand = func(context.Context) ([]byte, error) {
		return []byte(`{"recovery":{"receipt_exists":true,"entry_count":1,"uncovered":[],"required_absent":["vrooli/example:api-key"],"required_absent_details":[{"address":"vrooli/example:api-key","description":"Required key."}],"root_copy_issues":[]}}`), nil
	}
	t.Cleanup(func() { keystore.DoctorCommand = previousDoctor })
	previousRelease := ReleaseStatusCommand
	ReleaseStatusCommand = func(context.Context, string) ([]byte, error) {
		return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
	}
	t.Cleanup(func() { ReleaseStatusCommand = previousRelease })
	w := doReadiness(t)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"status":"missing"`) || !strings.Contains(w.Body.String(), `vrooli/example:api-key`) {
		t.Fatalf("readiness = %s", w.Body.String())
	}
}

func TestV2ReadinessKeepsUnrelatedGlobalRecoveryVisibleWithoutDowngradingStatus(t *testing.T) {
	root := testutil.Root(t)
	for _, dir := range []string{filepath.Join(root, "scenarios", "alpha", ".vrooli"), filepath.Join(root, ".vrooli")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "scenarios", "alpha", ".vrooli", "service.json"), []byte(`{"service":{"name":"alpha"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testutil.SettingsFile(t, root), []byte(`{"version":"1.0.0","apps":{"alpha":{"mode":"always_on"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	previousDoctor := keystore.DoctorCommand
	keystore.DoctorCommand = func(context.Context) ([]byte, error) {
		return []byte(`{"recovery":{"receipt_exists":true,"entry_count":1,"uncovered":[],"required_absent":["vrooli/unselected-release:signing-key"],"required_absent_details":[{"address":"vrooli/unselected-release:signing-key","description":"Unrelated signing key."}],"root_copy_issues":[]}}`), nil
	}
	t.Cleanup(func() { keystore.DoctorCommand = previousDoctor })
	previousRelease := ReleaseStatusCommand
	ReleaseStatusCommand = func(context.Context, string) ([]byte, error) {
		return []byte(`{"configured":true,"trust_anchor_match":true}`), nil
	}
	t.Cleanup(func() { ReleaseStatusCommand = previousRelease })
	testutil.Swap(t, &keystore.StoreAnswers, func() error { return nil })
	keystore.ForgetStoreCheck()
	// The checks run behind the first answer, which says "not known" until they end.
	body := doReadiness(t).Body.String()
	for deadline := time.Now().Add(10 * time.Second); strings.Contains(body, `"status":"not_known"`) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		body = doReadiness(t).Body.String()
	}
	if !strings.Contains(body, `"status":"ready"`) || !strings.Contains(body, `vrooli/unselected-release:signing-key`) {
		t.Fatalf("readiness = %s", body)
	}
}

// [REQ:ONB-CRED-PROJECT-SCOPE]
func TestV2ReadinessIncludesProjectScope(t *testing.T) {
	testutil.ProjectScope(t)
	answerProbes(t)
	w := doReadiness(t)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	byAddress := testutil.CredentialAddresses(t, w.Body.Bytes())
	if _, found := byAddress["vrooli/remote-desktop:username"]; !found {
		t.Fatalf("readiness credentials are missing the project scope: %s", w.Body.String())
	}
}
