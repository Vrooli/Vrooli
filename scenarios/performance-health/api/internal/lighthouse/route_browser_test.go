package lighthouse

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

// The opt-in proof exercises Chrome's actual proxy behavior, including
// requests to another loopback port and a redirect from a local static asset.
func TestReviewedRouteInChrome(t *testing.T) {
	checkReviewedRouteInChrome(t, 3)
}

func TestReviewedURLInChrome(t *testing.T) {
	checkReviewedRouteInChrome(t, 1)
}

func TestRejectedDocumentInChrome(t *testing.T) {
	if os.Getenv("PH_TEST_LOCAL_LIGHTHOUSE") != "1" {
		t.Skip("set PH_TEST_LOCAL_LIGHTHOUSE=1 with Chrome and a cached Lighthouse CLI")
	}
	var docs, other atomic.Int32
	var rejected atomic.Pointer[time.Time]
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			other.Add(1)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		now := time.Now()
		rejected.Store(&now)
		docs.Add(1)
		http.Redirect(w, r, "/other", http.StatusFound)
	}))
	defer app.Close()
	root := writeLighthouseConfig(t, enabledConfig)
	runner := &CLIRunner{
		Resolve:      func(string, string) (string, error) { return root, nil },
		ResolveUIURL: func(context.Context, string) (string, error) { return app.URL, nil },
	}
	selection, ok := SelectRoute("fixture@review", "", app.URL+"/", 1)
	if !ok {
		t.Fatal("invalid fixture selection")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	result, err := runner.RunRoute(ctx, "fixture@review", selection)
	if err != nil || result.Outcome != OutcomeFailed || result.Reason != errReviewedDocument.Error() ||
		result.ColdLoads != 0 || len(result.Pages) != 0 || docs.Load() != 1 || other.Load() != 0 {
		t.Fatalf("unexpected rejection: result=%+v error=%v documents=%d other=%d", result, err, docs.Load(), other.Load())
	}
	elapsed := time.Since(*rejected.Load())
	t.Logf("rejected document returned in %v, zero other requests", elapsed)
	if elapsed > 5*time.Second {
		t.Fatal("document rejection waited for a browser timeout")
	}
}

func checkReviewedRouteInChrome(t *testing.T, loads uint32) {
	t.Helper()
	if os.Getenv("PH_TEST_LOCAL_LIGHTHOUSE") != "1" {
		t.Skip("set PH_TEST_LOCAL_LIGHTHOUSE=1 with Chrome and a cached Lighthouse CLI")
	}
	var docs, scripts, redirects, other, escapes atomic.Int32
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { escapes.Add(1) }))
	defer trap.Close()
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			other.Add(1)
		}
		switch r.URL.Path {
		case "/":
			docs.Add(1)
			w.Header().Set("Content-Type", "text/html")
			http.SetCookie(w, &http.Cookie{Name: "private", Value: "fixture"})
			fmt.Fprintf(w, `<!DOCTYPE html><html lang="en"><meta charset="utf-8"><title>Local load</title>
   <body><h1>Cold route</h1><script src="/app.js"></script><img src="/hop.png" alt="redirect">
   <img src="%s/other.png" alt="second port"><iframe src="/other"></iframe>
   <script>fetch('/api/change',{method:'POST'});fetch('/api/info');fetch('%s/outside');new WebSocket('%s/socket')</script></body></html>`, trap.URL, trap.URL, "ws"+trap.URL[4:])
		case "/app.js":
			scripts.Add(1)
			w.Header().Set("Content-Type", "application/javascript")
			fmt.Fprintln(w, "document.body.dataset.ready='yes'")
		case "/hop.png":
			redirects.Add(1)
			http.Redirect(w, r, trap.URL+"/redirected", http.StatusFound)
		case "/favicon.ico":
			w.WriteHeader(http.StatusNotFound)
		default:
			other.Add(1)
		}
	}))
	defer app.Close()
	root := writeLighthouseConfig(t, enabledConfig)
	r := &CLIRunner{Resolve: func(string, string) (string, error) { return root, nil }, ResolveUIURL: func(_ context.Context, _ string) (string, error) { return app.URL, nil }}
	route, reviewed := "/", ""
	if loads == 1 {
		route, reviewed = "", app.URL+"/"
	}
	selection, ok := SelectRoute("fixture@review", route, reviewed, loads)
	if !ok {
		t.Fatal("invalid fixture selection")
	}
	result, err := r.RunRoute(t.Context(), "fixture@review", selection)
	t.Logf("result=%+v error=%v documents=%d scripts=%d redirects=%d other=%d offsite=%d", result, err, docs.Load(), scripts.Load(), redirects.Load(), other.Load(), escapes.Load())
	if err != nil || result.Outcome != OutcomeScored || result.ColdLoads != loads || len(result.Pages) != 1 ||
		result.Pages[0].LCPMs == nil || result.Pages[0].URL != app.URL+"/" || result.RoutePath != "/" ||
		docs.Load() != int32(loads) || scripts.Load() != int32(loads) || redirects.Load() != int32(loads) ||
		other.Load() != 0 || escapes.Load() != 0 {
		t.Fatal("isolated cold route proof failed")
	}
	t.Logf("LCP ms: %d", *result.Pages[0].LCPMs)
}
