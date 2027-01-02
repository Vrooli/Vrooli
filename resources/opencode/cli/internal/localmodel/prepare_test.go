package localmodel

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/resources/opencode/cli/internal/configcli"
)

type call struct {
	name string
	args []string
}

type fakeRunner struct {
	calls       []call
	role        string
	model       string
	failCall    string
	failPrefix  string
	failRelease bool
	cancelOn    string
	cancel      context.CancelFunc
	reservation string
	confirmed   string
	doctor      string
	chat        string
	tools       string
	progress    string
	installed   []string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args []string, progress io.Writer) ([]byte, error) {
	role, model := f.role, f.model
	if role == "" {
		role = "chat.uncensored"
	}
	if model == "" {
		model = "huihui_ai/granite4.1-abliterated:8b"
	}
	current := name + " " + strings.Join(args, " ")
	f.calls = append(f.calls, call{name: name, args: append([]string(nil), args...)})
	if f.cancelOn != "" && strings.HasPrefix(current, f.cancelOn) && f.cancel != nil {
		f.cancel()
		return nil, ctx.Err()
	}
	if f.failRelease && name == "resource-ollama" && len(args) > 1 && args[0] == "capacity" && args[1] == "release-model-reservation" {
		return nil, errors.New("fixture release failure")
	}
	if progress != nil {
		_, _ = io.WriteString(progress, "pull progress\n")
		f.progress += "pull progress\n"
	}
	if current == f.failCall {
		return nil, errors.New("fixture failure")
	}
	if f.failPrefix != "" && strings.HasPrefix(current, f.failPrefix) {
		return nil, errors.New("fixture failure: " + f.failPrefix)
	}
	switch {
	case name == "resource-ollama" && len(args) >= 3 && reflect.DeepEqual(args[:3], []string{"policy", "resolve", "--role"}):
		return []byte(fmt.Sprintf(`{"model":%q}`, model)), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "capacity" && args[1] == "reserve-model":
		if f.reservation != "" {
			return []byte(f.reservation), nil
		}
		return []byte(fmt.Sprintf(`{"id":"reservation-1","role":%q,"model":%q,"requested_bytes":11918534246,"expires_at":"2099-01-01T00:00:00Z"}`, role, model)), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "capacity" && args[1] == "confirm-model-reservation":
		if f.confirmed != "" {
			return []byte(f.confirmed), nil
		}
		return []byte(fmt.Sprintf(`{"id":"reservation-1","claim_id":"claim-1","role":%q,"model":%q,"requested_bytes":11918534246,"capacity_bytes":12884901888,"admission_bytes":11918534246,"expires_at":"2099-01-01T00:00:00Z"}`, role, model)), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "capacity" && args[1] == "release-model-reservation":
		return []byte(`{"released":true}`), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "models" && args[1] == "list":
		installed := f.installed
		if len(installed) == 0 {
			installed = []string{model, "other:1b"}
		}
		body, err := json.Marshal(map[string]any{"models": installed})
		if err != nil {
			return nil, err
		}
		return body, nil
	case name == "resource-ollama" && len(args) > 2 && args[0] == "policy" && args[1] == "models" && args[2] == "--require-local-inference":
		return []byte(fmt.Sprintf(`{"models":[{"model":%q,"rights_decision":{"status":"allowed","use":"local_inference"}}]}`, model)), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "models" && args[1] == "doctor":
		if f.doctor != "" {
			return []byte(f.doctor), nil
		}
		return []byte(fmt.Sprintf(`{"pass":true,"models":[{"role":%q,"model":%q,"pass":true,"installed":true,"live_capabilities":["completion","tools"]}]}`, role, model)), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "models" && args[1] == "probe-tools":
		if f.tools != "" {
			return []byte(f.tools), nil
		}
		return []byte(fmt.Sprintf(`{"model":%q,"supports_tools":true,"supports_multi_turn_tools":true,"followup_token":"local-model-tool-ready","tool_calls":["write_file"],"tool_arguments":"{\"path\":\"hello.txt\",\"content\":\"hi\"}"}`, model)), nil
	case name == "resource-ollama" && len(args) > 1 && args[0] == "gateway" && args[1] == "chat":
		if f.chat != "" {
			return []byte(f.chat), nil
		}
		return []byte(`{"response":"Hello!","eval_count":2}`), nil
	default:
		return []byte("{}"), nil
	}
}

