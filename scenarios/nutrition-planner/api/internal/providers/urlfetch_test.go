package providers

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testLookup(_ context.Context, host string) ([]net.IP, error) {
	if host == "example.test" {
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}
	return nil, errors.New("unknown host")
}

func TestURLFetcherRevalidatesAddressUsedByTransport(t *testing.T) {
	var calls atomic.Int32
	fetcher := newURLFetcher(nil, func(context.Context, string) ([]net.IP, error) {
		if calls.Add(1) == 1 {
			return []net.IP{net.ParseIP("93.184.216.34")}, nil
		}
		return []net.IP{net.ParseIP("127.0.0.1")}, nil
	}, 4, 2, time.Second)
	if _, err := fetcher.Fetch(t.Context(), "https://example.test/recipe"); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("transport accepted a non-public second resolution: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("expected preflight and transport resolution, got %d", got)
	}
}

func TestPublicDialerConnectsToValidatedLiteral(t *testing.T) {
	var dialed string
	dial := publicDialer(testLookup, func(_ context.Context, _, address string) (net.Conn, error) {
		dialed = address
		return nil, errors.New("fixture exits before opening a socket")
	})
	_, _ = dial(t.Context(), "tcp", "example.test:443")
	if dialed != "93.184.216.34:443" {
		t.Fatalf("transport did not dial the validated IP literal: %q", dialed)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// [REQ:AI-003]
func TestURLFetcherRejectsPrivateAndCredentialedDestinations(t *testing.T) {
	fetcher := newURLFetcher(nil, testLookup, 1024, 2, time.Second)
	for _, rawURL := range []string{"http://127.0.0.1/", "http://169.254.169.254/latest", "http://localhost/", "file:///tmp/secret", "https://user:pass@example.test/"} {
		if _, err := fetcher.Fetch(context.Background(), rawURL); !errors.Is(err, ErrBlockedDestination) && !errors.Is(err, ErrUnsupportedScheme) {
			t.Fatalf("url %q err=%v", rawURL, err)
		}
	}
}

// [REQ:AI-003] The importer must not present Go's default user agent: common
// bot-protection services reject it and return a 403 that surfaces as
// fetch_failed.
func TestURLFetcherSendsDescriptiveRequestHeaders(t *testing.T) {
	var got http.Header
	client := &http.Client{Timeout: time.Second, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		got = req.Header.Clone()
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/html"}}, Body: io.NopCloser(strings.NewReader("<html></html>")), Request: req}, nil
	})}
	if _, err := newURLFetcher(client, testLookup, 1024, 2, time.Second).Fetch(context.Background(), "https://example.test/recipe"); err != nil {
		t.Fatalf("fetch err=%v", err)
	}
	if ua := got.Get("User-Agent"); ua != requestUserAgent || ua == "" || strings.HasPrefix(ua, "Go-http-client") {
		t.Fatalf("request must carry the descriptive user agent, got %q", ua)
	}
	if accept := got.Get("Accept"); accept != requestAccept {
		t.Fatalf("request Accept header = %q, want %q", accept, requestAccept)
	}
}

// [REQ:AI-003] Redirects are revalidated and response size is bounded.
func TestURLFetcherValidatesRedirectsAndResponseSize(t *testing.T) {
	client := &http.Client{Timeout: time.Second, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusFound, Header: http.Header{"Location": []string{"http://127.0.0.1/private"}}, Body: io.NopCloser(strings.NewReader("")), Request: req}, nil
	})}
	fetcher := newURLFetcher(client, testLookup, 4, 2, time.Second)
	if _, err := fetcher.Fetch(context.Background(), "https://example.test/start"); !errors.Is(err, ErrBlockedDestination) {
		t.Fatalf("redirect to private address was allowed: %v", err)
	}

	largeClient := &http.Client{Timeout: time.Second, Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: io.NopCloser(strings.NewReader("12345")), Request: req}, nil
	})}
	if _, err := newURLFetcher(largeClient, testLookup, 4, 2, time.Second).Fetch(context.Background(), "https://example.test/large"); !errors.Is(err, ErrResponseTooLarge) {
		t.Fatalf("oversize response err=%v", err)
	}
}
