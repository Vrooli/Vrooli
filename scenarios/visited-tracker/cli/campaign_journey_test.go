package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// [REQ:VT-REQ-004] The CLI owns argument parsing and campaign selection. Drive
// its real commands against a local endpoint without spawning shell scripts.
func TestCampaignManagementJourney(t *testing.T) {
	t.Setenv("VISITED_TRACKER_CAMPAIGN_ID", "")
	const id = "0e534148-24c7-45ec-b4c2-45fa03c328db"
	const campaign = `{"id":"` + id + `","name":"cli-test-campaign","patterns":["*.go"]}`
	const root = "/api/v1/campaigns"
	const path = root + "/" + id
	for _, step := range []struct {
		args                   []string
		method, path, response string
	}{
		{[]string{"campaigns", "create", "--name", "cli-test-campaign", "--from-agent", "cli-automation", "--pattern", "*.go"}, "POST", root, campaign},
		{[]string{"campaigns", "list"}, "GET", root, `{"campaigns":[` + campaign + `],"count":1}`},
		{[]string{"campaigns", "get", id}, "GET", path, campaign},
		{[]string{"sync"}, "POST", path + "/structure/sync", `{"added":1,"total":2}`},
		{[]string{"visit", "first.go", "--context", "cli-test"}, "POST", path + "/visit", `{"recorded":1}`},
		{[]string{"least-visited", "--limit", "5"}, "GET", path + "/prioritize/least-visited", `{"files":[{"file_path":"second.go","visit_count":0}]}`},
		{[]string{"campaigns", "delete", id}, "DELETE", path, `{"deleted":true}`},
	} {
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		called := make(chan struct{}, 1)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.URL.Path == "/health" {
				fmt.Fprint(w, `{"status":"healthy"}`)
				return
			}
			if r.Method != step.method || r.URL.Path != step.path {
				t.Errorf("%v reached %s %s", step.args, r.Method, r.URL.Path)
				http.Error(w, "unexpected route", 400)
				return
			}
			select {
			case called <- struct{}{}:
			default:
				t.Error("duplicate request")
			}
			if r.Method == "POST" {
				var body struct {
					Name      string   `json:"name"`
					FromAgent string   `json:"from_agent"`
					Patterns  []string `json:"patterns"`
					Files     []string `json:"files"`
					Context   string   `json:"context"`
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if step.path == root && (body.Name != "cli-test-campaign" || body.FromAgent != "cli-automation" || len(body.Patterns) != 1 || body.Patterns[0] != "*.go") {
					t.Errorf("create payload: %#v", body)
				}
				if step.path == path+"/visit" && (len(body.Files) != 1 || body.Files[0] != "first.go" || body.Context != "cli-test") {
					t.Errorf("visit payload: %#v", body)
				}
			}
			if step.args[0] == "least-visited" && r.URL.Query().Get("limit") != "5" {
				t.Errorf("unexpected limit: %s", r.URL.RawQuery)
			}
			fmt.Fprint(w, step.response)
		}))
		app.core.APIOverride = server.URL + "/api/v1"
		err = app.Run(append(step.args, "--json"))
		server.Close()
		if err != nil {
			t.Fatalf("%v: %v", step.args, err)
		}
		if len(called) != 1 {
			t.Fatalf("%v did not reach campaign owner", step.args)
		}
	}
}
