package browser

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"secrets-manager/cli/internal/testutil"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

func TestProtectedBrowserCommandsUseTrustedTransportAndFixtureRoutes(t *testing.T) {
	worker := testutil.Worker(t)
	manifest, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var requests []string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.Method+" "+r.URL.Path)
		if r.Header.Get(cliutil.HeaderAgentIdentityToken) != worker || r.Header.Get("Authorization") != "" {
			t.Errorf("agent identity header missing: %v", r.Header)
		}
		if r.Header.Get(cliutil.HeaderInvocationScenario) != "secrets-manager" || r.Header.Get(cliutil.HeaderInvocationID) == "" {
			t.Errorf("invocation provenance missing: %v", r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		wantWorkspace := "workspace-a"
		if strings.Contains(string(body), `"action":"clear"`) {
			wantWorkspace = ""
		}
		if got := r.Header.Get("X-Workspace-ID"); got != wantWorkspace {
			t.Errorf("workspace header = %q, want %q", got, wantWorkspace)
		}
		if strings.Contains(string(body), "browser-password") || strings.Contains(string(body), "lease_id") {
			t.Errorf("sensitive material reached fixture: %s", body)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/credential-use/browser/sessions":
			var request openRequest
			if err := json.Unmarshal(body, &request); err != nil {
				t.Errorf("open request: %v", err)
			}
			if request.SuccessSelector != "#signed-in" || request.SubmitSelector != "#submit" || request.Allowed[1] != "submit" {
				t.Errorf("open request lost protected confirmation contract: %+v", request)
			}
			_, _ = io.WriteString(w, `{"session_id":"11111111-1111-4111-8111-111111111111","origin":"https://fixture.test","account":"alice","document_id":"doc-1","exposure_class":"protected_browser","expires_at":"2026-12-06T12:00:00Z"}`)
		case "/api/v1/credential-use/browser/sessions/11111111-1111-4111-8111-111111111111/actions":
			var request actionRequest
			_ = json.Unmarshal(body, &request)
			_, _ = io.WriteString(w, `{"session_id":"11111111-1111-4111-8111-111111111111","status":"active","origin":"https://fixture.test","document_id":"doc-1","operation_class":"protected_confirm_uncertain"}`)
		case "/api/v1/credential-use/browser/sessions/11111111-1111-4111-8111-111111111111/close":
			_, _ = io.WriteString(w, `{"session_id":"11111111-1111-4111-8111-111111111111","status":"closed","operation_class":"closed"}`)
		default:
			http.NotFound(w, r)
		}
	})
	server := cliapptest.NewHTTPServer(t, handler)

	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	core.HTTPClient.SetInvocationHeaderSource(cliutil.InvocationHeaders("secrets-manager", "browser"))
	group := Register(core, manifest)
	commands := map[string]cliapp.Command{}
	for _, command := range group.Subcommands {
		commands[command.Name] = command
	}

	openOutput := &bytes.Buffer{}
	openContext, err := cliapp.NewTestRunContextFromArgs(commands["open"].Args, []string{
		"--workspace", "workspace-a",
		"--grant-id", "grant-1", "--item-id", "item-1", "--account", "alice", "--origin", "https://fixture.test",
		"--target-url", "https://fixture.test/login", "--selectors", `{"username":"#user","password":"#password"}`,
		"--submit-selector", "#submit", "--success-selector", "#signed-in", "--json",
	}, core, openOutput, openOutput)
	if err != nil {
		t.Fatal(err)
	}
	if err := commands["open"].RunCtx(openContext); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(openOutput.String(), "browser-password") || strings.Contains(openOutput.String(), "login_proof") {
		t.Fatalf("open output is not metadata-safe: %s", openOutput)
	}

	for _, action := range []string{"fill", "clear", "submit", "confirm"} {
		args := []string{"--session-id", "11111111-1111-4111-8111-111111111111", "--action", action, "--json"}
		if action != "clear" {
			args = append(args, "--workspace", "workspace-a")
		}
		ctx, err := cliapp.NewTestRunContextFromArgs(commands["act"].Args, args, core, io.Discard, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		if err := commands["act"].RunCtx(ctx); err != nil {
			t.Fatalf("act %s: %v", action, err)
		}
	}
	closeContext, err := cliapp.NewTestRunContextFromArgs(commands["close"].Args, []string{"--session-id", "11111111-1111-4111-8111-111111111111", "--workspace", "workspace-a", "--json"}, core, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := commands["close"].RunCtx(closeContext); err != nil {
		t.Fatal(err)
	}

	if len(requests) != 6 || requests[0] != "POST /api/v1/credential-use/browser/sessions" || requests[5] != "POST /api/v1/credential-use/browser/sessions/11111111-1111-4111-8111-111111111111/close" {
		t.Fatalf("fixture requests = %#v", requests)
	}
}

func TestProtectedBrowserCommandsRejectNonUUIDSessionIDs(t *testing.T) {
	manifest, err := os.ReadFile("../../manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	group := Register(nil, manifest)
	var act cliapp.Command
	for _, command := range group.Subcommands {
		if command.Name == "act" {
			act = command
		}
	}
	ctx, err := cliapp.NewTestRunContextFromArgs(act.Args, []string{"--session-id", "../../secret", "--action", "fill", "--json"}, nil, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err := act.RunCtx(ctx); err == nil || !strings.Contains(err.Error(), "valid protected browser session UUID") {
		t.Fatalf("invalid session id error = %v", err)
	}
}
