package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUIHandlerHealthMatchesRecognizedSchema(t *testing.T) {
	t.Setenv(buildIdentityEnv, "sha256:test-identity")
	t.Setenv(runtimeReleaseIDEnv, "release-42")
	t.Setenv(runtimeReleaseOperationIDEnv, "selection-7")
	t.Setenv(startOperationIDEnv, "startop-test")
	h := newUIHandler(t.TempDir(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("health check must not reach the API proxy")
	}))

	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("health status = %d, want %d", response.Code, http.StatusOK)
	}

	var body struct {
		Status                    string `json:"status"`
		Service                   string `json:"service"`
		Timestamp                 string `json:"timestamp"`
		BuildIdentity             string `json:"build_identity"`
		RuntimeReleaseID          string `json:"runtime_release_id"`
		RuntimeReleaseOperationID string `json:"runtime_release_operation_id"`
		StartOperationID          string `json:"start_operation_id"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode health response: %v", err)
	}
	if body.Status != "healthy" {
		t.Fatalf("status = %q, want healthy", body.Status)
	}
	if body.Service == "" {
		t.Fatal("service must be set for the control plane to recognize the response")
	}
	if body.Timestamp == "" {
		t.Fatal("timestamp must be set for the control plane to recognize the response")
	}
	if body.BuildIdentity != "sha256:test-identity" {
		t.Fatalf("build_identity = %q, want sha256:test-identity", body.BuildIdentity)
	}
	if body.RuntimeReleaseID != "release-42" || body.RuntimeReleaseOperationID != "selection-7" || body.StartOperationID != "startop-test" {
		t.Fatalf("runtime provenance = %q/%q/%q, want release-42/selection-7/startop-test",
			body.RuntimeReleaseID, body.RuntimeReleaseOperationID, body.StartOperationID)
	}
}

func TestUIHandlerHealthFailsWhenPublishedPresentationIsUnavailable(t *testing.T) {
	h := newUIHandlerWithHealth(t.TempDir(), http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), func() error {
		return errors.New("presentation store unavailable")
	})
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/health", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("health status = %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	var body struct {
		Status    string `json:"status"`
		Readiness bool   `json:"readiness"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode degraded health response: %v", err)
	}
	if body.Status != "degraded" || body.Readiness {
		t.Fatalf("degraded health = %+v", body)
	}
}

func TestUIHandlerProxiesConnectAndAPIRequests(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("ui"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newUIHandler(root, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/landing_page_business_suite.v1.LandingConfigService/GetLandingConfig" || r.URL.Path == "/api/v1/health" {
			w.WriteHeader(http.StatusCreated)
			return
		}
		http.Error(w, "unexpected path", http.StatusBadGateway)
	}))

	for _, path := range []string{
		"/landing_page_business_suite.v1.LandingConfigService/GetLandingConfig",
		"/api/v1/health",
	} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path, nil))
		if response.Code != http.StatusCreated {
			t.Fatalf("%s status = %d, want %d", path, response.Code, http.StatusCreated)
		}
	}
}

func TestUIHandlerServesStaticRoutesLocally(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("ui"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newUIHandler(root, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unexpected proxy", http.StatusBadGateway)
	}))
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusOK || response.Body.String() != "ui" {
		t.Fatalf("root response = %d %q", response.Code, response.Body.String())
	}
}

func TestUIHandlerServesClientEntryForDirectPublicRoutes(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html><head></head><body>ui</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newUIHandler(root, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unexpected proxy", http.StatusBadGateway)
	}))
	for _, path := range []string{"/apps/aquila", "/apps/aquila/download", "/checkout", "/services/company-market-scan", "/contact", "/privacy", "/terms", "/thank-you", "/account/credits"} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `<base href="/">`) {
			t.Fatalf("%s response = %d %q", path, response.Code, response.Body.String())
		}
	}
}

func TestUIHandlerServesBrandedNotFoundWithRealStatus(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html><head></head><body>ui</body></html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	h := newUIHandler(root, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "unexpected proxy", http.StatusBadGateway)
	}))
	for path, wantEntry := range map[string]bool{"/no-such-page": true, "/pricing/old/link": true, "/assets/missing.js": false} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, response.Code)
		}
		if got := strings.Contains(response.Body.String(), "<body>ui</body>"); got != wantEntry {
			t.Fatalf("%s served client entry = %v, want %v: %q", path, got, wantEntry, response.Body.String())
		}
	}
}

