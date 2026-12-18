//go:build linux || darwin

package localhttp

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vrooli/cli-core/cliutil"
)

func TestPrivateOwnerIngressAndNetworkBoundary(t *testing.T) {
	var networkCalls atomic.Int32
	shared := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		networkCalls.Add(1)
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, BaseURL, http.StatusTemporaryRedirect)
			return
		}
		if IsOwner(r.Context()) {
			t.Error("TCP request obtained owner proof")
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(shared.Close)
	namespace := testNamespace(t)
	serveOwner(t, namespace, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsOwner(r.Context()) {
			t.Error("owner proof missing from Unix request")
		}
		if r.Header.Get("Authorization") != "" || r.Header.Get("X-Agent-Identity-Token") != "" {
			t.Error("network credentials reached private owner ingress")
		}
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, shared.URL, http.StatusTemporaryRedirect)
			return
		}
		_, _ = io.WriteString(w, "private")
	}))
	client := &http.Client{Transport: NewTransport(namespace, true), Timeout: time.Second}
	req, err := http.NewRequest(http.MethodGet, BaseURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer intentionally-invalid")
	req.Header.Set("X-Agent-Identity-Token", "unavailable-agent-verifier")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || string(body) != "private" {
		t.Fatalf("private request: status %d, body %q, err %v", resp.StatusCode, body, err)
	}
	for _, url := range []string{BaseURL + "/redirect", shared.URL + "/redirect"} {
		if resp, err := client.Get(url); err == nil {
			_ = resp.Body.Close()
			t.Fatalf("cross-boundary redirect succeeded from %s", url)
		}
	}
	if got := networkCalls.Load(); got != 1 {
		t.Fatalf("network calls = %d, want one from the explicit network request", got)
	}
}

func TestBrowserTransportReducesOwnerAuthorityOnlyOnPrivateIngress(t *testing.T) {
	scenario := testNamespace(t)
	serveOwner(t, scenario, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsPersonalBrowser(r.Context()) && !IsOwner(r.Context()) && r.Header.Get(roleHeader) == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusForbidden)
	}))
	for _, tc := range []struct {
		transport http.RoundTripper
		want      int
	}{
		{NewScenarioBrowserTransport(scenario), http.StatusNoContent},
		{NewScenarioTransport(scenario, false), http.StatusForbidden},
	} {
		request, err := http.NewRequest(http.MethodGet, BaseURL, nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set(roleHeader, browserRole)
		resp, err := (&http.Client{Transport: tc.transport, Timeout: time.Second}).Do(request)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != tc.want {
			t.Fatalf("browser authority = %d, want %d", resp.StatusCode, tc.want)
		}
	}
}

func TestSocketPermissionsCrashRecoveryAndExclusiveBind(t *testing.T) {
	namespace := testNamespace(t)
	path, release, err := openSocketDirectory(namespace, true)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = release() })
	t.Cleanup(func() { _ = os.Remove(path + ".lock") })
	stale, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	stale.SetUnlinkOnClose(false)
	if err := stale.Close(); err != nil {
		t.Fatal(err)
	}
	listener, err := Listen(namespace)
	if err != nil {
		t.Fatalf("recover stale socket: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	info, err := os.Lstat(path)
	if err != nil || info.Mode().Perm() != 0600 || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("private socket path = %v, %v", info, err)
	}
	if second, err := Listen(namespace); err == nil {
		_ = second.Close()
		t.Fatal("a second listener replaced the active listener")
	}
}

func TestScenarioTransportDoesNotReuseConnectionsAcrossVariants(t *testing.T) {
	scenario := testNamespace(t)
	for _, variant := range []string{"live", "presentation"} {
		serveOwner(t, cliutil.InstanceSlug(scenario, variant), http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, variant)
		}))
	}
	t.Cleanup(func() { cliutil.SetInstanceOverride(scenario, "") })
	client := &http.Client{Transport: NewScenarioTransport(scenario, false), Timeout: time.Second}
	for _, variant := range []string{"live", "presentation", "live"} {
		cliutil.SetInstanceOverride(scenario, variant)
		response, err := client.Get(BaseURL)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		_ = response.Body.Close()
		if err != nil || string(body) != variant {
			t.Fatalf("selected %s: got %q, %v", variant, body, err)
		}
	}
}

func testNamespace(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("%s-%d-%d", t.Name(), os.Getpid(), time.Now().UnixNano())
}

func serveOwner(t *testing.T, namespace string, handler http.Handler) {
	t.Helper()
	listener, err := Listen(namespace)
	if err != nil {
		t.Fatal(err)
	}
	path := listener.Addr().String()
	server := &http.Server{Handler: handler}
	done := make(chan error, 1)
	go func() { done <- Serve(server, listener) }()
	t.Cleanup(func() {
		_ = server.Close()
		_ = listener.Close()
		if e := <-done; e != http.ErrServerClosed {
			t.Error(e)
		}
		_ = os.Remove(path + ".lock")
	})
}
