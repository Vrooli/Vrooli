package server

import (
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"

	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// [REQ:ONB-TIER-BUNDLE-COMPLETENESS]
func TestV2BundleModeServesAllCatalogReadModels(t *testing.T) {
	bundle, storageRoot := testutil.Bundle(t, true)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)

	for _, endpoint := range []string{"host-requirements", "readiness"} {
		var w *httptest.ResponseRecorder
		if endpoint == "readiness" {
			w = fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.readiness.ReadinessService/GetReadiness", `{"target":"local"}`)
		} else {
			w = fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostRequirements", `{"target":"local"}`)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d: %s", endpoint, w.Code, w.Body.String())
		}
	}
	w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, fakecomputer.LibraryService+"ListApps", `{"target":"local"}`)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"alpha"`) {
		t.Fatalf("the app of the bundle is not listed: %d %s", w.Code, w.Body.String())
	}
}

func TestV2BundleModeUsesBundleLocalAppDataWithOnlyBundleRoot(t *testing.T) {
	bundle, _ := testutil.Bundle(t, true)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("VROOLI_STORAGE_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)

	for _, endpoint := range []string{"host-requirements", "readiness"} {
		var w *httptest.ResponseRecorder
		if endpoint == "readiness" {
			w = fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.readiness.ReadinessService/GetReadiness", `{"target":"local"}`)
		} else {
			w = fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostRequirements", `{"target":"local"}`)
		}
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s status = %d: %s", endpoint, w.Code, w.Body.String())
		}
	}
}

func TestV2BundleModeNamesMissingCatalogAsDegraded(t *testing.T) {
	bundle, storageRoot := testutil.Bundle(t, false)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storageRoot)

	w := fakecomputer.Do(t, New(fakecomputer.Auth()), http.MethodPost, "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostRequirements", `{"target":"local"}`)
	if w.Code != http.StatusInternalServerError || !strings.Contains(strings.ToLower(w.Body.String()), "catalog") {
		t.Fatalf("missing catalog error = %s", w.Body.String())
	}
}
