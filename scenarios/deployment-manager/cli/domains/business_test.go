package domains

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"github.com/vrooli/cli-core/cliutil"
)

func TestStreetCommands(t *testing.T) {
	cliapptest.IsolateAgentEnvironment(t)
	const document = `{"revision":9007199254740993}`
	file := filepath.Join(t.TempDir(), "request.json")
	if err := os.WriteFile(file, []byte(document), 0600); err != nil {
		t.Fatal(err)
	}
	var requests []string
	inventory := streetInventory(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/deployment/") {
			inventory.ServeHTTP(w, r)
		}
		requests = append(requests, r.Method+" "+strings.TrimPrefix(r.URL.RequestURI(), "/api/v1/"))
		body, err := io.ReadAll(r.Body)
		expected := document
		if r.URL.Path == "/api/v1/shopper/repair" {
			expected = `{"walk_id":"walk1"}`
		}
		if strings.HasPrefix(r.URL.Path, "/api/v1/office/proposals/") {
			expected = ""
		}
		if err != nil || r.Method != "GET" && string(body) != expected {
			t.Errorf("unexpected document %s: %v", body, err)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer server.Close()
	opts := cliutil.APIBaseOptions{DefaultBase: server.URL}
	app := &cliapp.ScenarioApp{APIClient: cliutil.NewAPIClient(cliutil.NewHTTPClient(cliutil.HTTPClientOptions{BaseOptions: opts}), func() cliutil.APIBaseOptions { return opts }, func() string { return "" })}
	raw := testManifest(t)
	commands := map[string]cliapp.Command{}
	for _, g := range CommandGroups(app, raw) {
		for _, c := range g.Commands {
			commands[c.Name] = c
		}
	}
	for _, g := range SubcommandGroups(app, raw) {
		for _, c := range g.Subcommands {
			commands[g.Name+" "+c.Name] = c
		}
	}
	for input, want := range map[string]string{
		"money 2026-12":                "GET business/money?month=2026-12",
		"people pending":               "GET business/people/pending",
		"people pending a":             "",
		"people planner":               "GET business/people/planner",
		"people planner private-title": "",
		"people refusals a&b Mac":      "GET business/people?app=a%26b&refusals_for=Mac",
		"people repairs a&b Linux":     "GET business/people/repairs?app=a%26b&shop=Linux",
		"people repairs a":             "",
		"people refusals a":            "",
		"people list a&b":              "GET business/people?app=a%26b",
		"people add FILE":              "POST business/people",
		"people save FILE":             "PUT business/people",
		"listing get a":                "GET shops/listing?app=a",
		"listing get a&b --editor":     "GET shops/listing?app=a%26b&view=editor",
		"listing get --editor":         "",
		"shops walk website a linux 1 sha256:abc --pictures": "GET shopper/walk?app=a&digest=sha256%3Aabc&include=pictures&platform=linux&shop=website&version=1",
		"shops walk website a linux 1 --pictures":            "",
		"shops installer notes owner":                        "GET shops/website/installer?app=notes&profile=owner",
		"shops download-plugin notes owner":                  "",
		"shops plugin notes owner":                           "GET shops/dir/preparation?app=notes&profile=owner",
		"shops prepare-plugin notes owner FILE":              "POST shops/dir/preparation?app=notes&profile=owner",
		"shops prepare-plugin notes owner":                   "",
		"shops submissions notes owner ios":                  "GET shops/submissions?app=notes&profile=owner&shop=ios",
		"shops submissions notes owner":                      "",
		"shops record-submission FILE":                       "POST shops/submissions",
		"shops record-submission":                            "",
		"shops device-checks notes owner ios":                "GET shopper/device-checks?app=notes&profile=owner&shop=ios",
		"shops device-checks notes owner play check5":        "GET shopper/device-checks?app=notes&id=check5&profile=owner&shop=play",
		"shops device-checks notes owner":                    "",
		"listing pages a":                                    "GET shops/listing?app=a&view=pages",
		"listing save FILE":                                  "PUT shops/listing",
		"office get":                                         "GET office",
		"office calendar a":                                  "GET shops?app=a",
		"office edit FILE":                                   "PUT office",
		"office propose FILE":                                "PUT office",
		"office proposals":                                   "GET office/proposals",
		"office approve 7":                                   "POST office/proposals/7/approve",
		"office reject 7":                                    "POST office/proposals/7/reject",
		"shops list":                                         "GET shops",
		"shops list a two":                                   "GET shops?app=a&profile=two",
		"shops trial linux a two 1.5.0":                      "GET shops/linux/trial?app=a&candidate_version=1.5.0&profile=two",
		"shops trial linux a two":                            "GET shops/linux/trial?app=a&profile=two",
		"shops packages win a 1.2.3":                         "GET shops/win/packages?app=a&version=1.2.3",
		"shops package-status mac a 1":                       "GET shops/mac/packages?app=a&version=1",
		"shops packages mac a 1 FILE":                        "POST shops/mac/packages?app=a&version=1",
		"shops repair walk1":                                 "POST shopper/repair",
		"shops repair":                                       "",
		"shops repair walk1 command":                         "",
		"shops call website open FILE":                       "POST shops/website/open",
		"shops walk website a linux 1 sha256:abc":            "GET shopper/walk?app=a&digest=sha256%3Aabc&platform=linux&shop=website&version=1",
		"secrets plan --scenario test":                       "GET deployment/secrets/test?include_optional=false&resources=&tier=tier-2-desktop",
		"secrets plan --scenario test --resources a,b --tier tier-4-saas --include-optional": "GET deployment/secrets/test?include_optional=true&resources=a%2Cb&tier=tier-4-saas",
		"secrets plan --scenario ../invalid":                                                 "",
		"shops call ../bad open FILE":                                                        "",
		"shops call website ../bad FILE":                                                     "",
		"shops package-status win a 1 FILE":                                                  "",
		"shops packages linux a 1":                                                           "",
		"office get extra":                                                                   "",
		"listing save":                                                                       "",
		"money 2026-13":                                                                      "",
	} {
		t.Run(input, func(t *testing.T) {
			requests = nil
			args := strings.Fields(input)
			n := 2
			if args[0] == "money" {
				n = 1
			}
			cmd := commands[strings.Join(args[:n], " ")]
			if !cmd.NeedsAPI || cmd.RunCtx == nil {
				t.Fatal("missing API command")
			}
			if args[len(args)-1] == "FILE" {
				args[len(args)-1] = file
			}
			ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, args[n:], app, io.Discard, io.Discard)
			if err == nil {
				err = cmd.RunCtx(ctx)
			}
			if (err != nil) != (want == "") || strings.Join(requests, ",") != want {
				t.Errorf("got %v, %v, want %q", requests, err, want)
			}
		})
	}
}

