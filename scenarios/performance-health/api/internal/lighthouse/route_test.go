package lighthouse

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestReviewedSelection(t *testing.T) {
	valid := func(scenario, route string, loads uint32) bool {
		_, ok := SelectRoute(scenario, route, "", loads)
		return ok
	}
	for _, slug := range []string{"device-control", "workflow-health@convergence"} {
		for _, route := range []string{"/", "/ui/runs", "/about.html"} {
			require.True(t, valid(slug, route, 3))
			require.True(t, valid(slug, route, 1))
		}
	}
	for _, route := range []string{"https://test.invalid/", "//other", "/a/", "/../x", "/../", "/a//b", "/a?", "/a?q", "/a#", "/a%2f", "/a\\b", ""} {
		require.False(t, valid("demo", route, 3), route)
	}
	for _, slug := range []string{"", "../host", "node/foo", "a@", "a@@b", "a@foo/bar", " name ", "a?x"} {
		require.False(t, valid(slug, "/", 3), slug)
	}
	for _, loads := range []uint32{0, 2, 4, 100} {
		require.False(t, valid("demo", "/", loads))
	}
}

func TestReviewedURLSelection(t *testing.T) {
	for _, origin := range []string{"http://127.0.0.1:8100", "http://[::1]:65535", "http://localhost:8021"} {
		selection, ok := SelectRoute("demo@review", "", origin+"/clean/path", 1)
		require.True(t, ok, origin)
		require.Equal(t, Selection{Path: "/clean/path", ColdLoads: 1, origin: origin}, selection)
	}
	for _, target := range []string{
		"http://localhost:8100", "https://localhost:8100/", "HTTP://localhost:8100/", "http://LOCALHOST:8100/",
		"http://localhost/", "http://localhost:0/", "http://localhost:65536/", "http://localhost:08100/",
		"http://local.test:8100/", "http://localhost.:8100/", "http://127.0.0.2:8100/", "http://[localhost]:8100/",
		"http://user@localhost:8100/", "http://localhost:8100/a?q=1", "http://localhost:8100/a#",
		"http://localhost:8100/a?", "http://localhost:8100//b", "http://localhost:8100/a/..",
		"http://localhost:8100/%2e", "http://localhost:8100/" + strings.Repeat("x", maxRouteBytes),
	} {
		_, ok := SelectRoute("demo@review", "", target, 1)
		require.False(t, ok, target)
	}
}

func TestReviewedURLPinsDiscoveryBeforeBrowserLookup(t *testing.T) {
	selection, ok := SelectRoute("demo@review", "", "http://localhost:8100/", 1)
	require.True(t, ok)
	for _, origin := range []string{"http://127.0.0.1:8100", "http://[::1]:8100", "http://localhost:8101"} {
		runner := reviewedRunner(t, enabledConfig, origin)
		runner.LookLighthouse = func(context.Context) (string, error) {
			t.Fatal("Lighthouse lookup before origin check")
			return "", nil
		}
		result, err := runner.RunRoute(t.Context(), "demo@review", selection)
		require.NoError(t, err)
		require.Equal(t, OutcomeFailed, result.Outcome)
		require.Equal(t, "reviewed URL does not match the scenario UI origin", result.Reason)
		require.Zero(t, result.ColdLoads)
		require.Empty(t, result.Pages)
	}
	selection.Path = "/undeclared"
	runner := reviewedRunner(t, enabledConfig, "http://localhost:8100")
	runner.ResolveUIURL = func(context.Context, string) (string, error) {
		t.Fatal("discovery before declared route check")
		return "", nil
	}
	result, err := runner.RunRoute(t.Context(), "demo@review", selection)
	require.NoError(t, err)
	require.Equal(t, OutcomeConfigurationInvalid, result.Outcome)
}