func TestPrepareCancellationAttemptsDetachedReservationCleanup(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	runner := &fakeRunner{cancelOn: "vrooli resource start ollama", cancel: cancel}
	_, err := Prepare(ctx, "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { t.Fatal("cancelled preparation selected a model"); return nil },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Prepare error = %v, want context cancellation", err)
	}
	for _, c := range runner.calls {
		if len(c.args) > 1 && c.args[0] == "capacity" && c.args[1] == "release-model-reservation" {
			return
		}
	}
	t.Fatalf("reservation cleanup was not attempted after cancellation: %+v", runner.calls)
}

func TestSelectJSONReceiptIncludesReservationCleanupFailure(t *testing.T) {
	runner := &fakeRunner{
		failCall:    "vrooli resource start ollama",
		failRelease: true,
	}
	var stdout, stderr strings.Builder
	h := &Handlers{Hooks: Hooks{Runner: runner}, Stdout: &stdout, Stderr: &stderr}
	err := h.Select([]string{"--role", "chat.uncensored", "--timeout-seconds", "60", "--json"})
	if err == nil || !strings.Contains(err.Error(), "fixture release failure") {
		t.Fatalf("Select error = %v, want joined cleanup failure", err)
	}
	var receipt Receipt
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &receipt); err != nil {
		t.Fatalf("decode JSON receipt %q: %v", stdout.String(), err)
	}
	if receipt.Status != "failed" || !strings.Contains(receipt.Error, "fixture release failure") {
		t.Fatalf("receipt = %+v, want cleanup failure", receipt)
	}
}

func TestSelectInstalledProjectsAnInstalledAuthorizedModelWithoutProvisioning(t *testing.T) {
	runner := &fakeRunner{}
	var selected string
	var stdout strings.Builder
	h := &Handlers{Hooks: Hooks{
		Runner: runner,
		CommitSelection: func(_ context.Context, model string) error {
			selected = model
			return nil
		},
	}, Stdout: &stdout, Stderr: &stdout}
	err := h.Select([]string{"--model", "huihui_ai/granite4.1-abliterated:8b", "--json"})
	if err != nil {
		t.Fatalf("Select --model error = %v", err)
	}
	if selected != "huihui_ai/granite4.1-abliterated:8b" {
		t.Fatalf("selected model = %q", selected)
	}
	var receipt Receipt
	if err := json.Unmarshal([]byte(strings.TrimSpace(stdout.String())), &receipt); err != nil {
		t.Fatalf("decode receipt %q: %v", stdout.String(), err)
	}
	if receipt.Status != "ready" || receipt.SelectedModel != "ollama/huihui_ai/granite4.1-abliterated:8b" {
		t.Fatalf("receipt = %+v", receipt)
	}
	for _, c := range runner.calls {
		if len(c.args) > 1 && c.args[0] == "capacity" {
			t.Fatalf("--model must not reserve capacity: %+v", runner.calls)
		}
	}
}

func TestSelectInstalledRefusesAModelThatIsNotInstalled(t *testing.T) {
	runner := &fakeRunner{installed: []string{"other:1b"}}
	var stdout strings.Builder
	h := &Handlers{Hooks: Hooks{Runner: runner, CommitSelection: func(context.Context, string) error {
		t.Fatal("an uninstalled model must not be selected")
		return nil
	}}, Stdout: &stdout, Stderr: &stdout}
	err := h.Select([]string{"--model", "atlas:1b", "--json"})
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Fatalf("Select --model error = %v, want an installed-check refusal", err)
	}
}
func TestPrepareReportsValidationErrorsWithoutExternalEffects(t *testing.T) {
	runner := &fakeRunner{}
	receipt, err := Prepare(context.Background(), "", Hooks{Runner: runner})
	if err == nil || receipt.Status != "failed" || receipt.Stage != "validate" || receipt.Error == "" || len(runner.calls) != 0 {
		t.Fatalf("receipt=%+v err=%v calls=%+v", receipt, err, runner.calls)
	}
}

