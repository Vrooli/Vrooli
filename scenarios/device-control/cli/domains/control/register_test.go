package control

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	connectrpc "connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	testutil "github.com/vrooli/cli-core/cliapptest"
	agentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents"
	agentsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	devicesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/structpb"
)

// Embedding keeps this source-shape check valid when the governed runner
// invokes Go with -trimpath, which intentionally removes absolute source
// paths from runtime.Caller.
//
//go:embed register.go
var registerSource []byte

func TestRegisteredRESTPathsUseScenarioRelativePaths(t *testing.T) {
	// ScenarioApp.Request adds /api/v1. A fully-qualified path here creates the
	// exact /api/v1/api/v1 regression that first-contact testing exposed.
	requestLiteral := regexp.MustCompile(`core\.Request\([^\n]*,\s*"([^"]+)"`)
	for _, match := range requestLiteral.FindAllStringSubmatch(string(registerSource), -1) {
		path := match[1]
		if strings.HasPrefix(path, "/api/v1") {
			t.Fatalf("Request path %q is already API-prefixed; pass a scenario-relative path", path)
		}
		if !strings.HasPrefix(path, "/") {
			t.Fatalf("Request path %q must begin with /", path)
		}
	}
}

func TestConnectWatchReprobesUntilOnboardingIsReady(t *testing.T) {
	var requests atomic.Int32
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/devices/connect" {
			t.Fatalf("request = %s %s, want POST /api/v1/devices/connect", r.Method, r.URL.Path)
		}
		if n := requests.Add(1); n == 1 {
			_, _ = w.Write([]byte(`{"kind":"android","rungs":[{"id":"host-node","status":"available","next_action":"No action required."},{"id":"android-sdk","status":"available","next_action":"No action required."},{"id":"usb-debugging","status":"unavailable","next_action":"Connect the phone."}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"kind":"android","rungs":[{"id":"host-node","status":"available","next_action":"No action required."},{"id":"android-sdk","status":"available","next_action":"No action required."},{"id":"usb-debugging","status":"available","next_action":"Device is authorized."}]}`))
	}))
	_ = server

	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	var stdout bytes.Buffer
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "kind", Required: true},
		{Name: "watch", Bool: true},
		{Name: "watch-seconds", Default: "1"},
	}}
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{"--kind", "android", "--watch", "--json"}, core, &stdout, &stdout)
	if err != nil {
		t.Fatalf("parse context: %v", err)
	}
	if err := connect(ctx, core); err != nil {
		t.Fatalf("connect: %v", err)
	}
	var report struct {
		Rungs []struct {
			Status string `json:"status"`
		} `json:"rungs"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("decode output %q: %v", stdout.String(), err)
	}
	if len(report.Rungs) != 3 || report.Rungs[2].Status != "available" {
		t.Fatalf("report = %+v, want all three rungs available", report)
	}
	if requests.Load() < 2 {
		t.Fatalf("requests = %d, want at least two live probes", requests.Load())
	}
	if !strings.Contains(stdout.String(), "transitions") {
		t.Fatalf("watch output = %q, want transition history", stdout.String())
	}
}

func TestConnectRejectsInvalidWatchWindow(t *testing.T) {
	core := testutil.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"rungs":[]}`))
	}))
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{
		Schema: cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "kind"}, {Name: "watch", Bool: true}, {Name: "watch-seconds", Default: "0"}}},
		Flags:  map[string]string{"kind": "android", "watch-seconds": "0"}, BoolFlags: map[string]bool{"watch": true},
	})
	if err := connect(ctx, core); err == nil || !strings.Contains(err.Error(), "watch-seconds must be a positive integer") {
		t.Fatalf("connect error = %v, want invalid watch window", err)
	}
}

func TestDeviceWatchUsesVersionedScenarioPath(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/devices/tv-1/events" {
			t.Fatalf("request = %s %s, want GET /api/v1/devices/tv-1/events", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"attribute\":\"volume\"}\n\n"))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	var stdout bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &stdout, Stderr: &stdout})
	if err := watchDevice(ctx, core, "tv-1"); err != nil {
		t.Fatalf("watchDevice: %v", err)
	}
	if !strings.Contains(stdout.String(), `{"attribute":"volume"}`) {
		t.Fatalf("watch output = %q, want event payload", stdout.String())
	}
}

