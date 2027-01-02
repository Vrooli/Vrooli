package onboarding

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHTTPHandoffClientRefusesWhenEndpointUnset(t *testing.T) {
	_, err := (HTTPHandoffClient{}).Resolve(context.Background(), HandoffRequest{NodeID: "node-1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "start vrooli-onboarding")
}

func TestHTTPHandoffClientCarriesIdentityAndDecodesSelection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, "Bearer onboarding-token", r.Header.Get("Authorization"))
		var request HandoffRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, HandoffRequest{Target: "node-1", MachineID: "machine-1", NodeID: "node-1", NodeKind: "agent"}, request)
		_, _ = w.Write([]byte(`{"scenarios":["demo"],"apply":true}`))
	}))
	defer server.Close()

	selection, err := (HTTPHandoffClient{Endpoint: HandoffEndpoint(server.URL), Token: "onboarding-token"}).Resolve(context.Background(), HandoffRequest{Target: "node-1", MachineID: "machine-1", NodeID: "node-1", NodeKind: "agent"})
	require.NoError(t, err)
	require.True(t, selection.Apply)
	require.Equal(t, []string{"demo"}, selection.Scenarios)
}

func TestHTTPHandoffClientRefusesWithoutAuthorization(t *testing.T) {
	_, err := (HTTPHandoffClient{Endpoint: "http://example.test/api/v2/handoff"}).Resolve(context.Background(), HandoffRequest{NodeID: "node-1"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "VROOLI_ONBOARDING_API_TOKEN")
}

// A control plane that booted before vrooli-onboarding was reachable, or
// without an env token, must not stay pairing-only until restart: the handoff
// resolves its endpoint and credential on every call, and a credential that
// already names its scheme (LocalSession) is sent as-is.
func TestHTTPHandoffClientResolvesEndpointAndCredentialPerCall(t *testing.T) {
	var authorization string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authorization = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"apply":false}`))
	}))
	defer server.Close()
	client := HTTPHandoffClient{
		ResolveEndpoint: func(context.Context) (string, error) { return server.URL, nil },
		ResolveToken:    func(context.Context) (string, error) { return "LocalSession abc", nil },
	}
	if _, err := client.Resolve(context.Background(), HandoffRequest{Target: "node-1"}); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if authorization != "LocalSession abc" {
		t.Fatalf("Authorization = %q, want the scheme-carrying credential unchanged", authorization)
	}

	unavailable := HTTPHandoffClient{
		ResolveEndpoint: func(context.Context) (string, error) { return "", errors.New("vrooli-onboarding not registered") },
	}
	_, err := unavailable.Resolve(context.Background(), HandoffRequest{Target: "node-1"})
	if err == nil || !strings.Contains(err.Error(), "control plane") || strings.Contains(err.Error(), "on the target") {
		t.Fatalf("error = %v, want a remedy naming the control plane, not the target", err)
	}
}

func TestHandoffEndpointUsesStableRoute(t *testing.T) {
	require.Equal(t, "http://example.test"+HandoffPath, HandoffEndpoint("http://example.test/"))
	require.Equal(t, "http://example.test"+HandoffPath, HandoffEndpoint("http://example.test"+HandoffPath))
	require.Empty(t, HandoffEndpoint("  "))
}

type fakeRunner struct {
	command string
	result  Result
}

func (f *fakeRunner) Run(_ context.Context, _ Target, command string) (Result, error) {
	f.command = command
	return f.result, nil
}

func TestApplySendsCapabilityDocumentWithoutArgvJSON(t *testing.T) {
	selection := Selection{Scenarios: []string{"alpha", "beta"}, OptionalResources: []string{"ollama"}, Apply: true}
	runner := &fakeRunner{result: Result{ExitCode: 0, Stdout: `{"status":"applied"}`}}
	result, err := Apply(context.Background(), runner, Target{Host: "node"}, selection)
	if err != nil {
		t.Fatalf("Apply() error: %v", err)
	}
	if result.ExitCode != 0 || !strings.Contains(runner.command, "handoff apply --selection") {
		t.Fatalf("unexpected remote result/command: %+v %q", result, runner.command)
	}
	if !strings.Contains(runner.command, "$HOME/.vrooli/bin/vrooli-onboarding") || !strings.Contains(runner.command, "command -v vrooli-onboarding") {
		t.Fatalf("command does not resolve the runtime-home CLI before PATH fallback: %q", runner.command)
	}
	if !strings.Contains(runner.command, `PATH="$HOME/.vrooli/bin:$HOME/.local/bin:$PATH"`) {
		t.Fatalf("command does not expose runtime bins to auto-start: %q", runner.command)
	}
	if strings.Contains(runner.command, "scenario restart vrooli-onboarding") {
		t.Fatalf("apply command must not restart the target onboarding service before the durable commit: %q", runner.command)
	}
	if strings.Contains(runner.command, `"alpha"`) || strings.Contains(runner.command, "ollama") {
		t.Fatalf("selection JSON leaked into command argv: %q", runner.command)
	}
	if !strings.Contains(runner.command, "mktemp") || !strings.Contains(runner.command, "base64") {
		t.Fatalf("command does not use a private stdin/file handoff: %q", runner.command)
	}
}

// Both programs come from this tree, so what Bridge sends must be a command that
// vrooli-onboarding has, with the flags it takes.
func TestTheOtherComputerKnowsWhatIsSent(t *testing.T) {
	text, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "vrooli-onboarding", "cli", "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Groups []struct {
			Name     string `json:"name"`
			Commands []struct {
				Name  string `json:"name"`
				Flags []struct {
					Name     string `json:"name"`
					Required bool   `json:"required"`
				} `json:"flags"`
			} `json:"commands"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(text, &manifest); err != nil {
		t.Fatal(err)
	}
	runner := &fakeRunner{}
	if _, err := Apply(t.Context(), runner, Target{}, Selection{}); err != nil {
		t.Fatal(err)
	}
	_, line, found := strings.Cut(runner.command, `"$cli" --auto-start `)
	if !found {
		t.Fatalf("sent %q", runner.command)
	}
	words := strings.Fields(line)
	for _, group := range manifest.Groups {
		for _, command := range group.Commands {
			if group.Name != words[0] || command.Name != words[1] {
				continue
			}
			for _, flag := range command.Flags {
				if flag.Required && !slices.Contains(words, "--"+flag.Name) {
					t.Errorf("%q lacks --%s", line, flag.Name)
				}
			}
			return
		}
	}
	t.Errorf("vrooli-onboarding has no command for %q", line)
}