func TestReservationLeaseOutlivesTheConfiguredOperationDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Hour)
	defer cancel()
	lease := time.Duration(reservationTTLSeconds(ctx)) * time.Second
	remaining, _ := ctx.Deadline()
	if lease <= time.Until(remaining) {
		t.Fatalf("reservation lease %s does not outlive operation deadline %s", lease, time.Until(remaining))
	}
}

func TestPrepareCapacityAdmitsAcquiresChecksAndSelects(t *testing.T) {
	runner := &fakeRunner{}
	var selected string
	var progress strings.Builder
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	receipt, err := Prepare(ctx, "chat.uncensored", Hooks{
		Runner: runner, Progress: &progress,
		CommitSelection: func(ctx context.Context, model string) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Error("config commit lost the operation deadline")
			}
			selected = model
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Status != "ready" || receipt.Runtime != "ollama" || receipt.Model != "huihui_ai/granite4.1-abliterated:8b" || receipt.SelectedModel != "ollama/"+receipt.Model {
		t.Fatalf("receipt = %+v", receipt)
	}
	if receipt.ReservationID != "reservation-1" || receipt.CapacityClaimID != "claim-1" || receipt.RequestedBytes != 11918534246 || receipt.AdmissionBytes != 11918534246 {
		t.Fatalf("receipt capacity lineage = %+v", receipt)
	}
	if receipt.ReservationExpiresAt != "2099-01-01T00:00:00Z" || receipt.CapacityLeaseExpiresAt != "2099-01-01T00:00:00Z" {
		t.Fatalf("receipt lease lineage = %+v", receipt)
	}
	want := []string{
		"resource-ollama policy resolve --role chat.uncensored --json",
		"resource-ollama capacity reserve-model --role chat.uncensored --ttl-seconds ",
		"resource-ollama capacity confirm-model-reservation --id reservation-1 --wait-seconds 30 --json",
		"vrooli resource start ollama --no-reclaim --capacity-claim-id claim-1 --capacity-claim-min-bytes 12884901888",
	}
	if len(runner.calls) < len(want) {
		t.Fatalf("calls = %+v", runner.calls)
	}
	for i, command := range want {
		got := runner.calls[i].name + " " + strings.Join(runner.calls[i].args, " ")
		if !strings.HasPrefix(got, command) {
			t.Fatalf("call %d = %q, want %q", i, got, command)
		}
	}
	reservationSeconds, err := strconv.Atoi(runner.calls[1].args[5])
	if err != nil || reservationSeconds < int((time.Minute+reservationTTLGrace).Seconds()) {
		t.Fatalf("reservation lease seconds = %q err=%v, want operation deadline plus cleanup grace", runner.calls[1].args[5], err)
	}
	var pullConfig string
	for _, c := range runner.calls {
		if c.name == "resource-ollama" && len(c.args) > 0 && c.args[0] == "ensure" {
			for i := range c.args {
				if c.args[i] == "--config-base64" && i+1 < len(c.args) {
					pullConfig = c.args[i+1]
				}
			}
		}
	}
	rawConfig, err := base64.StdEncoding.DecodeString(pullConfig)
	if err != nil {
		t.Fatalf("decode ensure config: %v", err)
	}
	var cfg struct {
		ModelRoles []struct {
			Role string `json:"role"`
		} `json:"model_roles"`
	}
	if err := json.Unmarshal(rawConfig, &cfg); err != nil || len(cfg.ModelRoles) != 1 || cfg.ModelRoles[0].Role != "chat.uncensored" {
		t.Fatalf("ensure config = %s err=%v", rawConfig, err)
	}
	if selected != receipt.Model || !strings.Contains(progress.String(), "pull progress") {
		t.Fatalf("selected=%q progress=%q", selected, progress.String())
	}
}

func TestPrepareSameCodeLocalRoleOnOllamaBindsToolsToExactLocalIdentity(t *testing.T) {
	const model = "ollama-code:8b"
	runner := &fakeRunner{role: "code.local", model: model}
	config, configPath := newLocalConfig(t, model)
	identity, expected := validIdentity()
	identity.RuntimeID, identity.Model = "ollama", model
	expected.RuntimeID, expected.Model = "ollama", model
	identity.Endpoint = "http://127.0.0.1:11434"
	expected.Endpoint = identity.Endpoint
	identity.ArtifactSHA256 = identityTestSHA
	expected.ArtifactSHA256 = identityTestSHA
	receipt, err := Prepare(context.Background(), "code.local", Hooks{
		Runtime: "ollama", Runner: runner,
		RuntimeIdentity: func(_ context.Context, role, resolved string) (RuntimeIdentity, RuntimeIdentityExpectation, error) {
			if role != "code.local" || resolved != model {
				t.Fatalf("identity request = role %q model %q", role, resolved)
			}
			return identity, expected, nil
		},
		CommitSelection: func(ctx context.Context, selected string) error {
			if selected != model {
				t.Fatalf("selected model = %q, want %q", selected, model)
			}
			return config.SelectLocalModelContext(ctx, selected)
		},
	})
	if err != nil {
		t.Fatalf("Prepare Ollama: %v receipt=%+v", err, receipt)
	}
	if receipt.Role != "code.local" || receipt.Runtime != "ollama" || receipt.SelectedModel != "ollama/"+model || receipt.Identity == nil || receipt.ToolReadiness == nil {
		t.Fatalf("incomplete Ollama local preparation receipt: %+v", receipt)
	}
	assertBoundToolReadiness(t, receipt, model)
	assertSelectedLocalConfig(t, configPath, "ollama/"+model)
	if !hasNamedCall(runner.calls, "resource-ollama", "policy", "resolve", "--role", "code.local") || !hasNamedCall(runner.calls, "resource-ollama", "models", "probe-tools", "--role", "code.local") {
		t.Fatalf("code.local did not use normal Ollama role resolution and tool probe: %+v", runner.calls)
	}
}

func newLocalConfig(t *testing.T, projectedOllamaModel string) (*configcli.Handlers, string) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	content := fmt.Sprintf(`{"model":"openrouter/paid","permission":{"bash":{"git push*":"deny"}},"provider":{"ollama":{"models":{%q:{"name":"Local code"}}}}}`, projectedOllamaModel)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	handlers := &configcli.Handlers{Stdout: io.Discard, GetEnv: func(key string) string {
		if key == "OPENCODE_CONFIG_DIR" {
			return dir
		}
		return ""
	}}
	return handlers, path
}

