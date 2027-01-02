package browseraccess

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRunWorkflowCLIAndMCPUseExactSessionContract(t *testing.T) {
	const id = "run-11d16c55-286d-4be0-b811-209f19d31ac3"
	type observed struct {
		path string
		body object
	}
	requests := make(chan observed, 10)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("X-Agent-Identity-Token") != "signed-fixture" || r.Header.Get("X-Vrooli-Browser-Grant-Receipt") != "fixture-grant" {
			t.Error("missing authenticated POST")
		}
		var body object
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		requests <- observed{r.URL.Path, body}
		_, _ = io.WriteString(w, `{"workflow_version":1}`)
	}))
	defer server.Close()
	env := map[string]string{"DEVICE_CONTROL_API_BASE_URL": server.URL, "VROOLI_AGENT_IDENTITY_TOKEN": "signed-fixture", "VROOLI_BROWSER_GRANT_RECEIPT": "fixture-grant"}
	handler := Handler(Config{Stdout: io.Discard, Stderr: io.Discard, Client: server.Client(), LookupEnv: func(key string) (string, bool) { v, ok := env[key]; return v, ok }})
	b := &brokerClient{baseURL: server.URL + "/api/v1", token: "signed-fixture", grant: "fixture-grant", client: server.Client()}
	file := func(value any) string {
		p := filepath.Join(t.TempDir(), "input.json")
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	checks := []any{object{"type": "ACTION_TYPE_ASSERT", "assert": object{"selector": "#done", "mode": "ASSERTION_MODE_VISIBLE"}}}
	values := object{"text_1": "example"}
	for _, item := range []struct {
		action, tool, suffix string
		flags                []string
		data                 object
	}{
		{"lighthouse", "lighthouse", "lighthouse", []string{"--scenario", "turnstile"}, object{"scenario": "turnstile"}},
		{"promote", "promote_trace", "trace/promote", []string{"--name", "Private", "--assertion", file(checks)}, object{"name": "Private", "assertions": checks, "description": ""}},
		{"validate", "validate_workflow", "workflows/" + id + "/validate", nil, object{}},
		{"repair", "repair_workflow", "workflows/" + id + "/repair", []string{"--node-id", "click-1", "--selector", "#new"}, object{"node_id": "click-1", "selector": "#new"}},
		{"replay", "replay_workflow", "workflows/" + id + "/replay", []string{"--parameters", file(values)}, object{"parameters": values}},
	} {
		cli := []string{item.action, "fixture"}
		args := object{"session_id": "fixture"}
		if strings.HasPrefix(item.suffix, "workflows/") {
			cli = append(cli, "--workflow-id", id, "--workflow-version", "2")
			args["workflow_id"] = id
			item.data["workflow_version"] = float64(2)
		}
		for k, v := range item.data {
			args[k] = v
		}
		if err := handler(t.Context(), append(cli, item.flags...)); err != nil {
			t.Fatalf("%s CLI: %v", item.action, err)
		}
		if _, err := b.call(context.Background(), "browser_"+item.tool, args); err != nil {
			t.Fatalf("%s MCP: %v", item.action, err)
		}
		for i := 0; i < 2; i++ {
			select {
			case got := <-requests:
				if !reflect.DeepEqual(got.body, item.data) || got.path != "/api/v1/browser/sessions/fixture/"+item.suffix {
					t.Fatalf("%s unexpected payload %+v", item.tool, got)
				}
			default:
				t.Fatal("owner request missing")
			}
		}
	}
	for _, args := range []object{
		{"workflow_id": id, "workflow_version": 1.2},
		{"workflow_id": "../escape", "workflow_version": float64(1)},
		{"workflow_id": id, "workflow_version": float64(1), "parameters": object{"identity_token": "fake"}},
		{"workflow_id": id, "workflow_version": float64(1), "parameters": object{"input": false}},
		{"workflow_id": id, "workflow_version": float64(2147483648)},
	} {
		args["session_id"] = "fixture"
		if _, err := b.call(t.Context(), "browser_replay_workflow", args); err == nil {
			t.Fatalf("unsafe replay accepted: %v", args)
		}
	}
	if err := handler(t.Context(), strings.Fields("repair fixture --workflow-id "+id+" --workflow-version 1 --node-id click-1")); err == nil {
		t.Fatal("unqualified repair")
	}
	for _, args := range []string{"lighthouse fixture", "lighthouse fixture --scenario turnstile --url http://localhost:9999", "lighthouse fixture --scenario turnstile --start-url http://localhost:1234"} {
		if err := handler(t.Context(), strings.Fields(args)); err == nil {
			t.Fatal("unsafe audit call", args)
		}
	}
	if _, err := b.call(t.Context(), "browser_lighthouse", object{"scenario": "turnstile", "session_id": "fixture", "url": "http://localhost:9999"}); err == nil {
		t.Fatal("MCP accepted origin override")
	}
	if len(requests) != 0 {
		t.Fatal("invalid arguments reached owner")
	}
}

