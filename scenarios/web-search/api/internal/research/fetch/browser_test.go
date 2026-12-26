package fetch_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/localhttp"
	"web-search/internal/research/fetch"
)

func fixtureFetcher(t *testing.T, server *httptest.Server) *fetch.BrowserFetcher {
	t.Helper()
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}}
	t.Cleanup(transport.CloseIdleConnections)
	return &fetch.BrowserFetcher{Transport: transport}
}

func TestBrowserFetcherUsesPrivateDeviceControlWithoutNetworkFallback(t *testing.T) {
	if !localhttp.Supported {
		t.Skip("private sockets unavailable")
	}
	t.Setenv("VROOLI_VARIANT", "search-"+strings.ToLower(rand.Text()))
	t.Setenv("VROOLI_VARIANT_DEPENDENCIES", "device-control")
	f := fetch.NewBrowserFetcher()
	ctx := context.Background()
	page := "https://example.test/fixture"
	if _, err := f.Fetch(ctx, page); err == nil {
		t.Fatal("capture succeeded before the private owner was started")
	}
	listener, err := localhttp.Listen(localhttp.ScenarioNamespace("device-control"))
	require.NoError(t, err)
	api := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !localhttp.IsOwner(r.Context()) || r.Method != http.MethodPost ||
			r.URL.Path != "/api/v1/browser/ux-capture/public" || r.Header.Get("Authorization") != "" {
			t.Error("expected a private owner capture without a bearer token")
		}
		w.WriteHeader(http.StatusTooManyRequests)
	})}
	done := make(chan error, 1)
	go func() { done <- localhttp.Serve(api, listener) }()
	t.Cleanup(func() {
		_ = api.Close()
		_ = listener.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Error(err)
		}
		_ = os.Remove(listener.Addr().String() + ".lock")
	})
	_, err = f.Fetch(ctx, page)
	require.ErrorContains(t, err, "HTTP 429")
}

func bundleServer(t *testing.T, html string) (*httptest.Server, <-chan struct{}) {
	t.Helper()
	deleted := make(chan struct{})
	const id = "81dbd4b4-53ba-4e54-98a4-f98790da56da"
	artifact := []byte(html)
	sum := sha256.Sum256(artifact)
	manifest := map[string]any{
		"schema_version": "ux-capture.v1", "id": id,
		"source":    map[string]any{"kind": "url", "url": "https://example.com/spa"},
		"session":   map[string]any{"id": "session-123"},
		"lenses":    map[string]any{"L1": map[string]any{"status": "present"}},
		"privacy":   map[string]any{"redaction_status": "complete", "external": true, "ephemeral": true},
		"artifacts": []any{map[string]any{"kind": "frozen-page", "path": "page/frozen.html", "size_bytes": len(artifact), "sha256": hex.EncodeToString(sum[:])}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/browser/ux-capture/bundles/"+id+"/artifacts/page/frozen.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(artifact)
			return
		}
		if r.Method == http.MethodDelete && r.URL.Path == "/api/v1/browser/ux-capture/bundles/"+id {
			close(deleted)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		require.Equal(t, "/api/v1/browser/ux-capture/public", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		var request map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, "https://example.com/spa", request["url"])
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"manifest": manifest})
	}))
	return server, deleted
}

func TestBrowserFetcherExtractsReadableTextFromCanonicalBundle(t *testing.T) {
	server, deleted := bundleServer(t, `<html><body><nav>menu</nav><article><p>Rendered article text.</p></article></body></html>`)
	defer server.Close()
	f := fixtureFetcher(t, server)

	text, err := f.Fetch(context.Background(), "https://example.com/spa")
	require.NoError(t, err)
	require.Contains(t, text, "Rendered article text.")
	require.NotContains(t, text, "menu")
	select {
	case <-deleted:
	default:
		t.Fatal("external ephemeral capture was not deleted through Device Control owner")
	}
}

func TestBrowserFetcherCarriesBundleSessionIdentityIntoObservation(t *testing.T) {
	server, deleted := bundleServer(t, `<html><body><p>Rendered article text.</p></body></html>`)
	defer server.Close()
	f := fixtureFetcher(t, server)

	observation, err := f.FetchObservation(context.Background(), "https://example.com/spa")
	require.NoError(t, err)
	require.Equal(t, "session-123", observation.ProducerExecutionID)
	require.Equal(t, "browser-readable-text-v1", observation.ExtractionRevision)
	require.Equal(t, "metadata-and-extracted-content", observation.Retention)
	select {
	case <-deleted:
	default:
		t.Fatal("external ephemeral capture was not deleted through Device Control owner")
	}
}

func TestBrowserFetcherRejectsMissingReadableArtifact(t *testing.T) {
	server, deleted := bundleServer(t, "<html><body></body></html>")
	defer server.Close()
	f := fixtureFetcher(t, server)
	_, err := f.Fetch(context.Background(), "https://example.com/spa")
	require.ErrorContains(t, err, "no readable page text")
	select {
	case <-deleted:
	default:
		t.Fatal("unreadable content did not clean up external ephemeral bundle")
	}
}

func TestBrowserFetcherRejectsEmptyURL(t *testing.T) {
	f := &fetch.BrowserFetcher{}
	_, err := f.Fetch(context.Background(), " ")
	require.Error(t, err)
}

func TestBrowserFetcherRejectsRedirectedCaptureAndPrivatePageURLs(t *testing.T) {
	var redirected, captures int
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirected++
		w.WriteHeader(http.StatusForbidden)
	}))
	defer destination.Close()
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		captures++
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer owner.Close()
	f := fixtureFetcher(t, owner)
	for _, page := range []string{"file:///tmp/test", "http://name:fake@example.test", "//example.test"} {
		_, err := f.Fetch(context.Background(), page)
		require.Error(t, err)
	}
	require.Equal(t, 0, captures)
	_, err := f.Fetch(context.Background(), "https://example.test")
	require.ErrorContains(t, err, "HTTP 307")
	require.Equal(t, 0, redirected)
}

func TestBrowserFetcherNeverDeletesRetainedOrReadsUnredactedBundle(t *testing.T) {
	const id = "81dbd4b4-53ba-4e54-98a4-f98790da56da"
	for _, test := range []struct {
		name                string
		ephemeral, external bool
		expectedDeletes     int
	}{
		{"retained", false, true, 0},
		{"local", true, false, 0},
		{"external temporary", true, true, 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			var deletes, reads int
			owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodDelete {
					deletes++
					w.WriteHeader(http.StatusNoContent)
					return
				}
				if r.Method == http.MethodGet {
					reads++
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"manifest": map[string]any{
					"schema_version": "ux-capture.v1", "id": id,
					"source": map[string]any{"kind": "url"}, "session": map[string]any{"id": "example"},
					"privacy": map[string]any{"ephemeral": test.ephemeral, "external": test.external, "redaction_status": "incomplete"},
				}})
			}))
			defer owner.Close()
			f := fixtureFetcher(t, owner)
			_, err := f.Fetch(context.Background(), "https://example.test")
			require.ErrorContains(t, err, "redaction")
			require.Equal(t, 0, reads)
			require.Equal(t, test.expectedDeletes, deletes)
		})
	}
}