func assertSelectedLocalConfig(t *testing.T, path, model string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["model"] != model || doc["small_model"] != model || strings.Contains(string(data), "apiKey") {
		t.Fatalf("local config model/small_model/credentials = %v / %v / apiKey=%t", doc["model"], doc["small_model"], strings.Contains(string(data), "apiKey"))
	}
	if doc["permission"].(map[string]any)["bash"].(map[string]any)["git push*"] != "deny" {
		t.Fatalf("local selection changed existing permissions: %v", doc["permission"])
	}
}

func assertBoundToolReadiness(t *testing.T, receipt Receipt, model string) {
	t.Helper()
	tool := receipt.ToolReadiness
	wantTool := "write_file"
	if receipt.Runtime == "llama-cpp" {
		wantTool = "lookup_fixture"
	}
	if tool == nil || tool.Model != model || !tool.SupportsMultiTurn || tool.FollowupToken == "" || tool.ToolArguments == "" || len(tool.ToolCalls) != 1 || tool.ToolCalls[0] != wantTool {
		t.Fatalf("tool readiness not bound to exact multi-turn model: %+v", tool)
	}
	if receipt.Identity == nil || tool.RuntimeIdentitySHA256 == "" || tool.ArtifactSHA256 != receipt.Identity.ArtifactSHA256 || tool.ProcessIncarnation != receipt.Identity.ProcessIncarnation || tool.Endpoint != receipt.Identity.Endpoint {
		t.Fatalf("tool readiness lost exact runtime identity linkage: tool=%+v identity=%+v", tool, receipt.Identity)
	}
	body, err := json.Marshal(receipt.Identity)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(body)
	if tool.RuntimeIdentitySHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("tool readiness identity digest=%s want exact receipt digest %x", tool.RuntimeIdentitySHA256, digest)
	}
}