func TestReviewedURLRejectsDocumentRedirect(t *testing.T) {
	trap := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("redirect reached an unrelated local port")
	}))
	defer trap.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, trap.URL+"/other", http.StatusFound)
	}))
	defer app.Close()
	runner := reviewedRunner(t, enabledConfig, app.URL)
	runner.runReport = func(ctx context.Context, _, target string, options AuditOptions) ([]byte, error) {
		proxy, err := url.Parse(options.proxyURL)
		require.NoError(t, err)
		client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}}
		defer client.CloseIdleConnections()
		// A browser's request is independent of the process context that
		// Lighthouse receives when this gate rejects the response.
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, target, nil)
		require.NoError(t, err)
		req.Header.Set("Sec-Fetch-Dest", "document")
		resp, err := client.Do(req)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, http.StatusBadGateway, resp.StatusCode)
		require.Empty(t, resp.Header.Get("Location"))
		select {
		case <-ctx.Done():
			require.ErrorIs(t, context.Cause(ctx), errReviewedDocument)
			return nil, ctx.Err()
		case <-time.After(time.Second):
			t.Fatal("redirect should stop the active Lighthouse process immediately")
			return nil, nil
		}
	}
	selection, ok := SelectRoute("demo@review", "", app.URL+"/", 1)
	require.True(t, ok)
	result, err := runner.RunRoute(t.Context(), "demo@review", selection)
	require.NoError(t, err)
	require.Equal(t, OutcomeFailed, result.Outcome)
	require.Equal(t, "Lighthouse could not verify the reviewed page and its final URL", result.Reason)
	require.Zero(t, result.ColdLoads)
	require.Empty(t, result.Pages)
}

func reviewedRunner(t *testing.T, cfg, origin string) *CLIRunner {
	t.Helper()
	root := writeLighthouseConfig(t, cfg)
	return &CLIRunner{
		Resolve: func(name, dir string) (string, error) {
			require.Equal(t, "demo", name)
			require.Empty(t, dir)
			return root, nil
		},
		ResolveUIURL: func(_ context.Context, name string) (string, error) {
			require.Equal(t, "demo@review", name)
			return origin, nil
		},
		LookLighthouse: func(context.Context) (string, error) { return "fixture", nil },
		RunAudit: func(context.Context, string, string, AuditOptions) (map[string]float64, error) {
			t.Fatal("reviewed run expanded to configured pages")
			return nil, nil
		},
	}
}

func TestReviewedRouteAdmission(t *testing.T) {
	for _, cfg := range []string{
		`{"enabled":false,"pages":[{"path":"/"}]}`,
		`{"enabled":true,"pages":[{"path":"/other"}]}`,
		`{"enabled":true,"pages":[{"path":"/"},{"path":"/"}]}`,
		`{"enabled":true,"pages":[{"path":"/"}],"global_options":{"chrome_flags":["--proxy-server=http://secret"]}}`,
	} {
		runner := reviewedRunner(t, cfg, "http://127.0.0.1:8080")
		runner.ResolveUIURL = func(context.Context, string) (string, error) { t.Fatal("discovery before admission"); return "", nil }
		result, err := runner.RunRoute(t.Context(), "demo@review", Selection{Path: "/", ColdLoads: 1})
		require.NoError(t, err)
		require.Equal(t, OutcomeConfigurationInvalid, result.Outcome)
		require.NotContains(t, result.Reason, "secret")
	}
	for _, origin := range []string{"http://demo:90", "http://127.0.0.1", "http://user@localhost:80", "https://localhost:9000", "http://localhost:8080/a", "http://127.0.0.1:90/?x"} {
		runner := reviewedRunner(t, enabledConfig, origin)
		result, err := runner.RunRoute(t.Context(), "demo@review", Selection{Path: "/", ColdLoads: 3})
		require.NoError(t, err)
		require.Equal(t, OutcomeFailed, result.Outcome)
		require.Empty(t, result.Pages)
	}
	t.Setenv("VROOLI_SHADOW_SCENARIOS", "demo")
	runner := reviewedRunner(t, enabledConfig, "")
	result, err := runner.RunRoute(t.Context(), "demo", Selection{Path: "/", ColdLoads: 1})
	require.NoError(t, err)
	require.Equal(t, OutcomeUnavailable, result.Outcome)
}

