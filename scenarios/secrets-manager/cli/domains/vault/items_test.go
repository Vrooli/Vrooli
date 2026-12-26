package vault

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
)

func TestInventorySearchContinuesThroughPages(t *testing.T) {
	pages := 0
	server := cliapptest.NewHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/vaults/personal/items" || q.Get("q") != "a+b" || q.Get("include_trashed") != "true" || q.Get("limit") != "100" {
			t.Error("search parameters lost")
		}
		pages++
		var response listResponse
		switch q.Get("page") {
		case "1":
			response.Items = make([]item, 100)
		case "2":
			response.Items = []item{{ID: "last"}}
		default:
			t.Error("unexpected page")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response)
	}))
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := runItems(core, []string{"--q", "a+b", "--include-trashed", "--json"}); err != nil {
		t.Fatal(err)
	}
	if pages != 2 {
		t.Fatal("incomplete inventory")
	}
}

func TestHistoryRestoreRequiresCurrentRevision(t *testing.T) {
	calls := 0
	server := cliapptest.NewHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/vaults/personal/items/example/history":
			_, _ = w.Write([]byte(`{"history":[{"version":2}]}`))
		case "POST /api/v1/vaults/personal/items/example/history/2/restore":
			var body map[string]int
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["revision"] != 4 {
				t.Error("missing revision")
			}
			_, _ = w.Write([]byte(`{"revision":5}`))
		default:
			t.Error("unexpected history endpoint")
		}
	}))
	core, err := cliapp.NewScenarioApp(cliapp.ScenarioOptions{Name: "secrets-manager", DefaultAPIBase: server.URL, APIPrefix: "/api/v1", AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	args := []string{"--id", "example", "--json"}
	if err := runHistory(core, args, false); err != nil {
		t.Fatal(err)
	}
	if err := runHistory(core, args, true); err == nil {
		t.Fatal("restored without revision")
	}
	if err := runHistory(core, append(args, "--version", "2", "--revision", "4"), true); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("made %d requests", calls)
	}
}
