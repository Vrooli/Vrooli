package uxcapture

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/api-core/browsercapture"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/paths"
)

type scenarioResolverFixture struct{ ui, api string }

func (f scenarioResolverFixture) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return f.ui, nil
}
func (f scenarioResolverFixture) ResolveScenarioURL(_ context.Context, _, port string) (string, error) {
	if port == "UI_PORT" {
		return f.ui, nil
	}
	return f.api, nil
}

type scenarioCaptureFixture struct {
	request *driver.ScenarioCaptureRequest
}

func (*scenarioCaptureFixture) CapturePublicPage(context.Context, *driver.PublicCaptureRequest) (json.RawMessage, error) {
	return nil, nil
}
func (*scenarioCaptureFixture) CaptureHTMLFile(context.Context, *driver.FileCaptureRequest) (json.RawMessage, error) {
	return nil, nil
}
func (f *scenarioCaptureFixture) CaptureScenarioPage(_ context.Context, request *driver.ScenarioCaptureRequest) (json.RawMessage, error) {
	f.request = request
	manifest, err := json.Marshal(map[string]any{
		"schema_version": "ux-capture.v1", "id": "00000000-0000-4000-8000-000000000004", "captured_at": "2026-11-14T05:00:00Z",
		"source":   map[string]string{"kind": "scenario", "scenario": request.Scenario, "route": request.Route},
		"session":  map[string]string{"id": "session-test", "browser": "chromium"},
		"viewport": map[string]int{"width": 1280, "height": 720},
		"lenses": map[string]any{
			"L0": map[string]string{"status": "absent", "reason": "fixture"}, "L1": map[string]string{"status": "absent", "reason": "fixture"},
			"L2": map[string]string{"status": "absent", "reason": "fixture"}, "L3": map[string]string{"status": "absent", "reason": "fixture"},
			"L4": map[string]string{"status": "absent", "reason": "fixture"}, "L5": map[string]string{"status": "absent", "reason": "fixture"},
			"L6": map[string]string{"status": "absent", "reason": "fixture"},
		},
		"privacy": map[string]string{"redaction_status": "complete"}, "artifacts": map[string]any{},
	})
	return manifest, err
}

func TestScenarioCaptureResolvesRunningAppRootWithoutRoute(t *testing.T) {
	client := &scenarioCaptureFixture{}
	router := chi.NewRouter()
	MountScenarioHTTP(router, client, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: filepath.Join(t.TempDir(), "captures")})
	request := httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(`{"scenario":"git-control-tower"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != 201 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	if strings.Contains(response.Body.String(), "bundle_dir") {
		t.Fatal("BAS response leaked its private bundle directory")
	}
	if client.request == nil || client.request.URL != "http://localhost:4321/" || client.request.Route != "/" {
		t.Fatalf("scenario root was not resolved: %+v", client.request)
	}
	if len(client.request.AllowedOrigins) != 2 || client.request.AllowedOrigins[1] != "http://localhost:4322" {
		t.Fatalf("expected UI and API origins to be allowlisted, got %+v", client.request.AllowedOrigins)
	}
}

type scenarioVariantResolverFixture struct{ calls []string }

func (f *scenarioVariantResolverFixture) ResolveScenarioURLDefault(context.Context, string) (string, error) {
	return "http://unexpected-ui.test", nil
}
func (f *scenarioVariantResolverFixture) ResolveScenarioURL(_ context.Context, target, port string) (string, error) {
	f.calls = append(f.calls, target+":"+port)
	return "http://127.0.0.1:17144", nil
}

func TestScenarioCaptureTargetsCurrentRCLAuthoringAPIRuntime(t *testing.T) {
	client := &scenarioCaptureFixture{}
	resolver := &scenarioVariantResolverFixture{}
	router := chi.NewRouter()
	MountScenarioHTTP(router, client, resolver, paths.BrowserRoots{Captures: filepath.Join(t.TempDir(), "captures")})
	request := httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(`{"scenario":"react-component-library","scenario_variant":"authoring-api","route":"/preview/react-component-library%3ADiffViewer/harness.html?version=1.0.9-draft.1&story=default"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	if len(resolver.calls) < 1 || resolver.calls[0] != "react-component-library@authoring-api:API_PORT" {
		t.Fatalf("selected runtime resolution calls = %v; want exact RCL authoring API first", resolver.calls)
	}
	if client.request == nil || client.request.URL != "http://127.0.0.1:17144/preview/react-component-library%3ADiffViewer/harness.html?version=1.0.9-draft.1&story=default" {
		t.Fatalf("capture did not use the exact authoring API origin: %+v", client.request)
	}
	if client.request.Scenario != "react-component-library" {
		t.Fatalf("source scenario changed when selecting a runtime variant: %q", client.request.Scenario)
	}
	if len(client.request.AllowedOrigins) != 1 || client.request.AllowedOrigins[0] != "http://127.0.0.1:17144" {
		t.Fatalf("authoring API origin allowlist = %+v", client.request.AllowedOrigins)
	}
}

func TestScenarioCaptureRejectsUnscopedRuntimeVariant(t *testing.T) {
	for _, body := range []string{
		`{"scenario":"git-control-tower","scenario_variant":"authoring-api"}`,
		`{"scenario":"react-component-library","scenario_variant":"other"}`,
	} {
		router := chi.NewRouter()
		MountScenarioHTTP(router, &scenarioCaptureFixture{}, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: t.TempDir()})
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/ux-capture/scenario", strings.NewReader(body)))
		if response.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status=%d body=%s", body, response.Code, response.Body.String())
		}
	}
}

