package discovery

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

func desktopFixture(t *testing.T, handler http.HandlerFunc) string {
	t.Helper()
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	file := filepath.Join(t.TempDir(), "credential")
	if err := os.WriteFile(file, []byte("fixture-child-control\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", file)
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	t.Setenv("VROOLI_RUNTIME_URL", srv.URL)
	return srv.URL
}

func TestDesktopAppControlChecksPathProofAndState(t *testing.T) {
	var calls atomic.Int32
	dir := t.TempDir()
	desktopFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Authorization") != "Bearer fixture-child-control" {
			t.Error("wrong authorization or method")
		}
		body := map[string]string{}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["app"] != "alpha" {
			t.Error("wrong request")
		}
		switch r.URL.Path {
		case "/apps/start":
			if body["path"] != dir || len(body) != 2 {
				t.Error("missing verified directory")
			}
			fmt.Fprint(w, `{"running":true,"port":30117}`)
		case "/apps/status", "/apps/stop":
			if len(body) != 1 {
				t.Error("arbitrary path forwarded")
			}
			fmt.Fprint(w, `{"running":false,"port":0}`)
		default:
			t.Error("unexpected supervisor operation")
		}
	})
	if live, err := DesktopAppRunning(t.Context(), "alpha"); err != nil || live {
		t.Fatal(err)
	}
	if err := StartDesktopApp(t.Context(), "alpha", dir); err != nil {
		t.Fatal(err)
	}
	if err := StopDesktopApp(t.Context(), "alpha"); err != nil {
		t.Fatal(err)
	}
	if StartDesktopApp(t.Context(), "../other", dir) == nil || StartDesktopApp(t.Context(), "alpha", "relative") == nil || calls.Load() != 3 {
		t.Fatal("invalid selection reached supervisor")
	}
}

func TestDesktopAppRejectsRedirectAndMalformedReply(t *testing.T) {
	var leaked atomic.Bool
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { leaked.Store(true) }))
	defer other.Close()
	for _, reply := range []string{"", "not-json", `{}`, `{"running":false}`, `{"running":false,"port":1}`, `{"running":true,"port":65536}`, `{"running":true,"port":0}`, strings.Repeat(" ", 4096) + `{"running":true,"port":1}`} {
		desktopFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if reply == "" {
				http.Redirect(w, r, other.URL, http.StatusTemporaryRedirect)
				return
			}
			fmt.Fprint(w, reply)
		})
		if _, err := DesktopAppRunning(t.Context(), "alpha"); err == nil {
			t.Fatal("invalid status accepted")
		}
	}
	if leaked.Load() {
		t.Fatal("followed redirect")
	}
}

func TestDesktopAppCredentialIsLocalAndPrivate(t *testing.T) {
	var calls atomic.Int32
	address := desktopFixture(t, func(http.ResponseWriter, *http.Request) { calls.Add(1) })
	for _, target := range []string{"http://example.invalid:9080", address + "/other", address + "?secret=1", address + "#fragment"} {
		t.Setenv("VROOLI_RUNTIME_URL", target)
		if _, err := DesktopAppRunning(t.Context(), "alpha"); err == nil {
			t.Fatal("invalid runtime URL")
		}
	}
	t.Setenv("VROOLI_RUNTIME_URL", address)
	token := os.Getenv("VROOLI_AUTH_LOCAL_TOKEN_FILE")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(token, 0644); err != nil {
			t.Fatal(err)
		}
		if _, err := DesktopAppRunning(t.Context(), "alpha"); err == nil {
			t.Fatal("public credential accepted")
		}
		if err := os.Chmod(token, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(token, token+"-alias"); err != nil {
			t.Fatal(err)
		}
		t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", token+"-alias")
		if _, err := DesktopAppRunning(t.Context(), "alpha"); err == nil {
			t.Fatal("credential alias accepted")
		}
	}
	t.Setenv("VROOLI_AUTH_LOCAL_TOKEN_FILE", token)
	if err := os.WriteFile(token, []byte(strings.Repeat("a", 4097)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := DesktopAppRunning(t.Context(), "alpha"); err == nil || calls.Load() != 0 {
		t.Fatal("invalid request sent")
	}
}
