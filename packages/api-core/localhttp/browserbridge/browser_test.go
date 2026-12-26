package browserbridge

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestLeaseRequiresOneTimeBootstrapAndSameOriginAPI(t *testing.T) {
	const host = "fixture.localhost:12345"
	const appendPath = "/vrooli.source_ledger.v1.journal.JournalService/AppendEntry"
	var appCalls, apiCalls int
	lease := newBrowserLease(host, "/vrooli.source_ledger.", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		appCalls++
		w.WriteHeader(http.StatusOK)
	}), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		apiCalls++
		w.WriteHeader(http.StatusOK)
	}), time.Now())
	request := func(method, path, origin, fetchSite, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = host
		req.Header.Set("Origin", origin)
		req.Header.Set("Sec-Fetch-Site", fetchSite)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		res := httptest.NewRecorder()
		lease.ServeHTTP(res, req)
		return res
	}
	if got := request(http.MethodGet, "/", "", "none", "", nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("public request = %d", got)
	}
	if got := request(http.MethodPost, bootstrapPath, "https://elsewhere.example", "cross-site", lease.bootstrap, nil).Code; got != http.StatusForbidden {
		t.Fatalf("cross-site bootstrap = %d", got)
	}
	res := request(http.MethodPost, bootstrapPath, lease.origin, "same-origin", lease.bootstrap, nil)
	if res.Code != http.StatusNoContent {
		t.Fatalf("open session = %d: %s", res.Code, res.Body)
	}
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Domain != "" {
		t.Fatalf("private lease cookie = %+v", cookies)
	}
	if got := request(http.MethodPost, bootstrapPath, lease.origin, "same-origin", lease.bootstrap, nil).Code; got != http.StatusUnauthorized {
		t.Fatalf("bootstrap replay = %d", got)
	}
	for _, tc := range []struct {
		method, path, origin, site string
		want                       int
	}{
		{http.MethodGet, "/", "", "none", http.StatusOK},
		{http.MethodPost, appendPath, lease.origin, "same-origin", http.StatusOK},
		{http.MethodPost, appendPath, "https://elsewhere.example", "same-origin", http.StatusForbidden},
		{http.MethodPost, appendPath, lease.origin, "same-site", http.StatusForbidden},
		{http.MethodGet, appendPath, "", "cross-site", http.StatusForbidden},
		{http.MethodPost, "/", lease.origin, "same-origin", http.StatusMethodNotAllowed},
	} {
		if got := request(tc.method, tc.path, tc.origin, tc.site, "", cookies[0]).Code; got != tc.want {
			t.Errorf("%s %s from %q (%s) = %d, want %d", tc.method, tc.path, tc.origin, tc.site, got, tc.want)
		}
	}
	if appCalls != 1 || apiCalls != 1 {
		t.Fatalf("proxy calls app=%d, api=%d", appCalls, apiCalls)
	}
	lease.expiresAt = time.Now().Add(-time.Second)
	if got := request(http.MethodGet, "/", "", "same-origin", "", cookies[0]).Code; got != http.StatusUnauthorized {
		t.Fatalf("expired session = %d", got)
	}
}

func TestBootstrapAndLeaseCannotBeRoutedByProxyHeaders(t *testing.T) {
	const host = "fixture.localhost:12345"
	lease := newBrowserLease(host, "/vrooli.source_ledger.", http.NotFoundHandler(), http.NotFoundHandler(), time.Now())
	for _, hostHeader := range []string{"localhost:12345", "forwarder.example"} {
		r := httptest.NewRequest(http.MethodPost, bootstrapPath, strings.NewReader(lease.bootstrap))
		r.Host = hostHeader
		r.Header.Set("X-Forwarded-Host", host)
		r.Header.Set("Origin", lease.origin)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		w := httptest.NewRecorder()
		lease.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden || lease.used.Load() {
			t.Fatalf("forwarder %s reached bootstrap: %d", hostHeader, w.Code)
		}
	}
	request := httptest.NewRequest(http.MethodGet, bootstrapPath, nil)
	request.Host = host
	response := httptest.NewRecorder()
	lease.ServeHTTP(response, request)
	body, err := io.ReadAll(response.Result().Body)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), lease.bootstrap) || strings.Contains(string(body), lease.session) {
		t.Fatal("bootstrap application exposed server credentials")
	}
	if got := response.Header().Get("Content-Security-Policy"); !strings.Contains(got, "frame-ancestors 'none'") {
		t.Fatalf("bootstrap embedding not blocked: %s", got)
	}
	if !strings.HasSuffix(lease.link(), fmt.Sprintf("%s#%s", bootstrapPath, lease.bootstrap)) {
		t.Fatal("bootstrap link does not use a fragment")
	}
}

func TestAdditionalRPCNamespaces(t *testing.T) {
	l := newBrowserLease("localhost", "/vrooli.device_control.v1.", http.NotFoundHandler(), http.NotFoundHandler(), time.Now(), "/browser_automation_studio.v1.")
	for _, path := range []string{"/api/v1/surfaces", "/vrooli.device_control.v1.Control/Status", "/browser_automation_studio.v1.WorkflowsService/ListWorkflows"} {
		if !l.isAPI(path) {
			t.Errorf("missing API namespace for %s", path)
		}
	}
	for _, path := range []string{"/browser_automation_studio.v11.Other/List", "/unrelated.v1.Other/Call", "/apiary", "/index.html"} {
		if l.isAPI(path) {
			t.Errorf("unrelated path forwarded to private owner: %s", path)
		}
	}
	for _, name := range []string{"/", "/api/", "/..", "/public", "/foo...", "/example.v1./"} {
		if rpcNamespace.MatchString(name) {
			t.Errorf("accepted namespace %q", name)
		}
	}
}