func TestCaptureEntrypointsSharePrivateBundlePersistenceOwner(t *testing.T) {
	const id = "11111111-1111-4111-8111-111111111111"
	publicRaw := json.RawMessage(`{
		"schema_version":"ux-capture.v1","id":"` + id + `","captured_at":"2026-11-14T05:00:00Z",
		"source":{"kind":"url","url":"https://example.org/"},
		"session":{"id":"session-public","browser":"chromium"},"viewport":{"width":1280,"height":720},
		"lenses":{
			"L0":{"status":"absent","reason":"fixture"},"L1":{"status":"absent","reason":"fixture"},
			"L2":{"status":"absent","reason":"fixture"},"L3":{"status":"absent","reason":"fixture"},
			"L4":{"status":"absent","reason":"fixture"},"L5":{"status":"absent","reason":"fixture"},
			"L6":{"status":"absent","reason":"fixture"}
		},"privacy":{"redaction_status":"complete"},"artifacts":{}
	}`)
	fileRaw := json.RawMessage(strings.Replace(string(publicRaw), `"kind":"url","url":"https://example.org/"`, `"kind":"file","filename":"mockup.html"`, 1))

	tests := []struct {
		name  string
		path  string
		body  string
		mount func(*chi.Mux, string)
	}{
		{name: "public URL", path: "/ux-capture/public", body: `{"url":"https://example.org/"}`, mount: func(r *chi.Mux, root string) {
			MountHTTP(r, publicCaptureStub{raw: publicRaw}, paths.BrowserRoots{Captures: root})
		}},
		{name: "local HTML", path: "/ux-capture/file", body: `{"filename":"mockup.html","html":"<html>fixture</html>"}`, mount: func(r *chi.Mux, root string) {
			MountHTTP(r, publicCaptureStub{raw: fileRaw}, paths.BrowserRoots{Captures: root})
		}},
		{name: "scenario", path: "/ux-capture/scenario", body: `{"scenario":"git-control-tower"}`, mount: func(r *chi.Mux, root string) {
			MountScenarioHTTP(r, &scenarioCaptureFixture{}, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: root})
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			router := chi.NewMux()
			tc.mount(router, root)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader(tc.body)))
			if response.Code != http.StatusCreated {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			matches, err := filepath.Glob(filepath.Join(root, "ux", "*", "manifest.json"))
			if err != nil || len(matches) != 1 {
				t.Fatalf("persisted manifests=%v err=%v, want exactly one", matches, err)
			}
			if _, err := os.Stat(filepath.Join(filepath.Dir(matches[0]), "README.md")); err != nil {
				t.Fatalf("bundle sidecar missing: %v", err)
			}
		})
	}
}

