// Package browserbridge gives the OS owner a temporary browser session for a
// private scenario. The destination must enforce the restricted browser role.
package browserbridge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"
)

const (
	bootstrapPath = "/_vrooli/open"
	cookieName    = "__Host-vrooli-local"
	linkLifetime  = 2 * time.Minute
	leaseLifetime = 8 * time.Hour
)

// Options identifies the same-variant scenario UI and its RPC namespace.
type Options struct {
	Scenario  string
	RPCPrefix string
}

// Command exposes the browser bridge as a top-level scenario CLI command.
func Command(options Options) cliapp.Command {
	return cliapp.Command{
		Name: "browser", Description: "Open a private browser session on this machine",
		Architecture: cliapp.CommandArchitecture{Exception: cliapp.ExceptionStreaming, ExceptionReason: "Hosts a foreground local browser session until shutdown and emits a one-time link directly to the terminal."},
		RunCtx: func(run cliapp.RunContext) error {
			ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
			defer cancel()
			return Run(ctx, run.Stdout(), options)
		},
	}
}

// Run publishes one launch link and hosts the session until canceled or expired.
func Run(ctx context.Context, stdout io.Writer, options Options) error {
	session, err := Open(ctx, ctx, options)
	if err != nil {
		return err
	}
	defer session.Close()
	if _, err := fmt.Fprintf(stdout, "Open this one-time link in a browser on this machine within two minutes. Keep this terminal open.\n%s\n", session.URL()); err != nil {
		return err
	}
	return session.Wait()
}

// Session is a private browser listener owned by its launcher.
type Session struct {
	url    string
	server *http.Server
	done   chan struct{}
	err    error
}

// URL is a secret one-time link. Keep it out of logs and shared storage.
func (s *Session) URL() string { return s.url }

// Wait returns after the session expires or its listener stops.
func (s *Session) Wait() error {
	<-s.done
	return s.err
}

// Close revokes the browser session and waits for listener cleanup.
func (s *Session) Close() error { return errors.Join(s.server.Close(), s.Wait()) }

