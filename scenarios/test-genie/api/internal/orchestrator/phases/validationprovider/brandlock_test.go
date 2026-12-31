package validationprovider

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"test-genie/internal/shared"
	"testing"

	"connectrpc.com/connect"
	architecturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/architecture/v1"

	"github.com/vrooli/repo-contract-go/brandlock"
)

func TestOfflineBrandingDetectsChangedIcon(t *testing.T) {
	installUnavailableProvider(t)
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".vrooli"), 0755); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	write(".vrooli/service.json", []byte(`{"branding":{"brand":"book","version":4}}`))
	write("icon.png", []byte("approved"))
	release := brandlock.New("book", 4, map[string][]byte{"icon.png": []byte("approved")})
	save := func() {
		data, err := json.Marshal(release)
		if err != nil {
			t.Fatal(err)
		}
		write(brandlock.Path, data)
	}
	save()
	run := func() *Result {
		return Run(context.Background(), Provider{Phase: "branding", ProviderScenario: "brand-manager", Optional: true}, "books", dir)
	}
	if r := run(); !r.Success || !r.Summary.Skipped || r.Summary.Warnings != 0 || len(r.Observations) < 2 {
		t.Fatalf("clean: %+v", r)
	}
	write("icon.png", []byte("changed"))
	internal := run()
	if r := internal; !r.Success || r.Summary.Warnings != 1 || r.FindingsSummary.GetWarnings() != 1 || !r.Summary.Skipped {
		t.Fatalf("internal: %+v", r)
	}
	release.Blocking = true
	save()
	external := run()
	if r := external; r.Success || r.Error == nil || r.Summary.Status != "failed" || r.FindingsSummary.GetErrors() != 1 || !strings.Contains(r.Error.Error(), "icon.png") {
		t.Fatalf("external: %+v", r)
	}
	for result, want := range map[*Result]architecturev1.FindingSeverity{
		internal: architecturev1.FindingSeverity_FINDING_SEVERITY_WARNING,
		external: architecturev1.FindingSeverity_FINDING_SEVERITY_ERROR,
	} {
		if result.Assessment != nil || len(result.Findings) != 1 || result.Findings[0].GetCode() != "ver" || result.Findings[0].GetSeverity() != want || !strings.Contains(result.Findings[0].GetMessage(), "icon.png") {
			t.Fatalf("offline finding missing or inconsistent: %+v", result)
		}
	}
	for _, obs := range external.Observations {
		if obs.GetType() == shared.ObservationSkip {
			t.Fatal("blocking drift was also reported as a skip")
		}
	}
}

func TestBrandingDistinguishesRejectedScanFromOfflineProvider(t *testing.T) {
	for _, tc := range []struct {
		code  connect.Code
		class shared.FailureClass
	}{
		{connect.CodeInvalidArgument, shared.FailureClassMisconfiguration},
		{connect.CodeFailedPrecondition, shared.FailureClassMisconfiguration},
		{connect.CodeInternal, shared.FailureClassSystem},
		{connect.CodeNotFound, shared.FailureClassMisconfiguration},
		{connect.CodeDeadlineExceeded, shared.FailureClassTimeout},
		{connect.CodeCanceled, shared.FailureClassExecution},
		{connect.CodePermissionDenied, shared.FailureClassMisconfiguration},
		{connect.CodeUnavailable, shared.FailureClassNone},
	} {
		t.Run(tc.code.String(), func(t *testing.T) {
			installProviderClient(t, "http://example.invalid", fakeClient{err: connect.NewError(tc.code, errors.New("source unreadable"))})
			r := Run(context.Background(), Provider{Phase: "branding", ProviderScenario: "brand-manager", Optional: true}, "books", t.TempDir())
			offline := tc.code == connect.CodeUnavailable
			if r.Summary.Skipped != offline || r.Success != offline || r.FailureClass != tc.class || (!offline && (r.Error == nil || !strings.Contains(r.Error.Error(), "source unreadable"))) {
				t.Fatalf("code %s: %+v", tc.code, r)
			}
		})
	}
}
