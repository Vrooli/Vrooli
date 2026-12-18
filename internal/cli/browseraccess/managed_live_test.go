package browseraccess

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestManagedBrowserLive exercises the installed tools and the complete
// signed-run path. Run explicitly from an eligible local agent session with
// VROOLI_TEST_MANAGED_BROWSER=1 go test ./internal/cli/browseraccess -run TestManagedBrowserLive -count=1
func TestManagedBrowserLive(t *testing.T) {
	if os.Getenv("VROOLI_TEST_MANAGED_BROWSER") != "1" {
		t.Skip("requires a live Agent Manager run and BAS")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>Ready</title><button id="go" onclick="document.title=document.title==='Ready'?'Clicked':'Twice'">Continue</button>`)
	}))
	defer page.Close()
	invoke := func(tool string, args ...string) []byte {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tool, append([]string{"browser"}, args...)...)
		cmd.Stderr = os.Stderr
		data, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s browser %s failed: %v", tool, args[0], err)
		}
		return data
	}
	var preview struct {
		Modes []struct {
			Backend string
			Allowed bool `json:"open_request_allowed"`
		}
	}
	if err := json.Unmarshal(invoke("vrooli", "capabilities", "--required", "observe,control"), &preview); err != nil {
		t.Fatal(err)
	}
	managed := false
	for _, m := range preview.Modes {
		if m.Allowed && m.Backend != "managed" {
			t.Fatal("unexpected access outside the managed profile")
		}
		if m.Backend == "managed" {
			managed = m.Allowed
		}
	}
	if !managed {
		t.Fatal("managed observe/control unavailable")
	}
	var session struct {
		ID string `json:"session_id"`
	}
	if err := json.Unmarshal(invoke("vrooli", "open", "--start-url", page.URL), &session); err != nil || session.ID == "" {
		t.Fatalf("invalid session response: %v", err)
	}
	defer invoke("vrooli", "close", session.ID)
	observe := func(want string) {
		t.Helper()
		var result struct{ Title string }
		if err := json.Unmarshal(invoke("vrooli", "observe", session.ID), &result); err != nil || result.Title != want {
			t.Fatalf("expected fixture title %q: %v", want, err)
		}
	}
	observe("Ready")
	file := filepath.Join(t.TempDir(), "click.json")
	if err := os.WriteFile(file, []byte(`{"operation":"click","selector":"button#go"}`), 0600); err != nil {
		t.Fatal(err)
	}
	invoke("browser-automation-studio", "task", "--session", session.ID, "--request-file", file)
	observe("Clicked")
	invoke("vrooli", "task", session.ID, "--request-file", file)
	observe("Twice")
}