// Open starts a session for a private scenario. Startup honors the request
// context. The owner supplies the lifetime independently of the opening call.
func Open(startup, lifetime context.Context, options Options) (*Session, error) {
	if !localhttp.Supported {
		return nil, localhttp.ErrUnsupported
	}
	if options.Scenario == "" || !strings.HasPrefix(options.RPCPrefix, "/vrooli.") {
		return nil, errors.New("private browser session requires a scenario and its RPC prefix")
	}
	target := cliutil.ResolveShadowTarget(options.Scenario)
	transport := localhttp.NewScenarioBrowserTransport(target)
	req, err := http.NewRequestWithContext(startup, http.MethodGet, localhttp.BaseURL+"/health", nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("reach %s private ingress: %w", target, err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s private ingress health returned HTTP %d", target, response.StatusCode)
	}
	uiPort := cliutil.LookupScenarioPort(startup, target, "UI_PORT", cliutil.PortCachePolicy{})
	if !uiPort.Resolved() {
		return nil, fmt.Errorf("resolve UI for %s: %v", target, uiPort.Err)
	}
	uiURL := &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", uiPort.Port)}
	return startSession(startup, lifetime, uiURL, transport, options.RPCPrefix)
}

func startSession(startup, lifetime context.Context, uiURL *url.URL, apiTransport http.RoundTripper, prefix string) (*Session, error) {
	listener, err := (&net.ListenConfig{}).Listen(startup, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	// Cookies are scoped to hosts, across ports. A unique localhost subdomain
	// keeps this lease out of every other loopback web app's cookie namespace.
	host := strings.ToLower(rand.Text()) + ".localhost:" + port
	apiURL, err := url.Parse(localhttp.BaseURL)
	if err != nil {
		_ = listener.Close()
		return nil, err
	}
	uiTransport := &http.Transport{IdleConnTimeout: 60 * time.Second}
	lease := newBrowserLease(host, prefix, newProxy(uiURL, uiTransport), newProxy(apiURL, apiTransport), time.Now())
	server := &http.Server{Handler: lease, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
	session := &Session{url: lease.link(), server: server, done: make(chan struct{})}
	go func() {
		defer close(session.done)
		defer listener.Close()
		defer server.Close()
		defer uiTransport.CloseIdleConnections()
		defer (&http.Client{Transport: apiTransport}).CloseIdleConnections()
		expiring, cancel := context.WithDeadline(lifetime, lease.expiresAt)
		defer cancel()
		stop := context.AfterFunc(expiring, func() { _ = server.Close() })
		defer stop()
		bootstrapTimer := time.AfterFunc(time.Until(lease.bootstrapUntil), func() {
			if lease.used.CompareAndSwap(false, true) {
				_ = server.Close()
			}
		})
		defer bootstrapTimer.Stop()
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			session.err = err
		}
	}()
	return session, nil
}

type browserLease struct {
	host, origin, prefix      string
	bootstrap, session        string
	bootstrapUntil, expiresAt time.Time
	used                      atomic.Bool
	ui, api                   http.Handler
}

func newBrowserLease(host, prefix string, ui, api http.Handler, now time.Time) *browserLease {
	return &browserLease{
		host: host, origin: "http://" + host, prefix: prefix, bootstrap: rand.Text(), session: rand.Text(),
		bootstrapUntil: now.Add(linkLifetime), expiresAt: now.Add(leaseLifetime), ui: ui, api: api,
	}
}

func (l *browserLease) link() string { return l.origin + bootstrapPath + "#" + l.bootstrap }

func (l *browserLease) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Host != l.host || r.URL.IsAbs() || r.Header.Get("Upgrade") != "" {
		http.Error(w, "Unexpected local browser destination", http.StatusForbidden)
		return
	}
	if r.URL.Path == bootstrapPath {
		l.open(w, r)
		return
	}
	cookie, err := r.Cookie(cookieName)
	if err != nil || !tokenMatches(cookie.Value, l.session) || !time.Now().Before(l.expiresAt) {
		http.Error(w, "Open a new private browser link", http.StatusUnauthorized)
		return
	}
	if l.isAPI(r.URL.Path) {
		if r.Header.Get("Sec-Fetch-Site") != "same-origin" || (r.Method != http.MethodGet && r.Method != http.MethodHead && r.Header.Get("Origin") != l.origin) {
			http.Error(w, "Same-origin request required", http.StatusForbidden)
			return
		}
		l.api.ServeHTTP(w, r)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Unsupported browser request", http.StatusMethodNotAllowed)
		return
	}
	l.ui.ServeHTTP(w, r)
}

func (l *browserLease) open(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		sum := sha256.Sum256([]byte(bootstrapScript))
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'; connect-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, `<!doctype html><meta charset="utf-8"><title>Open private session</title><p id="status">Opening private session…</p><script>`+bootstrapScript+`</script>`)
		return
	}
	if r.Method != http.MethodPost || r.Header.Get("Origin") != l.origin || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		http.Error(w, "Same-origin request required", http.StatusForbidden)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, int64(len(l.bootstrap))))
	if err != nil || !time.Now().Before(l.bootstrapUntil) || !tokenMatches(string(body), l.bootstrap) || !l.used.CompareAndSwap(false, true) {
		http.Error(w, "Private browser link expired", http.StatusUnauthorized)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: l.session, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, Expires: l.expiresAt})
	w.WriteHeader(http.StatusNoContent)
}

const bootstrapScript = `(async () => {
  const token = location.hash.slice(1);
  history.replaceState(null, '', location.pathname);
  try {
    const response = await fetch(location.pathname, { method: 'POST', body: token });
    if (response.ok) { location.replace('/'); return; }
  } catch {}
  document.getElementById('status').textContent = 'Open a new private browser link.';
})();`

func tokenMatches(presented, expected string) bool {
	return subtle.ConstantTimeCompare([]byte(presented), []byte(expected)) == 1
}

func (l *browserLease) isAPI(path string) bool {
	return strings.HasPrefix(path, l.prefix) || strings.HasPrefix(path, "/api/") || path == "/health" || path == "/ready"
}

func newProxy(target *url.URL, transport http.RoundTripper) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport: transport,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.SetURL(target)
			for _, header := range []string{"Cookie", "Authorization", "X-Vrooli-Local-Session", cliutil.HeaderAgentIdentityToken, cliutil.HeaderAgentOperationToken} {
				request.Out.Header.Del(header)
			}
		},
		ModifyResponse: func(response *http.Response) error {
			response.Header.Set("Cache-Control", "no-store")
			response.Header.Del("Set-Cookie")
			return nil
		},
	}
}