func TestAgentStartSerializesBooleanFlags(t *testing.T) {
	t.Setenv("VROOLI_AI_CONSENT_GRANT", "fixture-consent-receipt")
	t.Setenv("VROOLI_AI_AUTH_TOKEN", "gateway-human-token")
	service := &agentStartConnectFixture{t: t}
	_, handler := agentsconnect.NewAgentServiceHandler(service)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	core.Config.Token = "device-control-api-token"
	var stdout bytes.Buffer
	var start cliapp.Command
	for _, candidate := range AgentGroup(core).Subcommands {
		if candidate.Name == "start" {
			start = candidate
			break
		}
	}
	if start.RunCtx == nil {
		t.Fatal("agent start command has no RunCtx handler")
	}
	ctx, err := cliapp.NewTestRunContextFromArgs(start.Args, []string{
		"--goal", "observe the TV", "--device", "tv-1", "--skill-available", "--dry-run", "--ai-source", "own-key", "--planning-mode", "decide_accurate_controller", "--max-iterations", "3", "--max-duration-ms", "12000", "--expect-selected", "TV apps", "--expect-foreground-package", "com.example.tv", "--json",
	}, core, &stdout, &stdout)
	if err != nil {
		t.Fatalf("parse context: %v", err)
	}
	if err := start.RunCtx(ctx); err != nil {
		t.Fatalf("agent start: %v", err)
	}
	if !service.called {
		t.Fatal("typed AgentService.StartAgent was not called")
	}
}

func TestAgentStartManifestMapsFriendlyDeviceFlagToProtoField(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatalf("read CLI manifest: %v", err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatalf("parse CLI manifest: %v", err)
	}
	for _, group := range manifest.Groups {
		if group.Name != "agent" {
			continue
		}
		for _, command := range group.Commands {
			if command.Name != "start" {
				continue
			}
			for _, flag := range command.Flags {
				if flag.Name == "device" {
					if flag.Bind == nil || flag.Bind.Field != "device_id" {
						t.Fatalf("agent start --device bind = %+v, want device_id", flag.Bind)
					}
					return
				}
			}
			t.Fatal("agent start manifest is missing the device flag")
		}
	}
	t.Fatal("CLI manifest is missing agent start")
}

type agentStartConnectFixture struct {
	t      *testing.T
	called bool
}

func (f *agentStartConnectFixture) StartAgent(_ context.Context, request *connectrpc.Request[agentsv1.StartAgentRequest]) (*connectrpc.Response[agentsv1.StartAgentResponse], error) {
	f.called = true
	if request.Msg.GetGoal() != "observe the TV" || request.Msg.GetDeviceId() != "tv-1" || !request.Msg.GetSkillAvailable() || !request.Msg.GetDryRun() || request.Msg.GetExpectSelected() != "TV apps" || request.Msg.GetExpectForegroundPackage() != "com.example.tv" || request.Msg.GetAiSource() != "own-key" || request.Msg.GetPlanningMode() != "decide_accurate_controller" || request.Msg.GetMaxIterations() != 3 || request.Msg.GetMaxDurationMs() != 12000 || request.Header().Get("Authorization") != "Bearer device-control-api-token" || request.Header().Get("X-Vrooli-AI-Caller-Authorization") != "Bearer gateway-human-token" || request.Header().Get("X-Vrooli-AI-Consent-Grant") != "fixture-consent-receipt" {
		f.t.Fatalf("request = %+v headers=%v, want separate scenario/Gateway credentials and bounded options", request.Msg, request.Header())
	}
	agent, err := structpb.NewStruct(map[string]any{"id": "agent-1", "state": "completed", "goal_verified": true})
	if err != nil {
		return nil, err
	}
	return connectrpc.NewResponse(&agentsv1.StartAgentResponse{Agent: agent}), nil
}

func TestReadPairingPINReadsOneLineWithoutWaitingForEOF(t *testing.T) {
	var prompt bytes.Buffer
	pin, err := readPairingPIN(strings.NewReader("123456\nadditional input"), &prompt)
	if err != nil {
		t.Fatalf("readPairingPIN: %v", err)
	}
	if pin != "123456" {
		t.Fatalf("pin = %q, want one six-character line", pin)
	}
	if !strings.Contains(prompt.String(), "six-character hexadecimal pairing code") {
		t.Fatalf("prompt = %q, want an operator prompt", prompt.String())
	}
}

func TestPairingCodeCannotBeProvidedInProcessArguments(t *testing.T) {
	for _, command := range Group(nil).Subcommands {
		if command.Name != "pair" {
			continue
		}
		if len(command.Args.Flags) != 1 || command.Args.Flags[0].Name != "pin-stdin" || !command.Args.Flags[0].Bool {
			t.Fatal("pairing must read the code after the prompt opens")
		}
		for _, input := range []string{"12", "nothex", "12345678"} {
			if code, err := readPairingPIN(strings.NewReader(input), io.Discard); err == nil || code != "" || strings.Contains(err.Error(), input) {
				t.Fatal("invalid pairing input must fail without returning the code")
			}
		}
		return
	}
	t.Fatal("missing pair command")
}