// Opt-in branch of TestManagedSemanticBrowserLive. Each run uses a separate
// isolated browser and loopback-only page. No project, human tab or device.
func testManagedProgram(t *testing.T, call func(string, object) string) {
	t.Helper()
	page := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path != "/record" && r.URL.Path != "/changed" {
			http.NotFound(w, r)
			return
		}
		id := "save"
		if r.URL.Path == "/record" {
			id = "submit"
		}
		_, _ = io.WriteString(w, `<title>Unconfirmed</title><main id="page"><button id="`+id+`" onclick="document.title=document.title==='Unconfirmed'?'Accepted':'Duplicate';document.querySelector('#result').hidden=false">Save</button><p id="result" hidden>Saved</p></main>`)
	}))
	defer page.Close()
	var session struct {
		ID string `json:"session_id"`
	}
	if json.Unmarshal([]byte(call("open", object{"start_url": page.URL + "/record"})), &session) != nil || session.ID == "" {
		t.Fatal("no program session")
	}
	lease := object{"session_id": session.ID}
	defer call("close", lease)
	observe := func(title string) {
		t.Helper()
		var result struct{ Title string }
		if json.Unmarshal([]byte(call("observe", lease)), &result) != nil || result.Title != title {
			t.Fatalf("expected fixture page %q", title)
		}
	}
	observe("Unconfirmed")
	call("act", object{"session_id": session.ID, "operation": "click", "selector": "#submit"})
	observe("Accepted")
	check := func(selector string) object {
		return object{"type": "ACTION_TYPE_ASSERT", "assert": object{"selector": selector, "mode": "ASSERTION_MODE_VISIBLE"}}
	}
	intent := object{"session_id": session.ID, "name": "Fixture confirmation", "assertions": []any{check("#page"), check("#result")}}
	type revision struct {
		ID         string                  `json:"workflow_id"`
		Version    int                     `json:"workflow_version"`
		Digest     string                  `json:"draft_digest"`
		Inputs     []struct{ Name string } `json:"required_parameters"`
		Definition struct {
			Nodes []struct {
				ID     string
				Action struct{ Click struct{ Selector string } }
			}
		}
	}
	read := func(op string, args object) revision {
		t.Helper()
		var got revision
		if json.Unmarshal([]byte(call(op, args)), &got) != nil || got.Digest == "" || len(got.Definition.Nodes) != 4 || len(got.Inputs) != 1 || got.Inputs[0].Name != "navigation_1" {
			t.Fatalf("unexpected %s revision", op)
		}
		return got
	}
	preview := read("draft_trace", intent)
	saved := read("promote_trace", intent)
	if preview.ID != "" || !strings.HasPrefix(saved.ID, "run-") || saved.Version != 1 || saved.Digest != preview.Digest {
		t.Fatal("private save changed the preview")
	}
	at := func(version int) object {
		return object{"session_id": session.ID, "workflow_id": saved.ID, "workflow_version": version}
	}
	first := read("validate_workflow", at(1))
	if first.Digest != saved.Digest || first.Definition.Nodes[2].Action.Click.Selector != "#submit" {
		t.Fatal("first revision changed")
	}
	repair := at(1)
	repair["node_id"] = first.Definition.Nodes[2].ID
	repair["selector"] = "#save"
	second := read("repair_workflow", repair)
	if second.Digest == first.Digest || second.ID != saved.ID || second.Version != 2 || read("validate_workflow", at(1)).Digest != first.Digest || read("validate_workflow", at(2)).Digest != second.Digest {
		t.Fatal("repair did not preserve both revisions")
	}
	replay := at(2)
	replay["parameters"] = object{"navigation_1": page.URL + "/changed"}
	var out struct {
		Version int `json:"workflow_version"`
		Result  struct {
			Completed bool
			Results   []struct {
				Success bool
				Failure string `json:"failure_class"`
			}
		}
	}
	if json.Unmarshal([]byte(call("replay_workflow", replay)), &out) != nil || out.Version != 2 || !out.Result.Completed || len(out.Result.Results) != 4 {
		t.Fatalf("incomplete fixture replay: %+v", out)
	}
	for _, step := range out.Result.Results {
		if !step.Success {
			t.Fatal("missing action or assertion proof", step.Failure)
		}
	}
	observe("Accepted")
	t.Log("Private trace verified. Two saved revisions, four successful replay steps and one observed effect after the target selector changed.")
}
