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

func TestDeviceFollowUsesModalityQuery(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/v1/devices/tv-1/stream" {
			t.Fatalf("request = %s %s, want GET /api/v1/devices/tv-1/stream", r.Method, r.URL.Path)
		}
		if got := r.URL.Query()["modality"]; len(got) != 3 || got[0] != "state" || got[1] != "semantics" || got[2] != "logs" {
			t.Fatalf("modality query = %v, want state, semantics and logs", got)
		}
		if r.URL.Query().Get("interval_ms") != "500" {
			t.Fatalf("interval_ms = %q, want 500", r.URL.Query().Get("interval_ms"))
		}
		if r.URL.Query().Get("package") != "com.example.app" {
			t.Fatalf("package query = %q, want com.example.app", r.URL.Query().Get("package"))
		}
		if r.URL.Query().Get("cdp") != "ws://127.0.0.1:9222/devtools/page/1" {
			t.Fatalf("cdp query = %q, want the loopback endpoint", r.URL.Query().Get("cdp"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"modality\":\"semantics\",\"kind\":\"snapshot\"}\n\n"))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{
		Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true,
	})
	if err != nil {
		t.Fatalf("NewStandardScenarioApp: %v", err)
	}
	var stdout bytes.Buffer
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core, Stdout: &stdout, Stderr: &stdout})
	if err := followObservations(ctx, core, "tv-1", []string{"state", "semantics", "logs"}, "500", "com.example.app", "ws://127.0.0.1:9222/devtools/page/1"); err != nil {
		t.Fatalf("followObservations: %v", err)
	}
	if !strings.Contains(stdout.String(), `"modality":"semantics"`) {
		t.Fatalf("follow output = %q, want event payload", stdout.String())
	}
}