func TestPrepareReleasesParseableButMismatchedReservationReceipt(t *testing.T) {
	runner := &fakeRunner{reservation: `{"id":"reservation-1","role":"different-role","model":"huihui_ai/granite4.1-abliterated:8b","requested_bytes":11918534246}`}
	_, err := Prepare(context.Background(), "chat.uncensored", Hooks{Runner: runner, CommitSelection: func(context.Context, string) error { return nil }})
	if err == nil || !strings.Contains(err.Error(), "incomplete or mismatched") {
		t.Fatalf("Prepare error = %v, want invalid receipt error", err)
	}
	for _, c := range runner.calls {
		if len(c.args) > 1 && c.args[0] == "capacity" && c.args[1] == "release-model-reservation" {
			return
		}
	}
	t.Fatalf("reservation cleanup was not attempted after an invalid receipt: %+v", runner.calls)
}

func TestPrepareCapacityDenialStopsBeforePull(t *testing.T) {
	runner := &fakeRunner{failCall: "resource-ollama capacity confirm-model-reservation --id reservation-1 --wait-seconds 30 --json"}
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "Ollama model-sized capacity admission") || receipt.Status != "failed" || receipt.Stage != "capacity-admission" || receipt.Error == "" {
		t.Fatalf("receipt=%+v error=%v, want capacity denial receipt", receipt, err)
	}
	for _, call := range runner.calls {
		if len(call.args) > 0 && call.args[0] == "ensure" {
			t.Fatal("model pull began after capacity admission failed")
		}
	}
}

func TestPrepareRejectsStaleConfirmedLeaseBeforeRuntimeStart(t *testing.T) {
	runner := &fakeRunner{confirmed: `{"id":"reservation-1","claim_id":"claim-1","role":"chat.uncensored","model":"huihui_ai/granite4.1-abliterated:8b","requested_bytes":11918534246,"capacity_bytes":12884901888,"admission_bytes":11918534246,"expires_at":"2000-01-01T00:00:00Z"}`}
	committed := false
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { committed = true; return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "expires before") || receipt.Stage != "capacity-admission" || committed || receipt.CapacityLeaseExpiresAt != "2000-01-01T00:00:00Z" {
		t.Fatalf("receipt=%+v err=%v committed=%v; stale confirmation must be retained in the failure receipt and rejected before selection", receipt, err, committed)
	}
	for _, call := range runner.calls {
		if call.name == "vrooli" && len(call.args) >= 3 && call.args[0] == "resource" && call.args[1] == "start" {
			t.Fatalf("runtime started with stale capacity lease: %+v", call)
		}
	}
	if !hasReservationRelease(runner.calls) {
		t.Fatalf("stale lease failure did not release reservation: %+v", runner.calls)
	}
}

func TestPrepareRejectsLeaseThatExpiresBeforeOperationDeadline(t *testing.T) {
	expires := time.Now().Add(time.Minute).UTC().Format(time.RFC3339Nano)
	runner := &fakeRunner{confirmed: fmt.Sprintf(`{"id":"reservation-1","claim_id":"claim-1","role":"chat.uncensored","model":"huihui_ai/granite4.1-abliterated:8b","requested_bytes":11918534246,"capacity_bytes":12884901888,"admission_bytes":11918534246,"expires_at":%q}`, expires)}
	committed := false
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { committed = true; return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "expires before") || receipt.Stage != "capacity-admission" || committed || !hasReservationRelease(runner.calls) {
		t.Fatalf("receipt=%+v err=%v committed=%v released=%v", receipt, err, committed, hasReservationRelease(runner.calls))
	}
	if hasNamedCall(runner.calls, "vrooli", "resource", "start") {
		t.Fatalf("runtime started with lease expiring before the bounded operation deadline: %+v", runner.calls)
	}
}