func TestUIHandlerForwardsCrawlerDocumentsToAPI(t *testing.T) {
	var proxied []string
	h := newUIHandler(t.TempDir(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = append(proxied, r.URL.Path)
		_, _ = w.Write([]byte("crawler"))
	}))
	for _, path := range []string{"/robots.txt", "/sitemap.xml"} {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
		if response.Code != http.StatusOK || response.Body.String() != "crawler" {
			t.Fatalf("%s response = %d %q", path, response.Code, response.Body.String())
		}
	}
	if strings.Join(proxied, ",") != "/robots.txt,/sitemap.xml" {
		t.Fatalf("proxied = %v", proxied)
	}
}

func TestUIHandlerForwardsConsumerKeySetToAPI(t *testing.T) {
	// Bundled consumers (Aquila) verify signed leases against the public
	// origin, so the exact JWKS path must reach the API. Any other well-known
	// path must stay with the UI server rather than be forwarded wholesale.
	var proxied []string
	h := newUIHandler(t.TempDir(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxied = append(proxied, r.URL.Path)
		_, _ = w.Write([]byte("jwks"))
	}))
	response := httptest.NewRecorder()
	h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/.well-known/jwks.json", nil))
	if response.Code != http.StatusOK || response.Body.String() != "jwks" {
		t.Fatalf("jwks response = %d %q", response.Code, response.Body.String())
	}
	other := httptest.NewRecorder()
	h.ServeHTTP(other, httptest.NewRequest(http.MethodGet, "/.well-known/other.json", nil))
	if other.Code != http.StatusNotFound {
		t.Fatalf("non-jwks well-known status = %d, want %d", other.Code, http.StatusNotFound)
	}
	if strings.Join(proxied, ",") != "/.well-known/jwks.json" {
		t.Fatalf("proxied = %v", proxied)
	}
}

func TestUIHandlerMakesSocialImagesAbsoluteFromConfiguredBase(t *testing.T) {
	root := t.TempDir()
	index := `<html><head><meta property="og:image" content="/public/og-image.jpg" /><meta name="twitter:image" content="./public/og-image.jpg" /><link rel="icon" href="/public/favicon.ico" /></head><body>ui</body></html>`
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(index), 0o600); err != nil {
		t.Fatal(err)
	}
	for base, want := range map[string]string{
		"https://shop.example.test/": `content="https://shop.example.test/public/og-image.jpg"`,
		"":                           `public/og-image.jpg"`,
		"javascript:alert(1)":        `public/og-image.jpg"`,
	} {
		h := newUIHandlerWithOptions(root, http.NotFoundHandler(), nil, func() string { return base })
		response := httptest.NewRecorder()
		h.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
		body := response.Body.String()
		if strings.Count(body, want) != 2 || !strings.Contains(body, `href="/public/favicon.ico"`) {
			t.Fatalf("base %q: body = %s", base, body)
		}
	}
}

func TestEntryCanonical(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html><head></head></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{"https://vrooli.com/", "https://example.com", "https://WWW.Example.org.:443", "https://site.test/?q=1", ""} {
		h := newUIHandlerWithOptions(root, http.NotFoundHandler(), nil, func() string { return base })
		for _, path := range []string{"/", "/apps/aquila", "/apps/vega", "/terms", "/contact", "/privacy", "/account", "/checkout", "/apps/vega/download", "/missing"} {
			r := httptest.NewRequest("GET", "https://untrusted.test"+path, nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			body := w.Body.String()
			public := path != "/account" && path != "/checkout" && path != "/apps/vega/download" && path != "/missing"
			if public && base == "https://vrooli.com/" {
				if !strings.Contains(body, `<link rel="canonical" href="https://vrooli.com`+path+`">`) || strings.Count(body, `rel="canonical"`) != 1 {
					t.Fatal(path, body)
				}
			} else if strings.Contains(body, "canonical") {
				t.Fatal(path, body)
			}
			if public == (w.Header().Get("X-Robots-Tag") != "") {
				t.Fatal(path, w.Header())
			}
		}
	}
}

func TestWebsiteVerificationPublicDocuments(t *testing.T) {
	handler := newUIHandlerWithOptions("public", http.NotFoundHandler(), nil, func() string { return "https://configured.test/" })
	for _, path := range []string{"/services/website-verification/", "/services/website-verification/agents/"} {
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, httptest.NewRequest("GET", "https://untrusted.example"+path, nil))
		body := res.Body.String()
		if res.Code != 200 || !strings.Contains(body, `rel="canonical" href="https://configured.test`+path+`"`) ||
			!strings.Contains(body, "offer.json") || strings.Contains(body, "<base ") || res.Header().Get("X-Verification-Rehearsal") != "" {
			t.Errorf("expected an indexable static document with relative evidence links at %s, got HTTP %d", path, res.Code)
		}
	}
}

