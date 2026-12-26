package generate

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliapptest"
	"test-data-generator/cli/internal/support"
)

func TestRegisterExposesSupportedGenerateCommands(t *testing.T) {
	group := Register(&cliapp.ScenarioApp{})
	if group.Name != "generate" || !group.NeedsAPI {
		t.Fatalf("group = %#v", group)
	}
	want := []string{"users", "companies", "products", "orders", "custom"}
	got := make([]string, 0, len(group.Subcommands))
	for _, command := range group.Subcommands {
		got = append(got, command.Name)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("commands = %#v, want %#v", got, want)
	}
}

func TestBuildPayloadCombinesGenerationOptions(t *testing.T) {
	got, err := buildPayload(generateOptions{
		count: 3, format: "csv", fields: "name, email", seed: "fixed-seed",
	}, json.RawMessage(`{"score":"number"}`))
	if err != nil {
		t.Fatalf("buildPayload() error: %v", err)
	}
	var body struct {
		Count  int             `json:"count"`
		Format string          `json:"format"`
		Fields []string        `json:"fields"`
		Seed   string          `json:"seed"`
		Schema json.RawMessage `json:"schema"`
	}
	if err := json.Unmarshal(got, &body); err != nil {
		t.Fatalf("payload JSON: %v", err)
	}
	if body.Count != 3 || body.Format != "csv" || body.Seed != "fixed-seed" {
		t.Fatalf("payload = %#v", body)
	}
	if !reflect.DeepEqual(body.Fields, []string{"name", "email"}) {
		t.Fatalf("fields = %#v", body.Fields)
	}
	if string(body.Schema) != `{"score":"number"}` {
		t.Fatalf("schema = %s", body.Schema)
	}
}

func TestBuildPayloadUsesValidatedBodyFileVerbatim(t *testing.T) {
	path := filepath.Join(t.TempDir(), "body.json")
	want := []byte(`{"schema":{"active":"boolean"},"count":4}`)
	if err := os.WriteFile(path, want, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := buildPayload(generateOptions{bodyFile: path, count: 99}, nil)
	if err != nil {
		t.Fatalf("buildPayload(body-file) error: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("payload = %s, want %s", got, want)
	}
}

func TestRunCustomRejectsMissingOrMalformedSchema(t *testing.T) {
	if err := runCustom(&cliapp.ScenarioApp{}, nil); err == nil || !strings.Contains(err.Error(), "requires --schema") {
		t.Fatalf("runCustom(empty) error = %v", err)
	}
	if err := runCustom(&cliapp.ScenarioApp{}, []string{"--schema", "{"}); err == nil || !strings.Contains(err.Error(), "parse --schema") {
		t.Fatalf("runCustom(malformed schema) error = %v", err)
	}
}

func TestFormatDataHandlesJSONAndStringFormats(t *testing.T) {
	tests := []struct {
		name    string
		resp    support.GenerateResponse
		opts    generateOptions
		want    string
		wantErr bool
	}{
		{name: "empty", resp: support.GenerateResponse{}, want: ""},
		{name: "compact JSON", resp: support.GenerateResponse{Format: "json", Data: []byte(`[{"id":1}]`)}, want: `[{"id":1}]`},
		{name: "pretty JSON", resp: support.GenerateResponse{Format: "json", Data: []byte(`[{"id":1}]`)}, opts: generateOptions{pretty: true}, want: "[\n  {\n    \"id\": 1\n  }\n]"},
		{name: "CSV string", resp: support.GenerateResponse{Format: "csv", Data: []byte(`"id,name\n1,Ada"`)}, want: "id,name\n1,Ada"},
		{name: "invalid pretty JSON", resp: support.GenerateResponse{Format: "json", Data: []byte("not-json")}, opts: generateOptions{pretty: true}, wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := formatData(test.resp, test.opts)
			if (err != nil) != test.wantErr {
				t.Fatalf("formatData() error = %v, wantErr %t", err, test.wantErr)
			}
			if err == nil && string(got) != test.want {
				t.Fatalf("formatData() = %q, want %q", got, test.want)
			}
		})
	}
}

func TestRunTypePostsExpectedPayloadAndWritesResponseData(t *testing.T) {
	var received struct {
		Count  int      `json:"count"`
		Format string   `json:"format"`
		Fields []string `json:"fields"`
		Seed   string   `json:"seed"`
	}
	server := cliapptest.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/generate/users" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"type":"users","format":"json","count":2,"data":[{"name":"Ada"}]}}`))
	}))

	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "test-data-generator", Version: "1.0.0", DefaultAPIBase: server.URL,
		APIPrefix: "/api", AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp() error: %v", err)
	}
	app.APIOverride = server.URL
	output := filepath.Join(t.TempDir(), "users.json")
	args := []string{"--count", "2", "--format", "json", "--fields", "name", "--seed", "stable", "--output", output, "--json"}
	report := cliapptest.CaptureStdout(t, func() error { return runType(app, args, "users") })
	if received.Count != 2 || received.Format != "json" || received.Seed != "stable" || !reflect.DeepEqual(received.Fields, []string{"name"}) {
		t.Fatalf("request body = %#v", received)
	}
	if !strings.Contains(report, "Generated 2 users record(s) in json format") {
		t.Fatalf("report = %s", report)
	}
	written, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != `[{"name":"Ada"}]` {
		t.Fatalf("output file = %s", written)
	}
}

func TestRunCustomPostsSchemaAndWritesStringFormat(t *testing.T) {
	var received struct {
		Count  int             `json:"count"`
		Format string          `json:"format"`
		Schema json.RawMessage `json:"schema"`
	}
	server := cliapptest.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/generate/custom" {
			t.Fatalf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"success":true,"data":{"type":"custom","format":"csv","count":1,"data":"id,name\n1,Ada"}}`))
	}))
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "test-data-generator", Version: "1.0.0", DefaultAPIBase: server.URL,
		APIPrefix: "/api", AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp() error: %v", err)
	}
	app.APIOverride = server.URL
	output := filepath.Join(t.TempDir(), "custom.csv")
	args := []string{"--schema", `{"name":"string"}`, "--count", "1", "--format", "csv", "--output", output, "--json"}
	report := cliapptest.CaptureStdout(t, func() error { return runCustom(app, args) })
	if received.Count != 1 || received.Format != "csv" || string(received.Schema) != `{"name":"string"}` {
		t.Fatalf("request body = %#v", received)
	}
	if !strings.Contains(report, "Generated 1 custom record(s) in csv format") {
		t.Fatalf("report = %s", report)
	}
	written, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(written) != "id,name\n1,Ada" {
		t.Fatalf("output file = %q", written)
	}
}