func TestAnOlderComputerIsNamedAsOlder(t *testing.T) {
	runner := &sequenceRunner{results: []Result{{ExitCode: 1, Stderr: "Unknown command: handoff"}}}
	result, err := ApplyAndReadiness(t.Context(), runner, Target{}, Selection{})
	if err != nil || result.ExitCode != 1 || !strings.Contains(result.Stderr, "Update Vrooli there first") || len(runner.commands) != 1 {
		t.Errorf("result = %+v, %v, asked %d times", result, err, len(runner.commands))
	}
}

func TestReadinessExitCode(t *testing.T) {
	if code, err := ReadinessExitCode(Result{ExitCode: 0}, nil); err != nil || code != 0 {
		t.Fatalf("green result = %d, %v", code, err)
	}
	if code, err := ReadinessExitCode(Result{ExitCode: 2}, nil); err != nil || code != 2 {
		t.Fatalf("remote readiness result = %d, %v", code, err)
	}
	if code, err := ReadinessExitCode(Result{}, context.DeadlineExceeded); err == nil || code != 75 {
		t.Fatalf("transport failure = %d, %v", code, err)
	}
}

func TestApplyAndReadinessReturnsAuthoritativeRemoteReport(t *testing.T) {
	runner := &sequenceRunner{results: []Result{
		{ExitCode: 0, Stdout: `{"status":"applied"}`},
		{ExitCode: 0, Stdout: `{"status":"ready"}`},
	}}
	result, err := ApplyAndReadiness(context.Background(), runner, Target{Host: "example.test"}, Selection{Scenarios: []string{"demo"}, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 || result.Stdout != `{"status":"ready"}` {
		t.Fatalf("readiness result = %+v", result)
	}
	if len(runner.commands) != 2 || !strings.Contains(runner.commands[1], "readiness --json") || !strings.Contains(runner.commands[1], "$HOME/.vrooli/bin/vrooli-onboarding") {
		t.Fatalf("commands = %#v", runner.commands)
	}
}

func TestApplyAndReadinessCarriesPerItemDispositions(t *testing.T) {
	runner := &sequenceRunner{results: []Result{
		{ExitCode: 0, Stdout: `{"status":"applied","items":[{"id":"safeguard:tpm","kind":"safeguard","name":"tpm","disposition":"not_applicable","error":"macOS has no TPM interface","remediation":"skip on macOS"}]}`},
		{ExitCode: 0, Stdout: `{"status":"ready"}`},
	}}
	result, err := ApplyAndReadiness(context.Background(), runner, Target{Host: "example.test"}, Selection{Scenarios: []string{"demo"}, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Dispositions) != 1 || result.Dispositions[0].Disposition != "not_applicable" || result.Dispositions[0].Name != "tpm" {
		t.Fatalf("dispositions = %#v", result.Dispositions)
	}
}

func TestApplyAndReadinessNormalizesRunnerOutcome(t *testing.T) {
	runner := &sequenceRunner{results: []Result{
		{ExitCode: 2, Stdout: `{"status":"blocked","items":[{"id":"host:autoheal","kind":"safeguard","name":"autoheal","outcome":"blocked","error":"missing","remediation":"apply it"}]}`},
		{ExitCode: 2, Stdout: `{"status":"degraded","items":[{"id":"host:tpm","kind":"safeguard","name":"tpm","outcome":"not_applicable"}]}`},
	}}
	result, err := ApplyAndReadiness(context.Background(), runner, Target{Host: "example.test"}, Selection{Scenarios: []string{"demo"}, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Dispositions) != 2 || result.Dispositions[0].Disposition != "blocked" || result.Dispositions[1].Disposition != "not_applicable" {
		t.Fatalf("normalized dispositions = %#v", result.Dispositions)
	}
}

func TestApplyAndReadinessRetainsReadinessWhenApplyReportsBlockers(t *testing.T) {
	runner := &sequenceRunner{results: []Result{
		{ExitCode: 2, Stderr: "configuration is not complete: 6 blocking item(s) remain"},
		{ExitCode: 2, Stdout: `{"blockers":[{"kind":"host","name":"launchagent","reason":"unsupported","remediation":"use the supported service path"}]}`},
	}}
	result, err := ApplyAndReadiness(context.Background(), runner, Target{Host: "example.test"}, Selection{Scenarios: []string{"demo"}, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 2 || !strings.Contains(result.Stdout, `"launchagent"`) || !strings.Contains(result.Stderr, "6 blocking") {
		t.Fatalf("merged readiness result = %+v", result)
	}
	if len(runner.commands) != 2 || !strings.Contains(runner.commands[1], "readiness --json") {
		t.Fatalf("commands = %#v", runner.commands)
	}
}

type sequenceRunner struct {
	results  []Result
	commands []string
}

func (r *sequenceRunner) Run(_ context.Context, _ Target, command string) (Result, error) {
	r.commands = append(r.commands, command)
	result := r.results[0]
	r.results = r.results[1:]
	return result, nil
}

func TestIncompleteBlockersNamesEachBlockingItem(t *testing.T) {
	stderr := "Error: configuration is not complete: 2 blocking item(s) remain; blockers: credential vrooli/openrouter:api-key — the credential is declared and not configured. Next: Provide it. | readiness credential_store — credential_store status is still being checked. Next: Retry.\nmore output"
	got := IncompleteBlockers(stderr)
	if len(got) != 2 || got[0] != "credential vrooli/openrouter:api-key" || got[1] != "readiness credential_store" {
		t.Fatalf("IncompleteBlockers = %#v", got)
	}
	if IncompleteBlockers("remote failure: exit 70") != nil {
		t.Fatal("a message without a blocker list names no blockers")
	}
}
