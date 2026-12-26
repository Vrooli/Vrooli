package browseraccess

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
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
		t.Skip("requires a live Agent Manager run and Device Control")
	}
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<title>Ready</title><script>let count=0</script><button id="go" onclick="document.title=['Clicked','Twice','Third','Fourth'][count++]">Continue</button>`)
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
	invoke("device-control", "task", "--session", session.ID, "--request-file", file)
	observe("Clicked")
	invoke("vrooli", "task", session.ID, "--request-file", file)
	observe("Twice")
	// An agent does not author nodes for direct input. A caller supplying a
	// workflow identity must still be able to correlate the result.
	for i, title := range []string{"Third", "Fourth"} {
		instruction := map[string]any{"action": map[string]any{"type": "ACTION_TYPE_CLICK", "click": map[string]string{"selector": "button#go"}}}
		if i == 1 {
			instruction["node_id"] = "caller-step"
		}
		payload, err := json.Marshal(map[string]any{"instruction": instruction})
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, payload, 0600); err != nil {
			t.Fatal(err)
		}
		invoke("device-control", "act", "--session", session.ID, "--request-file", file)
		observe(title)
	}
	for _, tool := range []string{"device-control", "vrooli"} {
		args := []string{session.ID}
		if tool == "device-control" {
			args = []string{"--session", session.ID}
		}
		path := filepath.Join(t.TempDir(), "observation.png")
		output := invoke(tool, append(append([]string{"observe"}, args...), "--out", path)...)
		if bytes.Contains(output, []byte(`"data"`)) || !bytes.Contains(output, []byte(path)) {
			t.Fatalf("unexpected screenshot metadata for %s", tool)
		}
		file, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := png.Decode(bytes.NewReader(file)); err != nil {
			t.Fatal(err)
		}
		var trace struct {
			Events []struct {
				Kind   string
				Effect string `json:"effect_class"`
			}
		}
		if err := json.Unmarshal(invoke(tool, append([]string{"trace"}, args...)...), &trace); err != nil {
			t.Fatal(err)
		}
		var navigation, clicks int
		for _, event := range trace.Events {
			if event.Kind != "action" {
				continue
			}
			switch event.Effect {
			case "navigation":
				navigation++
			case "ui":
				clicks++
			default:
				t.Fatalf("unexpected effect %q", event.Effect)
			}
		}
		if navigation != 1 || clicks != 4 {
			t.Fatalf("%s trace recorded %d navigations and %d clicks, want one navigation and four clicks", tool, navigation, clicks)
		}
	}
}
