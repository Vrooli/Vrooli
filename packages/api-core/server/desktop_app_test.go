package server

import (
	"crypto/rand"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPrivateDesktopAppGuardsAllRoutes(t *testing.T) {
	token := rand.Text()
	path := filepath.Join(t.TempDir(), "proof")
	if err := os.WriteFile(path, []byte(token+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv(DesktopAppTokenFile, path)
	port := findFreePort(t)
	signals := make(chan os.Signal, 1)
	done := make(chan error, 1)
	cfg := Config{Port: port, BindAddress: "127.0.0.1", signalChan: signals, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(DesktopAppTokenHeader) != "" || r.Header.Get("Authorization") != "Bearer unrelated" {
			t.Error("private proof leaked or separate credentials were lost")
		}
		w.WriteHeader(http.StatusNoContent)
	})}
	go func() { done <- Run(cfg) }()
	t.Cleanup(func() {
		signals <- syscall.SIGTERM
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(2 * time.Second):
			t.Error("private app did not stop")
		}
	})
	waitForServer(t, port)
	for _, route := range []string{"/", "/health", "/connect/some.service/Method"} {
		for _, tc := range []struct {
			tokens []string
			want   int
		}{
			{nil, 401}, {[]string{rand.Text()}, 401}, {[]string{token, token}, 401}, {[]string{token}, 204},
		} {
			req, err := http.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1:"+port+route, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer unrelated")
			for _, value := range tc.tokens {
				req.Header.Add(DesktopAppTokenHeader, value)
			}
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Errorf("%s got HTTP %d want %d", route, resp.StatusCode, tc.want)
			}
		}
	}
}

func TestPrivateDesktopAppFailsClosed(t *testing.T) {
	file := filepath.Join(t.TempDir(), "proof")
	t.Setenv(DesktopAppTokenFile, file)
	for _, contents := range []string{"", "short", rand.Text() + "\r\n" + rand.Text(), strings.Repeat("a", 513)} {
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := desktopProof(withDefaults(Config{})); err == nil {
			t.Error("invalid proof accepted")
		}
	}
	if err := os.WriteFile(file, []byte(rand.Text()), 0600); err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []Config{{BindAddress: "0.0.0.0"}, {BindAddress: "::"}, {LocalOwnerSocket: "owner"}, {StartServer: func(string) error { return nil }}} {
		if _, err := desktopProof(withDefaults(cfg)); err == nil {
			t.Error("alternate ingress allowed")
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(file, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := desktopProof(withDefaults(Config{})); err == nil {
			t.Error("world-readable proof accepted")
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := desktopProof(withDefaults(Config{})); err == nil {
		t.Error("missing proof accepted")
	}
}