func TestReviewedRouteUsesOnlyDeclaredPageAndCategoryMedians(t *testing.T) {
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/review" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Error("request outside anonymous review")
		}
		w.Header().Set("Set-Cookie", "blocked=1")
	}))
	defer app.Close()
	runner := reviewedRunner(t, `{"enabled":true,"pages":[{"path":"/other"},{"path":"/review","thresholds":{
 "performance":{"error":0.75},"seo":{"warn":0.94},"accessibility":{"error":1}}}]}`, app.URL)
	var calls int
	var invalid string
	runner.runReport = func(ctx context.Context, _, target string, options AuditOptions) ([]byte, error) {
		require.Equal(t, app.URL+"/review", target)
		proxy, err := url.Parse(options.proxyURL)
		require.NoError(t, err)
		client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxy)}}
		defer client.CloseIdleConnections()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		require.NoError(t, err)
		request.Header.Set("Sec-Fetch-Dest", "document")
		request.Header.Set("Cookie", "secret")
		request.Header.Set("Authorization", "private")
		request.Header.Set("X-Api-Key", "private")
		resp, err := client.Do(request)
		require.NoError(t, err)
		resp.Body.Close()
		require.Equal(t, http.StatusOK, resp.StatusCode)
		require.Empty(t, resp.Header.Values("Set-Cookie"))
		n := calls
		calls++
		final, requested, main, legacy := target, target, target, target
		lcp := [3]string{"300.1", "900.5", "799.7"}[n]
		performance := [3]string{"0.8", "0.1", "0.7"}[n]
		if n == 1 {
			switch invalid {
			case "final":
				final += "/other"
			case "main":
				main += "#x"
			case "requested":
				requested += "?token=secret"
			case "legacy":
				legacy += "/"
			case "cli":
				return nil, errors.New("credential=secret")
			case "missing":
				performance = "null"
			case "invalid":
				performance = "1.25"
			case "lcp":
				lcp = "null"
			}
		}
		return []byte(fmt.Sprintf(`{"requestedUrl":%q,"finalDisplayedUrl":%q,"mainDocumentUrl":%q,"finalUrl":%q,
   "categories":{"performance":{"score":%s},"accessibility":{"score":0.28},"seo":{"score":0.93},"best-practices":{"score":1}},
   "audits":{"largest-contentful-paint":{"numericValue":%s}}}`, requested, final, main, legacy, performance, lcp)), nil
	}
	run := func(mode string) Result {
		invalid = mode
		calls = 0
		result, err := runner.RunRoute(t.Context(), "demo@review", Selection{Path: "/review", ColdLoads: 3})
		require.NoError(t, err)
		require.Equal(t, "demo@review", result.Scenario)
		require.Equal(t, "/review", result.RoutePath)
		return result
	}
	result := run("")
	require.Equal(t, uint32(3), result.ColdLoads)
	require.Len(t, result.Pages, 1)
	page := result.Pages[0]
	require.Equal(t, 0.7, page.Performance)
	require.Equal(t, int64(800), *page.LCPMs)
	require.Equal(t, []string{"performance 0.70 < error 0.75"}, page.ErrorViolations)
	require.ElementsMatch(t, []string{"performance 0.70 < error 0.75", "seo 0.93 < warn 0.94"}, page.Violations)
	require.Nil(t, run("lcp").Pages[0].LCPMs)
	invalid, calls = "", 0
	selection, ok := SelectRoute("demo@review", "", app.URL+"/review", 1)
	require.True(t, ok)
	single, err := runner.RunRoute(t.Context(), "demo@review", selection)
	require.NoError(t, err)
	require.Equal(t, OutcomeScored, single.Outcome)
	require.Equal(t, 1, calls)
	require.Equal(t, uint32(1), single.ColdLoads)
	require.Equal(t, "/review", single.RoutePath)
	require.Len(t, single.Pages, 1)
	require.Equal(t, app.URL+"/review", single.Pages[0].URL)
	require.Equal(t, 0.8, single.Pages[0].Performance)
	for _, mode := range strings.Fields("final main requested legacy cli missing invalid") {
		result := run(mode)
		require.Equal(t, OutcomeFailed, result.Outcome, mode)
		require.Empty(t, result.Pages)
		require.Equal(t, uint32(1), result.ColdLoads)
		require.Equal(t, 2, calls)
		require.NotContains(t, result.Reason, "secret")
	}
}

func TestReviewedRouteAnonymousRequestsAndRunawayPage(t *testing.T) {
	ctx, cancel := context.WithCancelCause(t.Context())
	defer cancel(nil)
	target := "http://127.0.0.1:9180"
	gate, err := openPageGate(target+"/", cancel)
	require.NoError(t, err)
	defer gate.close()
	status := func(url, destination string) int {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r.Header.Set("Sec-Fetch-Dest", destination)
		w := httptest.NewRecorder()
		gate.ServeHTTP(w, r)
		return w.Code
	}
	require.Equal(t, http.StatusUnauthorized, status(target+"/api/v1/surfaces", "empty"))
	require.Equal(t, http.StatusForbidden, status(target+"/other", "document"))
	require.Equal(t, http.StatusForbidden, status("http://127.0.0.1:9181/", "empty"))
	require.Equal(t, http.StatusForbidden, status(target+"/api/dynamic.js", "script"))
	require.NoError(t, ctx.Err())
	gate.requests.Store(maxColdLoadRequests)
	require.Equal(t, http.StatusTooManyRequests, status(target+"/api/v1/surfaces", "empty"))
	require.ErrorIs(t, ctx.Err(), context.Canceled)
	require.ErrorIs(t, context.Cause(ctx), errColdLoadLimit)
	require.False(t, gate.served.Load())
}
