package discovery

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestDesktopConnectorHasNoHostOrRedirectFallback(t *testing.T) {
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", path)
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/managed-connector" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Error("invalid runtime call")
		}
		switch calls.Add(1) {
		case 1:
			if r.Method != http.MethodGet {
				t.Error("status must be read-only")
			}
			fmt.Fprint(w, `{"port":0}`)
		case 2:
			if r.Method != http.MethodPost {
				t.Error("activation requires POST")
			}
			fmt.Fprint(w, `{"port":30242}`)
		case 3:
			http.Redirect(w, r, "/redirect", 307)
		case 4:
			fmt.Fprint(w, `{"port":65536}`)
		default:
			t.Error("unexpected extra runtime call")
		}
	}))
	defer server.Close()
	ctx := t.Context()
	t.Setenv("VROOLI_RUNTIME_URL", "https://example.invalid")
	if _, err := StartDesktopConnector(ctx); err == nil {
		t.Fatal("accepted non-loopback runtime")
	}
	t.Setenv("VROOLI_RUNTIME_URL", server.URL)
	if got, err := DesktopConnectorEndpoint(ctx); err != nil || got != "" {
		t.Fatal("unexpected listener")
	}
	if got, err := StartDesktopConnector(ctx); err != nil || got != "http://127.0.0.1:30242" {
		t.Fatal("failed activation")
	}
	if _, err := StartDesktopConnector(ctx); err == nil {
		t.Fatal("followed redirect")
	}
	if _, err := DesktopConnectorEndpoint(ctx); err == nil {
		t.Fatal("invalid listener")
	}
}
