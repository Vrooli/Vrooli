package lighthouse

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync/atomic"
	"time"
)

const maxColdLoadRequests = 1024

var (
	errReviewedDocument = errors.New("Lighthouse could not verify the reviewed page and its final URL")
	errColdLoadLimit    = errors.New("reviewed page exceeded the cold-load request limit")
)

// A pageGate is a fresh loopback HTTP proxy for one anonymous Lighthouse load.
// Chrome sends even loopback requests through it. The only upstream is the
// reviewed UI port. Never follow redirects or relay browser credentials.
type pageGate struct {
	address   string
	target    *url.URL
	server    *http.Server
	transport *http.Transport
	served    atomic.Bool
	requests  atomic.Uint32
	cancel    context.CancelCauseFunc
}

func openPageGate(target string, cancel context.CancelCauseFunc) (*pageGate, error) {
	u, err := url.Parse(target)
	if err != nil {
		return nil, err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	ip := "127.0.0.1"
	if u.Hostname() == "::1" {
		ip = "::1"
	}
	endpoint := net.JoinHostPort(ip, u.Port())
	gate := &pageGate{address: "http://" + listener.Addr().String(), target: u, cancel: cancel}
	gate.transport = &http.Transport{
		DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, endpoint)
		},
		ResponseHeaderTimeout: 10 * time.Second,
		MaxConnsPerHost:       16,
	}
	gate.server = &http.Server{Handler: gate, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 20 * time.Second}
	go gate.server.Serve(listener)
	return gate, nil
}

func (g *pageGate) close() {
	g.server.Close()
	g.transport.CloseIdleConnections()
}

func (g *pageGate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// A page stuck in a retry loop must not consume the full audit timeout.
	if g.requests.Add(1) > maxColdLoadRequests {
		g.cancel(errColdLoadLimit)
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	u := r.URL
	document := r.Header.Get("Sec-Fetch-Dest") == "document"
	if r.Method != http.MethodGet || r.ContentLength != 0 || r.Header.Get("Upgrade") != "" ||
		u.Scheme != "http" || u.Host != g.target.Host || u.User != nil || u.RawQuery != "" || u.ForceQuery ||
		u.Fragment != "" || u.RawPath != "" || !plainRoute.MatchString(u.Path) || path.Clean(u.Path) != u.Path ||
		(document && (u.Path != g.target.Path || g.served.Load())) || (!document && !staticPageAsset(r)) {
		// A fetch from the reviewed application has no authenticated session.
		// Signal the signed-out state without forwarding it or challenging for credentials.
		if u.Scheme == "http" && u.Host == g.target.Host && r.Header.Get("Sec-Fetch-Dest") == "empty" {
			w.WriteHeader(http.StatusUnauthorized)
		} else {
			w.WriteHeader(http.StatusForbidden)
		}
		return
	}
	// A rejected or incomplete main document can never produce a score.
	// Stop the CLI immediately. Missing assets do not invalidate the page.
	delivered := false
	if document {
		defer func() {
			if !delivered {
				g.cancel(errReviewedDocument)
			}
		}()
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u.String(), nil)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	for _, key := range []string{"Accept", "Accept-Language", "User-Agent", "Sec-Fetch-Dest", "Sec-Fetch-Mode", "Sec-Fetch-Site"} {
		if value := r.Header.Get(key); value != "" {
			req.Header.Set(key, value)
		}
	}
	resp, err := g.transport.RoundTrip(req)
	if err != nil {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || (document && !g.served.CompareAndSwap(false, true)) {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	for key, values := range resp.Header {
		switch strings.ToLower(key) {
		case "set-cookie", "location", "refresh", "alt-svc", "connection", "transfer-encoding", "upgrade", "proxy-authenticate", "www-authenticate", "report-to", "nel":
		default:
			w.Header()[key] = values
		}
	}
	w.WriteHeader(http.StatusOK)
	_, err = io.Copy(w, resp.Body)
	delivered = err == nil
}

func staticPageAsset(r *http.Request) bool {
	if strings.HasPrefix(r.URL.Path, "/api/") {
		return false
	}
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "script", "style", "image", "font", "manifest":
		switch strings.ToLower(path.Ext(r.URL.Path)) {
		case ".js", ".mjs", ".css", ".png", ".svg", ".ico", ".gif", ".jpg", ".jpeg", ".webp", ".avif", ".woff", ".woff2", ".ttf", ".webmanifest":
			return true
		}
	}
	return false
}
