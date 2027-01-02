package access

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"tunnel-manager/internal/access"
	"tunnel-manager/internal/config"
)

const journeyHost = "web-console.example.com"

// Only the remote services are substitutes. No credential is resolved from
// the host, no public resolver is contacted and every TLS dial stays local.
type journeyProvider struct {
	mu          sync.Mutex
	rules       []config.IngressRule
	unreachable atomic.Bool
	started     atomic.Bool
	writes      []string
}

func (p *journeyProvider) ReadIngress(context.Context) ([]config.IngressRule, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.rules), nil
}
func (p *journeyProvider) PushIngress(_ context.Context, rules []config.IngressRule) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.started.Load() {
		return errors.New("connector not running")
	}
	state := "withdrawn"
	for _, rule := range rules {
		if rule.Hostname != "" && rule.Hostname != journeyHost {
			return errors.New("unexpected hostname")
		}
		if rule.Hostname == journeyHost {
			state = "published"
		}
	}
	p.writes = append(p.writes, state)
	p.rules = slices.Clone(rules)
	return nil
}
func (p *journeyProvider) EnsureRecord(context.Context, string) (config.DNSResult, error) {
	return config.DNSResult{Created: true, RecordID: "record"}, nil
}
func (p *journeyProvider) RemoveRecord(context.Context, string) (bool, error) { return true, nil }

func (p *journeyProvider) Do(r *http.Request) (*http.Response, error) {
	var body string
	switch {
	case r.URL.Path == "/dns-query":
		body = `{"Answer":[{"type":1,"data":"198.51.100.7"}]}`
	case strings.HasSuffix(r.URL.Path, "/access/apps"):
		body = `{"success":true,"result":[{"id":"console","type":"self_hosted","name":"Web Console","domain":"web-console.example.com","policies":[{"id":"owner","name":"Allow Alex","decision":"allow","include":[{"email":{"email":"alex@example.com"}}]}]}],"result_info":{"page":1,"total_pages":1}}`
	case strings.HasSuffix(r.URL.Path, "/access/groups"):
		body = `{"success":true,"result":[]}`
	case strings.HasSuffix(r.URL.Path, "/access/organizations"):
		body = `{"success":true,"result":{"auth_domain":"ours.cloudflareaccess.com"}}`
	default:
		return nil, fmt.Errorf("unexpected upstream request %s", r.URL.Path)
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func (p *journeyProvider) edge(t *testing.T) *access.Stranger {
	edge := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cf-Ray", "fixture")
		if r.URL.Path == "/cdn-cgi/trace" {
			fmt.Fprint(w, "fl=1\nwarp=off\ngateway=off\n")
			return
		}
		http.Redirect(w, r, "https://ours.cloudflareaccess.com/cdn-cgi/access/login/"+r.Host, 302)
	}))
	t.Cleanup(edge.Close)
	pool := x509.NewCertPool()
	pool.AddCert(edge.Certificate())
	return access.NewStranger(access.StrangerOptions{ResolverDoer: p, Resolvers: []access.Resolver{{Name: "fixture", URL: "https://1.1.1.1/dns-query"}}, Roots: pool, OwnNetworks: func() []netip.Prefix { return nil }, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		if p.unreachable.Load() {
			return nil, errors.New("outside observation unavailable")
		}
		return (&net.Dialer{}).DialContext(ctx, network, edge.Listener.Addr().String())
	}})
}

func (p *journeyProvider) desktop(t *testing.T) {
	ui := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, "Web Console") }))
	t.Cleanup(ui.Close)
	port := ui.Listener.Addr().(*net.TCPAddr).Port
	rt := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/scenario-port":
			if r.URL.Query().Get("scenario") != "web-console" {
				w.WriteHeader(404)
				return
			}
			fmt.Fprintf(w, `{"port":%d}`, port)
		case "/managed-connector":
			if r.Method == "POST" {
				p.started.Store(true)
			}
			if p.started.Load() {
				fmt.Fprintf(w, `{"port":%d}`, port)
			} else {
				fmt.Fprint(w, `{"port":0}`)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(rt.Close)
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "runtime"), 0700))
	for f, v := range map[string]string{"bundle.json": `{"app":{"scenario":"web-console","name":"Web Console"},"services":[{"type":"ui-bundle","id":"ui"}],"ipc":{"auth_token_path":"runtime/token"}}`, "runtime/token": "fixture", "runtime/ipc_port": fmt.Sprint(rt.Listener.Addr().(*net.TCPAddr).Port)} {
		require.NoError(t, os.WriteFile(filepath.Join(root, f), []byte(v), 0600))
	}
	for k, v := range map[string]string{"VROOLI_DESKTOP_MODE": "true", "VROOLI_RUNTIME_URL": rt.URL, "VROOLI_AUTH_LOCAL_TOKEN_FILE": filepath.Join(root, "runtime/token"), "BUNDLE_ROOT": root, "APP_DATA_DIR": root, "VROOLI_TUNNEL_DOMAIN": "example.com"} {
		t.Setenv(k, v)
	}
}

func (p *journeyProvider) ResolveRuntimeBinding(_ context.Context, host string) (config.AccessRuntimeBinding, error) {
	if host != journeyHost {
		return config.AccessRuntimeBinding{}, errors.New("unexpected binding hostname")
	}
	return config.AccessRuntimeBinding{TeamDomain: "https://ours.cloudflareaccess.com", Audience: "console"}, nil
}