func TestDeviceFollowRejectsInvalidInterval(t *testing.T) {
	core := testutil.NewTestApp(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("data: {}\n\n"))
	}))
	ctx := cliapp.NewTestRunContext(cliapp.TestRunContextOptions{Core: core})
	if err := followObservations(ctx, core, "tv-1", nil, "10", "", ""); err == nil || !strings.Contains(err.Error(), "interval-ms must be between") {
		t.Fatalf("follow error = %v, want invalid interval", err)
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
		"--goal", "observe the TV", "--device", "tv-1", "--skill-available", "--dry-run", "--ai-source", "own-key", "--planning-mode", "decide_accurate_controller", "--max-iterations", "3", "--max-duration-ms", "12000", "--expect-selected", "TV apps", "--expect-text", "Status: ready", "--expect-foreground-package", "com.example.tv", "--json",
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

// The program-runtime binding validates required manifest arguments by their
// manifest names, so a friendly positional must bind to the proto field it
// populates. Without the bind, `device-control.capabilities` and
// `device-control.run-goal` fail with `missing required field "id"` before any
// RPC is issued.
func TestDeviceGoalManifestMapsDevicePositionalToProtoField(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "manifest.json"))
	if err != nil {
		t.Fatalf("read CLI manifest: %v", err)
	}
	manifest, err := cliapp.ParseManifest(raw)
	if err != nil {
		t.Fatalf("parse CLI manifest: %v", err)
	}
	want := map[string]bool{"surface": false, "plan": false, "run": false}
	for _, group := range manifest.Groups {
		if group.Name != "device" {
			continue
		}
		for _, command := range group.Commands {
			if _, ok := want[command.Name]; !ok {
				continue
			}
			for _, positional := range command.Positionals {
				if positional.Name != "id" {
					continue
				}
				if positional.Bind == nil || positional.Bind.Field != "device" {
					t.Fatalf("device %s positional bind = %+v, want device", command.Name, positional.Bind)
				}
				want[command.Name] = true
			}
		}
	}
	for name, found := range want {
		if !found {
			t.Fatalf("device %s is missing its device positional binding", name)
		}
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
	if request.Msg.GetGoal() != "observe the TV" || request.Msg.GetDeviceId() != "tv-1" || !request.Msg.GetSkillAvailable() || !request.Msg.GetDryRun() || request.Msg.GetExpectSelected() != "TV apps" || request.Msg.GetExpectText() != "Status: ready" || request.Msg.GetExpectForegroundPackage() != "com.example.tv" || request.Msg.GetAiSource() != "own-key" || request.Msg.GetPlanningMode() != "decide_accurate_controller" || request.Msg.GetMaxIterations() != 3 || request.Msg.GetMaxDurationMs() != 12000 || request.Header().Get("Authorization") != "Bearer device-control-api-token" || request.Header().Get("X-Vrooli-AI-Caller-Authorization") != "Bearer gateway-human-token" || request.Header().Get("X-Vrooli-AI-Consent-Grant") != "fixture-consent-receipt" {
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

// TestDeviceTapBuildsCoordinateFreeSemanticFlow proves the one-call tap verb
// reaches the flow owner with a single semantic-target step and no coordinate
// or caller-supplied lease, so the owner acquires and releases its own lease.
func TestDeviceTapBuildsCoordinateFreeSemanticFlow(t *testing.T) {
	var received struct {
		DeviceID   string `json:"device_id"`
		Actor      string `json:"actor"`
		LeaseToken string `json:"lease_token"`
		Flow       struct {
			Transport string `json:"transport"`
			Steps     []struct {
				Kind   string `json:"kind"`
				Target string `json:"target"`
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
	var tap cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "tap" {
			tap = candidate
		}
	}
	if tap.RunCtx == nil {
		t.Fatal("tap command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(tap.Args, []string{"phone-1", "--text", "Sign in", "--actor", "agent", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := tap.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if received.DeviceID != "phone-1" || received.Actor != "agent" {
		t.Fatalf("tap request lost scope: %+v", &received)
	}
	if received.LeaseToken != "" {
		t.Fatalf("tap should let the owner acquire an implicit lease, got %q", received.LeaseToken)
	}
	if len(received.Flow.Steps) != 1 || received.Flow.Steps[0].Kind != "semantic-target" || received.Flow.Steps[0].Target != "Sign in" {
		t.Fatalf("tap flow = %+v, want one semantic-target step bound to the selector", received.Flow)
	}
}

// TestDeviceTapRequiresExactlyOneSelector proves an ambiguous tap fails before
// any device request, so a caller cannot silently tap the wrong control.
func TestDeviceTapRequiresExactlyOneSelector(t *testing.T) {
	hit := false
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hit = true
		_, _ = w.Write([]byte(`{"disposition":"passed"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var tap cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "tap" {
			tap = candidate
		}
	}
	if tap.RunCtx == nil {
		t.Fatal("tap command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(tap.Args, []string{"phone-1", "--text", "Sign in", "--resource-id", "com.example:id/sign_in", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := tap.RunCtx(ctx); err == nil || !strings.Contains(err.Error(), "exactly one") {
		t.Fatalf("two selectors should fail before any request, got %v", err)
	}
	if hit {
		t.Fatal("tap sent a request despite an ambiguous selector")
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

// TestDeviceObservationsReadsThePerDeviceSurface proves the device observations
// verb reads the projected catalog for one exact device and never scans or
// leases: it is a single read of the retained declaration.
func TestDeviceObservationsReadsThePerDeviceSurface(t *testing.T) {
	var path string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		if r.Method != http.MethodGet {
			t.Fatalf("unexpected method %s", r.Method)
		}
		_, _ = w.Write([]byte(`{"device_id":"phone-1","transports":[{"transport":"usb","observations":[{"modality":"screenshot","available":true}]}]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var observations cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "observations" {
			observations = candidate
		}
	}
	if observations.RunCtx == nil {
		t.Fatal("device observations command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(observations.Args, []string{"phone-1", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := observations.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/devices/phone-1/observations" {
		t.Fatalf("device observations path = %q", path)
	}
	if !strings.Contains(out.String(), "screenshot") {
		t.Fatalf("device observations output = %q, want the projected modalities", out.String())
	}
}

// TestStrategyObservationsReadsTheCatalog proves the strategy observations verb
// reads the modality catalog endpoint.
func TestStrategyObservationsReadsTheCatalog(t *testing.T) {
	var path string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"observations":[{"modality":"semantics","requirement":"semantic-tree"}],"modalities":["semantics"]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var observations cliapp.Command
	for _, candidate := range StrategyGroup(core).Subcommands {
		if candidate.Name == "observations" {
			observations = candidate
		}
	}
	if observations.RunCtx == nil {
		t.Fatal("strategy observations command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(observations.Args, []string{"--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := observations.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/observations" {
		t.Fatalf("strategy observations path = %q", path)
	}
	if !strings.Contains(out.String(), "semantics") {
		t.Fatalf("strategy observations output = %q, want the modality catalog", out.String())
	}
}

// TestDeviceSurfaceReadsTheUnifiedSurface proves the surface verb reads one
// device's composed capability and observation surface, and that --state asks
// the read to include a live state probe.
func TestDeviceSurfaceReadsTheUnifiedSurface(t *testing.T) {
	var path, query string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"device":{"id":"phone-1"},"transports":[{"transport":"usb","executable_steps":["observe"]}]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var surface cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "surface" {
			surface = candidate
		}
	}
	if surface.RunCtx == nil {
		t.Fatal("device surface command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(surface.Args, []string{"phone-1", "--state", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := surface.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/devices/phone-1/surface" {
		t.Fatalf("surface path = %q", path)
	}
	if query != "state=1" {
		t.Fatalf("surface query = %q, want state=1", query)
	}
	if !strings.Contains(out.String(), "executable_steps") {
		t.Fatalf("surface output = %q, want the composed surface", out.String())
	}
}

// TestDeviceApplicationsReadsTheInventory proves the applications verb reads the
// installed-app inventory endpoint.
func TestDeviceApplicationsReadsTheInventory(t *testing.T) {
	var path string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"device_id":"phone-1","foreground_package":"com.example.app","apps":[{"package":"com.example.app"}]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var applications cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "applications" {
			applications = candidate
		}
	}
	if applications.RunCtx == nil {
		t.Fatal("device applications command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(applications.Args, []string{"phone-1", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := applications.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/devices/phone-1/applications" {
		t.Fatalf("applications path = %q", path)
	}
	if !strings.Contains(out.String(), "com.example.app") {
		t.Fatalf("applications output = %q, want the inventory", out.String())
	}
}

// TestDeviceAppDataVerbsForwardPackagePathAndBounds proves the Android app-data
// verbs target the package-scoped endpoints with typed query parameters.
func TestDeviceAppDataVerbsForwardPackagePathAndBounds(t *testing.T) {
	var path, query string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, query = r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"package":"com.example.app","entries":[]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	commands := map[string]cliapp.Command{}
	for _, candidate := range Group(core).Subcommands {
		commands[candidate.Name] = candidate
	}
	for name, args := range map[string][]string{
		"app-data":      {"phone-1", "--package", "com.example.app", "--path", "shared_prefs", "--limit", "7", "--json"},
		"app-data-file": {"phone-1", "--package", "com.example.app", "--path", "files/a.json", "--max-bytes", "64", "--json"},
	} {
		command := commands[name]
		if command.RunCtx == nil {
			t.Fatalf("%s command missing", name)
		}
		var out bytes.Buffer
		ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, args, core, &out, &out)
		if err != nil {
			t.Fatal(err)
		}
		if err := command.RunCtx(ctx); err != nil {
			t.Fatal(err)
		}
		if name == "app-data" {
			if path != "/api/v1/devices/phone-1/applications/com.example.app/data" || query != "limit=7&path=shared_prefs" {
				t.Fatalf("app-data request = %s?%s", path, query)
			}
		} else if path != "/api/v1/devices/phone-1/applications/com.example.app/data/file" || query != "max_bytes=64&path=files%2Fa.json" {
			t.Fatalf("app-data-file request = %s?%s", path, query)
		}
	}
}

// TestStrategyStorageCatalogReadsTheLiveReloadEndpoint proves the catalog verb
// reaches the queryable storage catalog endpoint.
func TestStrategyStorageCatalogReadsTheLiveReloadEndpoint(t *testing.T) {
	var path string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"source":"embedded","generation":1,"catalog":{"version":1,"applications":[]}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var command cliapp.Command
	for _, candidate := range StrategyGroup(core).Subcommands {
		if candidate.Name == "storage-catalog" {
			command = candidate
		}
	}
	if command.RunCtx == nil {
		t.Fatal("strategy storage-catalog command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/app-storage/catalog" {
		t.Fatalf("storage-catalog path = %q", path)
	}
	if !strings.Contains(out.String(), "embedded") {
		t.Fatalf("storage-catalog output = %q", out.String())
	}
}

// TestDeviceAppDataQueryPostsBoundedSQLRequest proves the SQL query verb targets
// the package-scoped query endpoint with a typed JSON body.
func TestDeviceAppDataQueryPostsBoundedSQLRequest(t *testing.T) {
	var method, path string
	var body map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"package":"com.example.app","columns":["name"],"rows":[["alpha"]]}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var command cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "app-data-query" {
			command = candidate
		}
	}
	if command.RunCtx == nil {
		t.Fatal("device app-data-query command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"phone-1", "--package", "com.example.app", "--path", "databases/app.db", "--query", "SELECT name FROM items", "--max-rows", "5", "--max-bytes", "1024", "--max-snapshot-bytes", "67108864", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/api/v1/devices/phone-1/applications/com.example.app/data/query" {
		t.Fatalf("app-data-query request = %s %s", method, path)
	}
	if body["path"] != "databases/app.db" || body["query"] != "SELECT name FROM items" || body["max_rows"] != float64(5) || body["max_bytes"] != float64(1024) || body["max_snapshot_bytes"] != float64(67108864) {
		t.Fatalf("app-data-query body = %#v", body)
	}
}

// TestDeviceAppDataExportRequestsResumableChunk proves the export verb passes
// path, offset and chunk bound on the package-scoped export endpoint.
func TestDeviceAppDataExportRequestsResumableChunk(t *testing.T) {
	var method, path, rawQuery string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path, rawQuery = r.Method, r.URL.Path, r.URL.RawQuery
		_, _ = w.Write([]byte(`{"package":"com.example.app","offset":34359738368,"next_offset":34359740416,"eof":true,"sha256":"abc"}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var command cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "app-data-export" {
			command = candidate
		}
	}
	if command.RunCtx == nil {
		t.Fatal("device app-data-export command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"phone-1", "--package", "com.example.app", "--path", "files/large.bin", "--offset", "34359738368", "--max-bytes", "2048", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodGet || path != "/api/v1/devices/phone-1/applications/com.example.app/data/export" {
		t.Fatalf("app-data-export request = %s %s", method, path)
	}
	if !strings.Contains(rawQuery, "path=files%2Flarge.bin") || !strings.Contains(rawQuery, "offset=34359738368") || !strings.Contains(rawQuery, "max_bytes=2048") {
		t.Fatalf("app-data-export query = %q", rawQuery)
	}
}

// TestDeviceAppDataWritePostsConfirmedLeaseOwnedRequest proves the write verb
// targets the package-scoped endpoint with confirmation, lease and bounds.
func TestDeviceAppDataWritePostsConfirmedLeaseOwnedRequest(t *testing.T) {
	var method, path string
	var body map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"command_id":"cmd","result":{"rows_affected":1,"verified":true}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var command cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "app-data-write" {
			command = candidate
		}
	}
	if command.RunCtx == nil {
		t.Fatal("device app-data-write command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"phone-1", "--package", "com.example.app", "--path", "databases/app.db", "--statement", "DELETE FROM items WHERE id = 1", "--lease", "lease-token", "--actor", "operator", "--confirmed", "--expect-changes", "1", "--max-snapshot-bytes", "67108864", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || path != "/api/v1/devices/phone-1/applications/com.example.app/data/write" {
		t.Fatalf("app-data-write request = %s %s", method, path)
	}
	if body["confirmed"] != true || body["lease_token"] != "lease-token" || body["actor"] != "operator" || body["expected_changes"] != float64(1) || body["max_snapshot_bytes"] != float64(67108864) || body["statement"] != "DELETE FROM items WHERE id = 1" {
		t.Fatalf("app-data-write body = %#v", body)
	}
}

func TestDeviceAppDataWriteRepeatedStatementBuildsAtomicMigration(t *testing.T) {
	var body map[string]any
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"command_id":"cmd","result":{"rows_affected":1,"verified":true}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var command cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "app-data-write" {
			command = candidate
		}
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"phone-1", "--package", "com.example.app", "--path", "databases/app.db", "--statement", "CREATE TABLE audit (id INTEGER PRIMARY KEY)", "--statement", "INSERT INTO audit (id) VALUES (1)", "--lease", "lease-token", "--confirmed", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if _, exists := body["statement"]; exists {
		t.Fatalf("migration body included single statement: %#v", body)
	}
	statements, ok := body["statements"].([]any)
	if !ok || len(statements) != 2 || statements[0] != "CREATE TABLE audit (id INTEGER PRIMARY KEY)" || statements[1] != "INSERT INTO audit (id) VALUES (1)" {
		t.Fatalf("migration body = %#v", body)
	}

	badCtx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"phone-1", "--package", "com.example.app", "--path", "databases/app.db", "--statement", "DELETE FROM a", "--statement", "DELETE FROM b", "--lease", "lease-token", "--confirmed", "--expect-changes", "1", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(badCtx); err == nil || !strings.Contains(err.Error(), "--expect-changes applies only to a single --statement") {
		t.Fatalf("migration expectation error = %v", err)
	}
}

func TestDeviceAppDataWriteStreamPrintsProgressAndFailsOnErrorEvent(t *testing.T) {
	var path string
	var accept string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		accept = r.Header.Get("Accept")
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"event\":\"progress\",\"stage\":\"snapshot\",\"bytes_done\":4096,\"bytes_total\":8192}\n\n"))
		if strings.Contains(r.URL.Path, "/write/stream") {
			_, _ = w.Write([]byte("data: {\"event\":\"result\",\"status\":200,\"response\":{\"result\":{\"rows_affected\":1}}}\n\n"))
		}
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var command cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "app-data-write" {
			command = candidate
		}
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(command.Args, []string{"phone-1", "--package", "com.example.app", "--path", "databases/app.db", "--statement", "DELETE FROM items WHERE id = 1", "--lease", "lease-token", "--confirmed", "--stream", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := command.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/devices/phone-1/applications/com.example.app/data/write/stream" || accept != "text/event-stream" {
		t.Fatalf("stream request = %s accept=%q", path, accept)
	}
	if !strings.Contains(out.String(), `"event":"progress"`) || !strings.Contains(out.String(), `"event":"result"`) {
		t.Fatalf("stream output = %q", out.String())
	}

	errorServer := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("data: {\"event\":\"error\",\"code\":\"app_data_snapshot_too_large\",\"message\":\"too large\"}\n\n"))
	}))
	errorCore, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: errorServer.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var errorCommand cliapp.Command
	for _, candidate := range Group(errorCore).Subcommands {
		if candidate.Name == "app-data-write" {
			errorCommand = candidate
		}
	}
	var errorOut bytes.Buffer
	errorCtx, err := cliapp.NewTestRunContextFromArgs(errorCommand.Args, []string{"phone-1", "--package", "com.example.app", "--path", "databases/app.db", "--statement", "DELETE FROM items WHERE id = 1", "--lease", "lease-token", "--confirmed", "--stream"}, errorCore, &errorOut, &errorOut)
	if err != nil {
		t.Fatal(err)
	}
	if err := errorCommand.RunCtx(errorCtx); err == nil || !strings.Contains(err.Error(), "app_data_snapshot_too_large") {
		t.Fatalf("stream error = %v", err)
	}
	if !strings.Contains(errorOut.String(), `"event":"error"`) {
		t.Fatalf("stream error output = %q", errorOut.String())
	}
}

// TestDevicePlanSendsGoalQuery proves the plan verb forwards the goal as a query
// parameter to the planning endpoint.
func TestDevicePlanSendsGoalQuery(t *testing.T) {
	var path, goal string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, goal = r.URL.Path, r.URL.Query().Get("goal")
		_, _ = w.Write([]byte(`{"deterministic":true,"route":{"step_kind":"launch"}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var plan cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "plan" {
			plan = candidate
		}
	}
	if plan.RunCtx == nil {
		t.Fatal("device plan command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(plan.Args, []string{"phone-1", "--goal", "open package:com.x", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := plan.RunCtx(ctx); err != nil {
		t.Fatal(err)
	}
	if path != "/api/v1/devices/phone-1/plan" {
		t.Fatalf("plan path = %q", path)
	}
	if goal != "open package:com.x" {
		t.Fatalf("plan goal = %q, want the forwarded goal", goal)
	}
	if !strings.Contains(out.String(), "launch") {
		t.Fatalf("plan output = %q, want the route", out.String())
	}
}

// TestDeviceRunPostsGoalAndExecutesRoute proves the run verb POSTs its goal and
// dry-run intent to the run endpoint and reports a performed route.
func TestDeviceRunPostsGoalAndExecutesRoute(t *testing.T) {
	var method, path, raw string
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		body, _ := io.ReadAll(r.Body)
		raw = string(body)
		_, _ = w.Write([]byte(`{"executed":true,"plan":{"deterministic":true,"route":{"step_kind":"key"}},"run":{"disposition":"passed"}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var run cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "run" {
			run = candidate
		}
	}
	if run.RunCtx == nil {
		t.Fatal("device run command missing")
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, []string{"phone-1", "--goal", "press down", "--dry-run", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.RunCtx(ctx); err != nil {
		t.Fatalf("run verb failed: %v", err)
	}
	if method != http.MethodPost {
		t.Fatalf("run method = %q, want POST", method)
	}
	if path != "/api/v1/devices/phone-1/run" {
		t.Fatalf("run path = %q", path)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("run body is not JSON: %v (%q)", err, raw)
	}
	if body["goal"] != "press down" {
		t.Fatalf("run body goal = %v, want the forwarded goal", body["goal"])
	}
	if body["dry_run"] != true {
		t.Fatalf("run body dry_run = %v, want true", body["dry_run"])
	}
	if !strings.Contains(out.String(), "executed") {
		t.Fatalf("run output = %q, want the result", out.String())
	}
}

// TestDeviceRunFailsWhenNoRouteMatched proves a non-deterministic goal exits
// non-zero so a caller learns the task did not run and must spend inference.
func TestDeviceRunFailsWhenNoRouteMatched(t *testing.T) {
	server := testutil.NewAPIServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"executed":false,"reason":"no deterministic route without semantics observation; bounded inference is required to satisfy this goal","plan":{"deterministic":false,"needs_observation":["semantics"]}}`))
	}))
	core, err := cliapp.NewStandardScenarioApp(cliapp.StandardScenarioOptions{Name: "device-control-test", Version: "test", DefaultAPIBase: server.URL, AllowAnonymous: true})
	if err != nil {
		t.Fatal(err)
	}
	var run cliapp.Command
	for _, candidate := range Group(core).Subcommands {
		if candidate.Name == "run" {
			run = candidate
		}
	}
	var out bytes.Buffer
	ctx, err := cliapp.NewTestRunContextFromArgs(run.Args, []string{"phone-1", "--goal", "open Settings", "--json"}, core, &out, &out)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.RunCtx(ctx); err == nil {
		t.Fatal("run verb must fail when no deterministic route matched")
	} else if !strings.Contains(err.Error(), "not executed") {
		t.Fatalf("run error = %v, want an explicit not-executed reason", err)
	}
}