func TestStreetGovernance(t *testing.T) {
	m, err := cliapp.ParseManifest(testManifest(t))
	if err != nil {
		t.Fatal(err)
	}
	writes := map[string]string{
		"office edit": "write", "office propose": "write", "office approve": "write", "office reject": "write",
		"listing save": "write", "people add": "write", "people save": "write",
		"shops download-installer": "write", "shops download-plugin": "write", "shops prepare-plugin": "write", "shops repair": "write", "shops packages": "write", "shops record-submission": "write", "shops call": "destructive",
	}
	for _, name := range []string{"office", "listing", "people", "shops", "secrets", "business"} {
		for _, c := range m.FindGroup(name).Commands {
			key := name + " " + c.Name
			effect, write := writes[key]
			if !write {
				effect = "read"
			}
			g := c.Governance
			if g.Effect != effect || g.RunEligible == write || g.RequiresConfirmation == nil || *g.RequiresConfirmation != write {
				t.Errorf("%s governance = %+v, want %s", key, g, effect)
			}
		}
	}
}

// Match the requests emitted by the actual command bindings against the
// published HTTP inventory. The deployment secrets API has its own contract.
func streetInventory(t *testing.T) *http.ServeMux {
	t.Helper()
	var spec struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				In, Name string
				Required bool
				Schema   struct{ Enum []string }
			}
		}
	}
	raw, err := os.ReadFile("../../docs/api/shops.openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(_ http.ResponseWriter, r *http.Request) {
		t.Errorf("undocumented request %s %s", r.Method, r.URL.Path)
	})
	for path, methods := range spec.Paths {
		for method, op := range methods {
			mux.HandleFunc(strings.ToUpper(method)+" "+path, func(_ http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				for _, param := range op.Parameters {
					if param.In != "query" {
						continue
					}
					if param.Required && !q.Has(param.Name) {
						t.Errorf("%s missing %s", path, param.Name)
					}
					for _, v := range q[param.Name] {
						if len(param.Schema.Enum) > 0 && !slices.Contains(param.Schema.Enum, v) {
							t.Errorf("%s undocumented %s value %q", path, param.Name, v)
						}
					}
					q.Del(param.Name)
				}
				for name := range q {
					t.Errorf("%s undocumented parameter %s", path, name)
				}
			})
		}
	}
	return mux
}