func TestPrepareRejectsStaleReservationBeforeCapacityConfirmation(t *testing.T) {
	runner := &fakeRunner{reservation: `{"id":"reservation-1","role":"chat.uncensored","model":"huihui_ai/granite4.1-abliterated:8b","requested_bytes":11918534246,"expires_at":"2000-01-01T00:00:00Z"}`}
	committed := false
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { committed = true; return nil },
	})
	if err == nil || !strings.Contains(err.Error(), "expires before") || receipt.Stage != "capacity-reserve" || committed || !hasReservationRelease(runner.calls) {
		t.Fatalf("receipt=%+v err=%v committed=%v released=%v", receipt, err, committed, hasReservationRelease(runner.calls))
	}
	if hasNamedCall(runner.calls, "resource-ollama", "capacity", "confirm-model-reservation") || hasNamedCall(runner.calls, "vrooli", "resource", "start") {
		t.Fatalf("expired reservation advanced past validation: %+v", runner.calls)
	}
}

func TestPrepareDuplicateReservationConflictPreservesSelection(t *testing.T) {
	runner := &fakeRunner{failPrefix: "resource-ollama capacity reserve-model"}
	committed := false
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { committed = true; return nil },
	})
	if err == nil || receipt.Stage != "capacity-reserve" || committed {
		t.Fatalf("receipt=%+v err=%v committed=%v; duplicate lease conflict must preserve selection", receipt, err, committed)
	}
	if hasNamedCall(runner.calls, "resource-ollama", "ensure") || hasNamedCall(runner.calls, "vrooli", "resource", "start") {
		t.Fatalf("duplicate request reached acquisition/runtime: %+v", runner.calls)
	}
}

func TestPrepareInterruptedAcquisitionReleasesAndPreservesSelection(t *testing.T) {
	runner := &fakeRunner{failPrefix: "resource-ollama ensure"}
	committed := false
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { committed = true; return nil },
	})
	if err == nil || receipt.Stage != "acquire" || committed || !hasReservationRelease(runner.calls) {
		t.Fatalf("receipt=%+v err=%v committed=%v released=%v", receipt, err, committed, hasReservationRelease(runner.calls))
	}
	if hasNamedCall(runner.calls, "resource-ollama", "models", "doctor") {
		t.Fatalf("interrupted acquisition advanced to readiness: %+v", runner.calls)
	}
}

func TestPrepareHealthyEndpointServingWrongModelCannotSelect(t *testing.T) {
	runner := &fakeRunner{doctor: `{"pass":true,"models":[{"role":"chat.uncensored","model":"other:latest","pass":true,"installed":true,"live_capabilities":["completion"]}]}`}
	committed := false
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner, CommitSelection: func(context.Context, string) error { committed = true; return nil },
	})
	if err == nil || receipt.Stage != "model-check" || committed || !hasReservationRelease(runner.calls) {
		t.Fatalf("receipt=%+v err=%v committed=%v", receipt, err, committed)
	}
	if hasNamedCall(runner.calls, "resource-ollama", "models", "probe-tools") || hasNamedCall(runner.calls, "resource-ollama", "gateway", "chat") {
		t.Fatalf("wrong served model advanced to capabilities: %+v", runner.calls)
	}
}

