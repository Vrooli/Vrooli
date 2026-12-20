package workspaceipc

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/vrooli/api-core/workspaceipc/desktop"
)

func TestDesktopProcessLink(t *testing.T) {
	const caller, provider = "web-console", "agent-manager"
	if os.Getenv("WORKSPACE_TEST_CLIENT") == "1" {
		if _, present := os.LookupEnv(LaunchEnv); present {
			t.Fatal("launch credentials would leak to descendants")
		}
		c := PrivateClient(provider, caller, 3*time.Second)
		if c == nil {
			t.Fatal("missing private transport")
		}
		res, err := PostJSON(t.Context(), c, nil, nil, nil, "/view", nil)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			t.Fatal(res.StatusCode)
		}
		return
	}
	link := desktop.Link{Provider: provider, Caller: caller, Channel: desktop.Browser}
	server, client, err := link.Pair()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("VROOLI_DESKTOP_MODE", "true")
	t.Setenv("VROOLI_AUTH_MODE", "personal_local")
	t.Setenv("VROOLI_SCENARIO", provider)
	old := desktopLinks
	defer func() { desktopLinks = old }()
	desktopLinks = map[string]string{link.Key(): server}
	stop, err := ServePrivate(t.Context(), provider, caller, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestDesktopProcessLink$")
	links, _ := json.Marshal(map[string]string{link.Key(): client})
	cmd.Env = []string{"WORKSPACE_TEST_CLIENT=1", "VROOLI_AUTH_MODE=personal_local", "VROOLI_DESKTOP_MODE=true", "VROOLI_SCENARIO=" + caller, LaunchEnv + "=" + string(links)}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("private client: %v %s", err, out)
	}
}
