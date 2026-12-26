package access

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

// [REQ:SEC-ACCESS-003]
func TestAccessSummaryAndExitAll(t *testing.T) {
	var lastMethod, lastPath string
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastMethod, lastPath = r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/access/summary":
			_, _ = io.WriteString(w, `{"pending_asks":1,"active_grants":2,"open_sessions":3}`)
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/access/exit-all":
			_, _ = io.WriteString(w, `{"revoked_grants":2,"closed_sessions":3}`)
		default:
			http.NotFound(w, r)
		}
	})
	server := cliapptest.NewHTTPServer(t, handler)
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}

	if err := runSummary(core, []string{"--json"}); err != nil {
		t.Fatalf("access summary: %v", err)
	}
	if lastMethod != http.MethodGet || lastPath != "/api/v1/access/summary" {
		t.Fatalf("summary request = %s %s", lastMethod, lastPath)
	}

	if err := runExitAll(core, []string{"--json"}); err == nil {
		t.Fatal("exit-all without --yes must be refused")
	}
	if err := runExitAll(core, []string{"--yes", "--json"}); err != nil {
		t.Fatalf("access exit-all: %v", err)
	}
	if lastMethod != http.MethodPost || lastPath != "/api/v1/access/exit-all" {
		t.Fatalf("exit-all request = %s %s", lastMethod, lastPath)
	}
}

// [REQ:SEC-JOB-001]
// [REQ:SEC-FINISH-001]
func TestAskAndWaitWithSignedIdentity(t *testing.T) {
	const id = "ea5813b7-8058-4c09-97e1-8b9587be856f"
	t.Setenv(cliutil.EnvIdentityToken, "invented-proof")
	server := cliapptest.NewHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get(cliutil.HeaderAgentIdentityToken) != "invented-proof" || r.Header.Get("X-Workspace-ID") != "local" {
			t.Error("missing run or workspace binding")
		}
		w.Header().Set("Content-Type", "application/json")
		var response string
		switch r.URL.Path {
		case "/api/v1/access-requests":
			var payload struct {
				Places []place `json:"places"`
				Reason string  `json:"reason"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || len(payload.Places) != 2 || payload.Places[1].Operation != "inject" || payload.Reason != "test job" || r.Header.Get("Idempotency-Key") != "retry" {
				t.Error("incorrect job")
			}
			response = `{"id":"` + id + `","status":"pending"}`
		case "/api/v1/access-requests/" + id + "/finish":
			var report map[string]string
			if err := json.NewDecoder(r.Body).Decode(&report); err != nil || report["report"] != "checked preview" {
				t.Error("missing finish report")
			}
			response = `{"id":"` + id + `","status":"finished"}`
		case "/api/v1/access-requests/" + id + "/wait":
			response = `{"request":{"id":"` + id + `","status":"approved","grant_ids":["a","b"]},"timed_out":false}`
		default:
			http.NotFound(w, r)
			return
		}
		if _, err := io.WriteString(w, response); err != nil {
			t.Error(err)
		}
	}))
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := runJob(core, []string{"--workspace", "local", "--json", "--reason", "test job", "--places", `[{"item_id":"a","operation":"use"},{"item_id":"b","operation":"inject"}]`, "--idempotency-key", "retry"}, "ask"); err != nil {
		t.Fatal(err)
	}
	if err := runJob(core, []string{"--workspace", "local", "--id", id, "--json"}, "wait"); err != nil {
		t.Fatal(err)
	}
	if err := runJob(core, []string{"--workspace", "local", "--id", id, "--report", "checked preview", "--json"}, "finish"); err != nil {
		t.Fatal(err)
	}
}

func TestStepFlags(t *testing.T) {
	count := 0
	server := cliapptest.NewHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Kind     string            `json:"kind"`
			Session  string            `json:"session_id"`
			Proposal map[string]string `json:"proposal"`
		}
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			t.Error(err)
		}
		switch in.Kind {
		case "money":
			if in.Proposal["amount"] != "12.50" || len(in.Proposal) != 5 {
				t.Error("proposal changed")
			}
		case "hands":
			if in.Session != "protected-1" || in.Proposal != nil {
				t.Error("session changed")
			}
		default:
			t.Error("unexpected job")
		}
		count++
		_, _ = io.WriteString(w, `{"id":"one","status":"pending"}`)
	}))
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := runJob(core, []string{"--kind", "money", "--amount", "12.50", "--currency", "USD", "--purpose", "Refund", "--counterparty", "Fixture", "--reference", "txn-example", "--reason", "example", "--json"}, "ask"); err != nil {
		t.Fatal(err)
	}
	if err := runJob(core, []string{"--kind", "hands", "--session-id", "protected-1", "--origin", "https://example.invalid", "--reason", "check", "--json"}, "ask"); err != nil {
		t.Fatal(err)
	}
	if err := runJob(core, []string{"--kind", "money", "--amount", "12.50"}, "ask"); err == nil || count != 2 {
		t.Fatal("missing proposal allowed")
	}
}