func TestPrepareRuntimeIdentityPrecedesCapabilitiesAndSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		wrongModel bool
	}{
		{name: "exact identity is recorded"},
		{name: "healthy endpoint serving wrong identity is rejected", wrongModel: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{}
			identity, expected := validIdentity()
			identity.Model = "huihui_ai/granite4.1-abliterated:8b"
			expected.Model = identity.Model
			if tc.wrongModel {
				identity.Model = "different-model"
			}
			selected := false
			receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
				Runner: runner,
				RuntimeIdentity: func(context.Context, string, string) (RuntimeIdentity, RuntimeIdentityExpectation, error) {
					return identity, expected, nil
				},
				CommitSelection: func(context.Context, string) error { selected = true; return nil },
			})
			if tc.wrongModel {
				if err == nil || receipt.Stage != "readiness-identity" || selected || receipt.Identity != nil {
					t.Fatalf("receipt=%+v err=%v selected=%v; mismatched identity must fail before select", receipt, err, selected)
				}
				if hasReservationRelease(runner.calls) == false {
					t.Fatalf("identity failure did not release its reservation: %+v", runner.calls)
				}
				for _, call := range runner.calls {
					if call.name == "resource-ollama" && len(call.args) > 1 && call.args[0] == "models" && call.args[1] == "probe-tools" {
						t.Fatal("capability probe ran after identity mismatch")
					}
				}
				return
			}
			if err != nil || !selected || receipt.Identity == nil || receipt.Identity.Model != expected.Model {
				t.Fatalf("receipt=%+v err=%v selected=%v; exact identity should be recorded before selection", receipt, err, selected)
			}
		})
	}
}

func TestPrepareSelectionFailurePreservesPreviousOpenCodeModel(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "opencode.json")
	previous := []byte(`{"model":"openrouter/paid","small_model":"openrouter/cheap","permission":{"bash":{"git push*":"deny"}},"provider":{"ollama":{"models":{}}}}`)
	if err := os.WriteFile(path, previous, 0o600); err != nil {
		t.Fatal(err)
	}
	config := &configcli.Handlers{Stdout: io.Discard, GetEnv: func(key string) string {
		if key == "OPENCODE_CONFIG_DIR" {
			return dir
		}
		return ""
	}}
	runner := &fakeRunner{}
	receipt, err := Prepare(context.Background(), "chat.uncensored", Hooks{
		Runner: runner,
		CommitSelection: func(ctx context.Context, model string) error {
			return config.SelectLocalModelContext(ctx, model)
		},
	})
	if err == nil || receipt.Status != "failed" || receipt.Stage != "select" || receipt.SelectedModel != "" {
		t.Fatalf("receipt=%+v err=%v; selection of an unprojected model must fail", receipt, err)
	}
	after, readErr := os.ReadFile(path)
	if readErr != nil || string(after) != string(previous) {
		t.Fatalf("config after selection failure = %s err=%v; previous model and permissions must remain byte-for-byte", after, readErr)
	}
	if !hasReservationRelease(runner.calls) {
		t.Fatalf("selection failure did not settle the prepared capacity reservation: %+v", runner.calls)
	}
}

func hasNamedCall(calls []call, name string, args ...string) bool {
	for _, c := range calls {
		if c.name != name || len(c.args) < len(args) {
			continue
		}
		match := true
		for i := range args {
			if c.args[i] != args[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func hasReservationRelease(calls []call) bool {
	for _, c := range calls {
		if len(c.args) > 1 && c.args[0] == "capacity" && c.args[1] == "release-model-reservation" {
			return true
		}
	}
	return false
}

func TestPrepareRequiresLiveReadinessAndChatBeforeOpenCodeMutation(t *testing.T) {
	for _, tc := range []struct {
		name   string
		doctor string
		tools  string
		chat   string
	}{
		{name: "doctor skipped live show", doctor: `{"pass":true,"models":[{"role":"chat.uncensored","model":"huihui_ai/granite4.1-abliterated:8b","pass":true,"installed":true}]}`},
		{name: "tool probe only narrated tools", tools: `{"model":"huihui_ai/granite4.1-abliterated:8b","supports_tools":false}`},
		{name: "tool probe lacks multi-turn result binding", tools: `{"model":"huihui_ai/granite4.1-abliterated:8b","supports_tools":true,"tool_calls":["write_file"]}`},
		{name: "empty chat smoke", chat: `{"response":" ","eval_count":0}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			runner := &fakeRunner{doctor: tc.doctor, tools: tc.tools, chat: tc.chat}
			committed := false
			_, err := Prepare(context.Background(), "chat.uncensored", Hooks{
				Runner: runner,
				CommitSelection: func(context.Context, string) error {
					committed = true
					return nil
				},
			})
			if err == nil || committed {
				t.Fatalf("error=%v committed=%v, want refusal before OpenCode mutation", err, committed)
			}
		})
	}
}