func TestWebsiteVerificationPreviewCanonicalAndIndexing(t *testing.T) {
	const route = "/services/website-verification/"
	const configured = "https://public.test"
	for _, c := range []struct {
		origin, path, testMode, robots string
		status                         int
	}{
		{"", route, "", "noindex, nofollow", 200},
		{"https://example.com", route + "agents/", "", "noindex, nofollow", 200},
		{configured, route + "?variant=trial", "", "noindex, nofollow", 200},
		{configured, route + "agents/?variant_slug=trial", "", "noindex, nofollow", 200},
		{configured, route, "1", "noindex, nofollow", 200},
		{configured, route + "?utm_medium=local", "", "", 200},
		{configured, route + "sample/before/report.zip", "", "noindex", 200},
		{configured, route + "index.html", "", "", 301},
		{configured, route + "agents", "", "", 301},
	} {
		t.Run(c.origin+c.path+c.testMode, func(t *testing.T) {
			handler := newUIHandlerWithOptions("public", http.NotFoundHandler(), nil, func() string { return c.origin })
			res := httptest.NewRecorder()
			req := httptest.NewRequest("GET", "https://untrusted.invalid"+c.path, nil)
			req.Header.Set("X-Vrooli-Test-Mode", c.testMode)
			handler.ServeHTTP(res, req)
			if res.Code != c.status || res.Header().Get("X-Robots-Tag") != c.robots || strings.Contains(res.Body.String(), "untrusted.invalid") || strings.Contains(res.Header().Get("Location"), "untrusted.invalid") {
				t.Fatalf("unexpected preview response status=%d headers=%v", res.Code, res.Header())
			}
			if res.Code == 200 && c.robots == "" {
				for _, tag := range []string{`property="og:image"`, `name="twitter:image"`} {
					if !strings.Contains(res.Body.String(), `<meta `+tag+` content="https://public.test/public/og-image.jpg">`) {
						t.Fatalf("missing site-owned image for %s", tag)
					}
				}
			}
			if c.origin != configured && strings.Contains(res.Body.String(), `rel="canonical"`) {
				t.Fatal("unconfigured service exposed a canonical URL")
			}
		})
	}
}

func TestPublishedDocumentHead(t *testing.T) {
	const route = "/apps/aquila"
	const valid = `{"presentation":{"mode":"app_detail","page":{"title":"Aquila $1 </title>","description":"Agents & \"files\"","locale":"en","blocks":[{}]},"diagnostics":{"locale":"en","requestedRoute":"/apps/aquila","resolvedRoute":"/apps/aquila","resolvedRevision":"revision","resolvedVariant":"control","blockDigest":"digest"}}}`
	for _, tc := range []struct {
		name, path, data string
		want             bool
	}{
		{"published", route, valid, true},
		{"wrong route", route, strings.ReplaceAll(valid, route, "/apps/vega"), false},
		{"preview", route, strings.Replace(valid, `"diagnostics":{`, `"diagnostics":{"preview":true,`, 1), false},
		{"fallback", route, strings.Replace(valid, `{"presentation"`, `{"fallback":true,"presentation"`, 1), false},
		{"variant", route + "?variant=demo", valid, false},
		{"unavailable", route, "{}", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var input map[string]string
				if json.NewDecoder(r.Body).Decode(&input) != nil || input["route"] != route || r.Header.Get("Cookie") != "" {
					t.Error("incorrect public request")
				}
				_, _ = w.Write([]byte(tc.data))
			}))
			defer api.Close()
			h := newUIHandlerWithDocuments(".", http.NotFoundHandler(), nil, func() string { return "https://configured.test" }, api.URL)
			w := httptest.NewRecorder()
			r := httptest.NewRequest("GET", tc.path, nil)
			r.Header.Set("Cookie", "private=example")
			h.ServeHTTP(w, r)
			body := w.Body.String()
			if w.Code != 200 || strings.Count(body, "<title>") != 1 || !strings.Contains(body, `rel="canonical" href="https://configured.test/apps/aquila"`) {
				t.Fatal("missing document or canonical")
			}
			if tc.want {
				if strings.Count(body, "Aquila $1 &lt;/title&gt;") != 3 || strings.Count(body, "Agents &amp; &#34;files&#34;") != 3 {
					t.Fatal("expected escaped document, Open Graph and Twitter metadata")
				}
			} else if !strings.Contains(body, "<title>Vrooli</title>") {
				t.Fatal("unqualified metadata")
			}
		})
	}
}
