package cpkeys

import (
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/api-core/nodereach/lantls"
	"vrooli-bridge/internal/lanlistener"
)

// Both protocols must share the ordinary API socket. Plaintext is used to
// retrieve a public issuer and may never carry the private client's RPCs.
func TestControllerHTTPS(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	keys, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	other, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	config, issuer, err := keys.PrivateHTTPS()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	var plain, secure atomic.Int32
	mux.HandleFunc("GET "+lantls.IssuerPath, func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("unexpected issuer request")
		}
		plain.Add(1)
		issuer.ServeHTTP(w, r)
	})
	mux.HandleFunc("/status", func(w http.ResponseWriter, r *http.Request) {
		if r.TLS == nil || r.TLS.Version != tls.VersionTLS13 {
			t.Error("missing TLS 1.3")
			w.WriteHeader(400)
			return
		}
		secure.Add(1)
		w.WriteHeader(204)
	})
	s := httptest.NewUnstartedServer(mux)
	s.Listener = lanlistener.New(s.Listener, config)
	s.Start()
	defer s.Close()
	endpoint := "https://" + s.Listener.Addr().String()
	for _, bad := range []string{s.URL, endpoint + "/api", endpoint + "?x=1", "https://bridge.example.com:18767", "https://8.8.8.8:18767", "https://u@127.0.0.1:18767"} {
		if _, err := lantls.Transport(ctx, bad, keys.PublicKeyBase64()); err == nil {
			t.Errorf("unexpected target accepted: %s", bad)
		}
	}
	if _, err := lantls.Transport(ctx, endpoint, ""); err == nil || plain.Load() != 0 {
		t.Fatal("requests without independent pin")
	}
	if _, err := lantls.Transport(ctx, endpoint, other.PublicKeyBase64()); err == nil {
		t.Fatal("wrong controller accepted")
	}
	tr, err := lantls.Transport(ctx, endpoint, keys.PublicKeyBase64())
	if err != nil {
		t.Fatal(err)
	}
	client := http.Client{Transport: tr}
	defer client.CloseIdleConnections()
	resp, err := client.Get(endpoint + "/status")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 204 || resp.TLS == nil || len(resp.TLS.VerifiedChains) != 1 {
		t.Fatal("expected authenticated application request")
	}
	for _, dest := range []string{s.URL + "/status", "https://127.0.0.1:1/status"} {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, dest, nil)
		if _, err := tr.RoundTrip(req); err == nil {
			t.Fatal("accepted another origin")
		}
	}
	if plain.Load() != 2 || secure.Load() != 1 {
		t.Fatalf("plain=%d secure=%d", plain.Load(), secure.Load())
	}
}

func TestControllerIssuerSubstitution(t *testing.T) {
	a, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	b, err := LoadOrCreate(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	_, issuer, err := a.PrivateHTTPS()
	if err != nil {
		t.Fatal(err)
	}
	config, _, err := b.PrivateHTTPS()
	if err != nil {
		t.Fatal(err)
	}
	base, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	listener := lanlistener.New(base, config)
	srv := &http.Server{Handler: issuer, ReadHeaderTimeout: time.Second}
	go func() { _ = srv.Serve(listener) }()
	defer srv.Close()
	endpoint := "https://" + base.Addr().String()
	tr, err := lantls.Transport(context.Background(), endpoint, a.PublicKeyBase64())
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, endpoint, nil)
	if resp, err := tr.RoundTrip(req); err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		t.Fatal("a server which copied the public issuer must not pass TLS")
	}
}
