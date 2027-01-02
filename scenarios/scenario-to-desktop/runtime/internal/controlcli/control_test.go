package controlcli

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestPackagedControlArguments(t *testing.T) {
	local := localEndpoint(18080, "trial-token")
	for _, args := range [][]string{
		{"port", "--service", "api", "--port-name", "http"},
		{"--service=api", "--port-name=http", "port"},
		{"--service", "api", "port", "--port-name", "http"},
	} {
		cfg, err := parseFlags(args, local)
		if err != nil || cfg.command != "port" || cfg.serviceID != "api" || cfg.portName != "http" || cfg.host != "127.0.0.1" || cfg.port != local.port || cfg.tokenFile != local.tokenFile {
			t.Errorf("arguments %q did not preserve requested service and endpoint, got %+v, err %v", args, cfg, err)
		}
	}
	for _, args := range [][]string{
		{"--host", "localhost", "ready"}, {"ports", "--host=localhost"},
		{"--port", "1111", "port"}, {"port", "--port=1111"},
		{"ready", "--app-data", "other"}, {"--token-file", "other", "ports"}, {"logs", "--token-file=other"},
		{"shutdown", "unexpected"}, {"ready", "--", "--host=localhost"},
	} {
		if _, err := parseFlags(args, local); err == nil {
			t.Errorf("accepted unexpected argument in %q", args)
		}
	}
	cfg, err := parseFlags([]string{"credentials", "status", "--identity", "fixture", "--field", "sample"}, local)
	if err != nil || len(cfg.commandArgs) != 5 || cfg.commandArgs[0] != "status" {
		t.Fatalf("credential arguments were lost")
	}
	standalone, err := parseFlags([]string{"--port", "30120", "logs", "--service", "api", "--lines", "100"}, config{})
	if err != nil || standalone.port != 30120 || standalone.lines != 100 || standalone.serviceID != "api" {
		t.Fatalf("standalone command lost parameters")
	}
}

func TestLocalPortAuthenticatesOnlyTheSelectedRuntime(t *testing.T) {
	tokenFile := filepath.Join(t.TempDir(), "control")
	if err := os.WriteFile(tokenFile, []byte("test-value"), 0600); err != nil {
		t.Fatal(err)
	}
	var forwarded atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { forwarded.Store(true) }))
	defer other.Close()
	for _, port := range []int{31001, 0, -1, 65536} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/ports" || r.Header.Get("Authorization") != "Bearer test-value" {
				t.Error("missing authorization or unexpected path")
				http.Error(w, "denied", 403)
				return
			}
			if port == -1 {
				http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
				return
			}
			fmt.Fprintf(w, `{"services":{"api":{"http":%d}}}`, port)
		}))
		actual, err := LocalPort(server.Listener.Addr().(*net.TCPAddr).Port, tokenFile, "api", "http")
		server.Close()
		if port == 31001 {
			if err != nil || actual != port {
				t.Fatalf("valid allocation returned %d, %v", actual, err)
			}
		} else if err == nil {
			t.Fatalf("accepted invalid endpoint case %d", port)
		}
	}
	if forwarded.Load() {
		t.Error("followed a redirect outside the selected runtime")
	}
}
