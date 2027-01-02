package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	libraryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library"
	setupv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/setup"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/testutil/fakecomputer"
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

// Starting a packaged API from a checkout lets repository discovery succeed
// even with VROOLI_ROOT unset. Exercise the two reads that decide the first page.
func TestBundleFirstVisitWithoutCheckout(t *testing.T) {
	bundle, storage := testutil.Bundle(t, true)
	t.Chdir(bundle)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("VROOLI_SOURCE_ROOT", "")
	t.Setenv("VROOLI_STATE_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storage)
	t.Setenv("PATH", t.TempDir())
	answerProbes(t)
	server := New(fakecomputer.Auth())
	for method, want := range map[string]string{
		fakecomputer.LibraryService + "GetOverview": "VROOLI_STORAGE_ROOT+BUNDLE_ROOT",
		setupService + "GetSetup":                   "SETUP_STANDING_NEW",
		fakecomputer.LibraryService + "ListApps":    "alpha",
	} {
		w := doPost(t, server, method, `{"target":"local"}`)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d %s", method, w.Code, w.Body.String())
		}
	}
}

// A manifest-only installation like .6 must explain the same repair in
// both customer paths. A failed lookup is not an empty or disconnected site.
func TestManifestOnlyBundleRefusesUnverifiedWork(t *testing.T) {
	bundle, storage := testutil.Bundle(t, true)
	t.Chdir(bundle)
	for _, key := range []string{"VROOLI_ROOT", "VROOLI_SOURCE_ROOT", "VROOLI_STATE_ROOT"} {
		t.Setenv(key, "")
	}
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storage)
	t.Setenv("PATH", t.TempDir())
	answerProbes(t)
	server := New(fakecomputer.Auth())
	read := func(method string) []byte {
		t.Helper()
		w := doPost(t, server, method, `{"target":"local","refresh":true}`)
		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", method, w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	apps := &libraryv1.ListAppsResponse{}
	if err := protojson.Unmarshal(read(fakecomputer.LibraryService+"ListApps"), apps); err != nil {
		t.Fatal(err)
	}
	choices := &setupv1.ListWantsResponse{}
	if err := protojson.Unmarshal(read(setupService+"ListWants"), choices); err != nil {
		t.Fatal(err)
	}
	site := apps.Site
	if !site.GetDesktop() || site.Reachable || site.Fresh || site.CanRefresh || !strings.Contains(site.RefusedReason, "Repair") || choices.Site.GetRefusedReason() != site.RefusedReason {
		t.Fatalf("inconsistent app list and task inventory: %v / %v", site, choices.Site)
	}
	if len(choices.Wants) == 0 {
		t.Fatal("no task explanations")
	}
	for _, one := range choices.Wants {
		if one.Available || one.WhyNot == "" || one.DownloadBytes != nil || one.GetEligibility().GetState() == libraryv1.Availability_AVAILABILITY_READY {
			t.Fatalf("unverified task acquired an offer or a price: %v", one)
		}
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

const (
	hostList   = "/vrooli.vrooli_onboarding.v1.host.HostService/ListHostRequirements"
	checkReady = "/vrooli.vrooli_onboarding.v1.readiness.ReadinessService/GetReadiness"
)

func requireCatalogProblem(t *testing.T, server *Server, procedure, section string) {
	t.Helper()
	w := doPost(t, server, procedure, `{"target":"local"}`)
	var problem struct{ Code, Message string }
	if err := json.Unmarshal(w.Body.Bytes(), &problem); err != nil || w.Code != http.StatusBadRequest ||
		problem.Code != "failed_precondition" || w.Header().Get("Vrooli-Catalog-Missing") != section ||
		!strings.Contains(problem.Message, "Repair the installation") || !strings.Contains(problem.Message, "try again") {
		t.Fatalf("%s: %d %s %s", procedure, w.Code, w.Header().Get("Vrooli-Catalog-Missing"), w.Body.String())
	}
	for _, diagnostic := range []string{"catalog/", "BUNDLE_ROOT", "VROOLI_ROOT", "open ", "stat ", os.TempDir()} {
		if strings.Contains(w.Body.String(), diagnostic) {
			t.Fatalf("private diagnostic %q in %s", diagnostic, w.Body.String())
		}
	}
}

// [REQ:ONB-TIER-NO-STEP-ERROR]
func TestBundleMissingToolsBlocksSetupUntilRepaired(t *testing.T) {
	bundle, storage := testutil.Bundle(t, false)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storage)
	server := New(fakecomputer.Auth())
	for _, procedure := range []string{hostList, checkReady, fakecomputer.LibraryService + "GetOverview", setupService + "GetSetup", setupService + "ListWants", setupService + "PlanSetup"} {
		requireCatalogProblem(t, server, procedure, "tools")
	}
	testutil.Write(t, filepath.Join(bundle, "catalog", "internal", "tools", "tmux", "tool.json"), `{"name":"tmux","commands":["tmux"]}`)
	for procedure, want := range map[string]string{hostList: "tmux", fakecomputer.LibraryService + "ListApps": "alpha", setupService + "ListWants": "wants"} {
		w := doPost(t, server, procedure, `{"target":"local"}`)
		if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), want) {
			t.Fatalf("after repair %s: %d %s", procedure, w.Code, w.Body.String())
		}
	}
}

func TestBundleAppFolderLostAfterPackaging(t *testing.T) {
	bundle, storage := testutil.Bundle(t, true)
	t.Setenv("VROOLI_ROOT", "")
	t.Setenv("BUNDLE_ROOT", bundle)
	t.Setenv("VROOLI_STORAGE_ROOT", storage)
	apps := filepath.Join(bundle, "catalog", "scenarios")
	if err := os.Rename(apps, apps+"-gone"); err != nil {
		t.Fatal(err)
	}
	server := New(fakecomputer.Auth())
	for _, procedure := range []string{hostList, checkReady, fakecomputer.LibraryService + "GetOverview", setupService + "GetSetup"} {
		requireCatalogProblem(t, server, procedure, "apps")
	}
}

// A bundle can intentionally omit whole sections that none of its apps need.
func TestBundleRequiresOnlyCatalogsItsAppsNeed(t *testing.T) {
	for _, test := range []struct {
		part, declaration, directory string
	}{
		{"parts", `"dependencies":{"resources":{"demo":{"required":true}}}`, "resources"},
		{"safeguards", `"hostSafeguards":[{"name":"lock","required":true}]`, "internal/safeguards"},
		{"", `"hostTools":[{"name":"optional","required":false}]`, "internal/tools"},
	} {
		t.Run(test.directory, func(t *testing.T) {
			bundle, storage := testutil.Bundle(t, true)
			t.Setenv("VROOLI_ROOT", "")
			t.Setenv("BUNDLE_ROOT", bundle)
			t.Setenv("VROOLI_STORAGE_ROOT", storage)
			dir := filepath.Join(bundle, "catalog", test.directory)
			if err := os.Rename(dir, dir+"-gone"); err != nil {
				t.Fatal(err)
			}
			testutil.Write(t, filepath.Join(bundle, "catalog", "scenarios", "alpha", ".vrooli", "service.json"), `{"service":{"name":"alpha"},`+test.declaration+`}`)
			server := New(fakecomputer.Auth())
			if test.part != "" {
				requireCatalogProblem(t, server, setupService+"GetSetup", test.part)
				return
			}
			if w := doPost(t, server, setupService+"ListWants", `{"target":"local"}`); w.Code != http.StatusOK {
				t.Fatalf("an optional tool stopped setup: %d %s", w.Code, w.Body.String())
			}
		})
	}
}