func TestScenarioCaptureForwardsBoundedWaitSelectorAndTheme(t *testing.T) {
	client := &scenarioCaptureFixture{}
	router := chi.NewRouter()
	MountScenarioHTTP(router, client, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: filepath.Join(t.TempDir(), "captures")})
	request := httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(`{"scenario":"git-control-tower","wait_selector":"[data-ready]","wait_hidden_selector":".animate-spin","theme":"dark","full_page_pixels":true}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != 201 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	if client.request == nil || client.request.WaitSelector != "[data-ready]" || client.request.WaitHiddenSelector != ".animate-spin" || client.request.Theme != "dark" || !client.request.FullPagePixels {
		t.Fatalf("capture options were not forwarded: %+v", client.request)
	}
}

func TestScenarioCaptureForwardsStrictTokenDiagnostic(t *testing.T) {
	client := &scenarioCaptureFixture{}
	router := chi.NewRouter()
	MountScenarioHTTP(router, client, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: filepath.Join(t.TempDir(), "captures")})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(`{"scenario":"git-control-tower","strict_tokens":true}`)))
	if response.Code != 201 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	if client.request == nil || !client.request.StrictTokens {
		t.Fatalf("strict-token option was not forwarded: %+v", client.request)
	}
}

func TestScenarioCaptureForwardsComponentEvidenceProfile(t *testing.T) {
	client := &scenarioCaptureFixture{}
	router := chi.NewRouter()
	MountScenarioHTTP(router, client, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: t.TempDir()})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(`{"scenario":"git-control-tower","evidence_profile":"componenttests","region_selector":"[data-story-root]"}`)))
	if response.Code != 201 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	if client.request == nil || client.request.EvidenceProfile != "componenttests" || client.request.RegionSelector != "[data-story-root]" {
		t.Fatalf("component evidence was not forwarded: %+v", client.request)
	}
}

func TestScenarioCaptureRejectsUnknownEvidenceProfileAndLongRegionSelector(t *testing.T) {
	for _, body := range []string{`{"scenario":"git-control-tower","evidence_profile":"all"}`, `{"scenario":"git-control-tower","region_selector":"` + strings.Repeat("x", 257) + `"}`} {
		router := chi.NewRouter()
		MountScenarioHTTP(router, &scenarioCaptureFixture{}, scenarioResolverFixture{ui: "http://localhost:4321"}, paths.BrowserRoots{Captures: t.TempDir()})
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(body)))
		if response.Code != 400 {
			t.Fatalf("body %s: status=%d", body[:min(len(body), 80)], response.Code)
		}
	}
}

func TestScenarioCaptureRejectsInvalidThemeAndOversizedWaitSelector(t *testing.T) {
	for _, body := range []string{
		`{"scenario":"git-control-tower","theme":"sepia"}`,
		`{"scenario":"git-control-tower","wait_selector":"` + strings.Repeat("x", 513) + `"}`,
	} {
		router := chi.NewRouter()
		MountScenarioHTTP(router, &scenarioCaptureFixture{}, scenarioResolverFixture{ui: "http://localhost:4321", api: "http://localhost:4322"}, paths.BrowserRoots{Captures: t.TempDir()})
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(body)))
		if response.Code != 400 {
			t.Fatalf("body %s: status = %d; body=%s", body[:min(len(body), 80)], response.Code, response.Body.String())
		}
	}
}

func TestScenarioCaptureRejectsNonLoopbackResolver(t *testing.T) {
	client := &scenarioCaptureFixture{}
	router := chi.NewRouter()
	MountScenarioHTTP(router, client, scenarioResolverFixture{ui: "https://example.com", api: ""}, paths.BrowserRoots{Captures: t.TempDir()})
	request := httptest.NewRequest("POST", "/ux-capture/scenario", strings.NewReader(`{"scenario":"git-control-tower"}`))
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != 424 {
		t.Fatalf("status = %d; body=%s", response.Code, response.Body.String())
	}
	if client.request != nil {
		t.Fatalf("capture ran for non-loopback target: %+v", client.request)
	}
}

func TestCleanCaptureRouteAndRedaction(t *testing.T) {
	if got, err := cleanCaptureRoute(""); err != nil || got != "/" {
		t.Fatalf("default route = %q, err=%v", got, err)
	}
	if _, err := cleanCaptureRoute("//evil.example/"); err == nil {
		t.Fatal("protocol-relative route accepted")
	}
	if got := browsercapture.RedactedRoute("/changes?owner=alice&token=secret"); got != "/changes?owner=%5BREDACTED%5D&token=%5BREDACTED%5D" {
		t.Fatalf("sensitive route query was not redacted: %q", got)
	}
}
