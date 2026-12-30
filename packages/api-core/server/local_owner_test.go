//go:build linux || darwin || windows

package server

import (
	"context"
	"crypto/rand"
	"io"
	"net"
	"net/http"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/localhttp"
)

func TestStandardServerSeparatesPrivateAndSharedIngress(t *testing.T) {
	port := findFreePort(t)
	namespace := "api-core-owner-fixture-" + rand.Text()
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	config := Config{
		Port: port, LocalOwnerSocket: namespace, signalChan: signals,
		EnvGetter:      func(string) string { return "" },
		Authentication: &authn.Config{Providers: []authn.Provider{authn.NewPersonalLocalProviderWithSessionToken("test-token")}},
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch principal, _ := identity.PrincipalFromContext(r.Context()); {
			case localhttp.IsOwner(r.Context()):
				_, _ = io.WriteString(w, "os owner")
			case principal.IsHuman():
				_, _ = io.WriteString(w, "verified TCP")
			default:
				w.WriteHeader(http.StatusForbidden)
			}
		}),
	}
	go func() { done <- Run(config) }()
	t.Cleanup(func() {
		signals <- syscall.SIGTERM
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("private and shared ingress did not stop")
		}
	})
	waitForServer(t, port)
	client := &http.Client{Transport: localhttp.NewTransport(namespace, true), Timeout: time.Second}
	t.Cleanup(client.CloseIdleConnections)
	status := func(location, token string) (int, string) {
		t.Helper()
		req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, location, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Vrooli-Local-HTTP-Role", "personal-browser")
		req.Header.Set("Authorization", "Bearer "+token)
		response, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		return response.StatusCode, string(body)
	}
	if code, body := status(localhttp.BaseURL, "bad-token"); code != http.StatusOK || body != "os owner" {
		t.Fatalf("local ingress = %d %q", code, body)
	}
	if code, _ := status("http://127.0.0.1:"+port, "bad-token"); code != http.StatusForbidden {
		t.Fatalf("forged loopback ingress = %d", code)
	}
	if code, body := status("http://127.0.0.1:"+port, "test-token"); code != http.StatusOK || body != "verified TCP" {
		t.Fatalf("shared ingress = %d %q", code, body)
	}
}

func TestStandardServerWrapListenerLeavesOwnerIngressUnwrapped(t *testing.T) {
	port := findFreePort(t)
	namespace := "api-core-owner-wrap-" + rand.Text()
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	var calls atomic.Int32
	config := Config{
		Port: port, LocalOwnerSocket: namespace, signalChan: signals,
		EnvGetter: func(string) string { return "" },
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, "ok")
		}),
		WrapListener: func(listener net.Listener) net.Listener {
			calls.Add(1)
			return listener
		},
	}
	go func() { done <- Run(config) }()
	t.Cleanup(func() {
		signals <- syscall.SIGTERM
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("private and shared ingress did not stop")
		}
	})
	waitForServer(t, port)

	client := &http.Client{Transport: localhttp.NewTransport(namespace, true), Timeout: time.Second}
	t.Cleanup(client.CloseIdleConnections)
	ownerResponse, err := client.Get(localhttp.BaseURL)
	if err != nil {
		t.Fatalf("owner request: %v", err)
	}
	ownerBody, err := io.ReadAll(ownerResponse.Body)
	ownerResponse.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if ownerResponse.StatusCode != http.StatusOK || string(ownerBody) != "ok" {
		t.Fatalf("owner ingress = %d %q", ownerResponse.StatusCode, ownerBody)
	}
	response, err := client.Get("http://127.0.0.1:" + port)
	if err != nil {
		t.Fatalf("TCP request: %v", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("TCP ingress = %d", response.StatusCode)
	}
	if got := calls.Load(); got != 1 {
		t.Fatalf("WrapListener calls = %d, want 1 (TCP ingress only)", got)
	}
}