func TestPairInteractiveStartsHandshakeBeforeReadingPIN(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Fatalf("method = %s, want POST", r.Method)
		}
		switch r.URL.Path {
		case "/api/v1/devices/tv-1/pair/start":
			_, _ = w.Write([]byte(`{"pairing_id":"session-1"}`))
		case "/api/v1/devices/tv-1/pair/complete":
			var request struct {
				PairingID string `json:"pairing_id"`
				PIN       string `json:"pin"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Fatalf("decode completion: %v", err)
			}
			if request.PairingID != "session-1" || request.PIN != "835B64" {
				t.Fatalf("completion = %+v, want session and PIN", request)
			}
			_, _ = w.Write([]byte(`{"paired":true,"device_id":"tv-1","outcome":"paired","transport":"android-tv-remote","detail":"certificate stored"}`))
		default:
			t.Fatalf("path = %s", r.URL.Path)
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	var stdout bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(cliapp.ArgSchema{}, []string{"--json"}, core, &stdout, &stdout)
	if err != nil {
		t.Fatalf("parse context: %v", err)
	}
	var prompt bytes.Buffer
	if err := pairInteractive(ctx, core, "tv-1", strings.NewReader("835B64\n"), &prompt); err != nil {
		t.Fatalf("pairInteractive: %v", err)
	}
	if !strings.Contains(prompt.String(), "six-character hexadecimal pairing code") {
		t.Fatalf("prompt = %q, want operator prompt after handshake start", prompt.String())
	}
	if !strings.Contains(stdout.String(), "\"paired\": true") {
		t.Fatalf("output = %q, want pairing result", stdout.String())
	}
}

func TestCheckedPackageSettingCarriesExpectedValueAndConfirmation(t *testing.T) {
	var received map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/api/v1/devices/tv-1/apps" {
			t.Fatalf("unexpected route %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"result":{"outcome":"enabled_setting_verified"}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var app cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "app" {
			app = candidate
		}
	}
	if app.RunCtx == nil {
		t.Fatal("app command handler missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(app.Args, []string{"tv-1", "--operation", "package-enabled-set", "--package", "com.example.home", "--value", "disabled-user", "--expected-value", "default", "--lease", "test-lease", "--confirmed", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := app.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received["expected_value"] != "default" || received["value"] != "disabled-user" || received["confirmed"] != true {
		t.Fatalf("checked request lost its precondition or confirmation: %+v", received)
	}
}

func TestCaptureCarriesRequiredAudio(t *testing.T) {
	var received map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/devices/phone-1/capture" {
			t.Fatalf("unexpected route %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"disposition":"capability_gap"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var capture cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "capture" {
			capture = candidate
		}
	}
	if capture.RunCtx == nil {
		t.Fatal("capture command handler missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(capture.Args, []string{"phone-1", "--kind", "recording", "--require-audio", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := capture.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received["require_audio"] != true {
		t.Fatalf("request lost required audio: %+v", received)
	}
}

func TestInspectSystemCommandCarriesLeaseActorAndTransport(t *testing.T) {
	var received devicesv1.InspectSystemInventoryRequest
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/InspectSystemInventory") {
			t.Fatalf("unexpected Connect route %s", r.URL.Path)
		}
		requestBytes, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		if err := proto.Unmarshal(requestBytes, &received); err != nil {
			t.Fatal(err)
		}
		responseBytes, err := proto.Marshal(&devicesv1.InspectSystemInventoryResponse{DeviceId: "phone-1", CpuLogicalCores: 8, InstalledPackages: []string{"com.example.app"}})
		if err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/proto")
		_, _ = w.Write(responseBytes)
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var inspect cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "inspect-system" {
			inspect = candidate
		}
	}
	if inspect.RunCtx == nil {
		t.Fatal("inspect-system command handler missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(inspect.Args, []string{"phone-1", "--lease", "lease-token", "--actor", "operator", "--transport", "wireless", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := inspect.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received.DeviceId != "phone-1" || received.LeaseToken != "lease-token" || received.Actor != "operator" || received.Transport != "wireless" {
		t.Fatalf("inspection request lost lease scope: %+v", &received)
	}
	if !strings.Contains(out.String(), "installed_packages") {
		t.Fatalf("inventory output = %q, want parsed inventory fields", out.String())
	}
}

func TestDeviceObserveDefaultsToFullFrame(t *testing.T) {
	var received struct {
		Flow struct {
			Redact bool `json:"redact_sensitive_content"`
		} `json:"flow"`
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/flows/run" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"disposition":"passed"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var observe cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "observe" {
			observe = candidate
		}
	}
	if observe.RunCtx == nil {
		t.Fatal("observe command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(observe.Args, []string{"tv-1", "--actor", "test", "--lease", "test-lease", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := observe.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received.Flow.Redact {
		t.Fatal("observe should preserve the full frame by default")
	}
}

func TestFlowRunSendsOneShotConfirmationOutsideTheFlow(t *testing.T) {
	var received struct {
		Confirmed bool `json:"confirmed"`
		Flow      struct {
			Steps []struct {
				Kind string `json:"kind"`
			} `json:"steps"`
		} `json:"flow"`
	}
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/flows/run" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(`{"disposition":"passed"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	flowPath := filepath.Join(t.TempDir(), "install.json")
	if err := os.WriteFile(flowPath, []byte(`{"steps":[{"id":"install","kind":"install-artifact"}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var run cliapp.Command
	for _, group := range FlowGroup(core).Subcommands {
		if group.Name == "run" {
			run = group
		}
	}
	if run.RunCtx == nil {
		t.Fatal("flow run command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, []string{"--file", flowPath, "--device", "phone", "--confirmed", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if !received.Confirmed || len(received.Flow.Steps) != 1 || received.Flow.Steps[0].Kind != "install-artifact" {
		t.Fatalf("artifact confirmation must be per-run, not stored in the flow: %+v", received)
	}
}

func TestFlowRetainSendsExplicitExpiryAndShowsDeadline(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1/flows/run1/retained" {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Acknowledge bool   `json:"acknowledge_sensitive"`
			ExpiresAt   string `json:"expires_at"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if !body.Acknowledge || body.ExpiresAt != "2099-01-01T00:00:00Z" {
			t.Fatalf("unexpected request %+v", body)
		}
		_, _ = w.Write([]byte(`{"run_id":"run1","retained":true,"expires_at":"2099-01-01T00:00:00Z"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var cmd cliapp.Command
	for _, candidate := range FlowGroup(core).Subcommands {
		if candidate.Name == "retain" {
			cmd = candidate
			break
		}
	}
	if cmd.RunCtx == nil {
		t.Fatal("missing retain command")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, []string{"run1", "--confirm-sensitive", "--expires-at", "2099-01-01T00:00:00Z", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "2099-01-01T00:00:00Z") {
		t.Fatalf("deadline missing from output: %s", out.String())
	}
}

func TestPairInteractiveCancelsWhenInputEnds(t *testing.T) {
	var cancelled atomic.Bool
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/devices/tv-1/pair/start":
			_, _ = w.Write([]byte(`{"pairing_id":"attempt-1"}`))
		case "/api/v1/devices/tv-1/pair/cancel":
			var req map[string]string
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req) != 1 || req["pairing_id"] != "attempt-1" {
				t.Errorf("wrong cancellation body")
				return
			}
			cancelled.Store(true)
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	app, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := cliapp.NewTestRunContextFromArgs(cliapp.ArgSchema{}, nil, app, io.Discard, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if err = pairInteractive(cmd, app, "tv-1", strings.NewReader(""), io.Discard); err == nil || !cancelled.Load() {
		t.Fatalf("EOF did not cancel pairing, err=%v", err)
	}
}

func TestDeviceDiscoveryRequiresAnExplicitScopedPost(t *testing.T) {
	for _, tc := range []struct {
		scope, deviceID string
		args            []string
	}{
		{"nearby", "", nil}, {"android", "", []string{"--scope", "android"}}, {"google-tv", "google-cast:chosen", []string{"--scope", "google-tv", "--device-id", "google-cast:chosen"}},
	} {
		t.Run(tc.scope, func(t *testing.T) {
			var seen atomic.Int32
			server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/devices/discover" || r.URL.RawQuery != "" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				var request struct {
					Scope    string   `json:"scope"`
					DeviceID string   `json:"device_id"`
					Timeout  int      `json:"timeout_seconds"`
					Services []string `json:"services"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Scope != tc.scope || request.DeviceID != tc.deviceID || request.Timeout != 10 || len(request.Services) != 0 {
					t.Errorf("unexpected scope request %#v (%v)", request, err)
				}
				seen.Add(1)
				_, _ = io.WriteString(w, `{"services":[]}`)
			}))
			core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
			if err != nil {
				t.Fatal(err)
			}
			for _, cmd := range Group(core).Subcommands {
				if cmd.Name != "discover" {
					continue
				}
				var stdout bytes.Buffer
				ctx, err := cliapp.NewTestRunContextFromArgs(cmd.Args, append(tc.args, "--json"), core, &stdout, &stdout)
				if err != nil {
					t.Fatal(err)
				}
				if err = cmd.RunCtx(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if seen.Load() != 1 {
				t.Fatalf("requested %d scans", seen.Load())
			}
		})
	}
}
