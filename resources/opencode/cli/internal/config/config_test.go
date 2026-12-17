package config

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/cli-core/harnesscontract"
)

// TestMain overrides the OpenRouter cloud-model role resolver so Ensure tests
// run hermetically (no resource-openrouter binary required). The returned slug
// stands in for whatever `code.default` would resolve to in production.
func TestMain(m *testing.M) {
	resolveCloudModel = func(context.Context, string) (string, error) {
		return "deepseek/deepseek-v4-flash", nil
	}
	os.Exit(m.Run())
}

func readFile(path string) ([]byte, error) { return os.ReadFile(path) }

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSelectLocalLlamaCPPModelProjectsLoopbackProviderAtomically(t *testing.T) {
	input := []byte(`{"model":"openrouter/current","permission":{"bash":{"git push*":"deny"}},"provider":{"openrouter":{"models":{"current":{}}}}}`)
	got, err := SelectLocalLlamaCPPModel(input, "sensenova-loop-9b-q4_k_m", "http://127.0.0.1:19080/v1", 4096)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	wantModel := "llama-cpp/sensenova-loop-9b-q4_k_m"
	if doc["model"] != wantModel || doc["small_model"] != wantModel {
		t.Fatalf("model/small_model = %v/%v, want %s", doc["model"], doc["small_model"], wantModel)
	}
	providers := doc["provider"].(map[string]any)
	if _, ok := providers["openrouter"]; !ok {
		t.Fatalf("cloud provider was removed: %v", providers)
	}
	local := providers["llama-cpp"].(map[string]any)
	if local["options"].(map[string]any)["baseURL"] != "http://127.0.0.1:19080/v1" {
		t.Fatalf("local provider options = %v", local["options"])
	}
	model := local["models"].(map[string]any)["sensenova-loop-9b-q4_k_m"].(map[string]any)
	if model["limit"].(map[string]any)["context"].(float64) != 4096 {
		t.Fatalf("projected model context = %v", model["limit"])
	}
	if doc["permission"].(map[string]any)["bash"].(map[string]any)["git push*"] != "deny" {
		t.Fatalf("permission map changed: %v", doc["permission"])
	}
}

func TestSelectLocalLlamaCPPModelRefusesExternalOrUnqualifiedInputs(t *testing.T) {
	for _, tc := range []struct{ model, endpoint string }{
		{"", "http://127.0.0.1:19080/v1"},
		{"namespace/model", "http://127.0.0.1:19080/v1"},
		{"sense:q4", "http://203.0.113.10:19080/v1"},
		{"sense:q4", "https://127.0.0.1:19080/v1"},
		{"sense:q4", "http://127.0.0.1:70000/v1"},
	} {
		if _, err := SelectLocalLlamaCPPModel(nil, tc.model, tc.endpoint, 4096); err == nil {
			t.Fatalf("accepted model=%q endpoint=%q", tc.model, tc.endpoint)
		}
	}
}

func fptr(f float64) *float64 { return &f }
func iptr(i int) *int         { return &i }

func parse(t *testing.T, data []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal: %v\n%s", err, data)
	}
	return m
}

func sampleOllama() *OllamaProvider {
	return &OllamaProvider{
		BaseURL:    "http://localhost:11434/api",
		ChatModel:  "gemma4:12b",
		SmallModel: "gemma4:12b",
		NumCtx:     16384,
		Sampling:   Sampling{Temperature: fptr(0.1), TopP: fptr(0.9), TopK: iptr(40)},
	}
}

func TestRender_FreshConfig(t *testing.T) {
	out, err := Render(nil, Inputs{
		Provider: "openrouter", ChatModel: "deepseek/deepseek-v4-flash", CompletionModel: "deepseek/deepseek-v4-flash",
		Repoint: true, Ollama: sampleOllama(),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	if m["model"] != "openrouter/deepseek/deepseek-v4-flash" {
		t.Errorf("model=%v", m["model"])
	}
	if m["$schema"] != schemaURL {
		t.Errorf("schema=%v", m["$schema"])
	}
	prov := m["provider"].(map[string]any)["ollama"].(map[string]any)
	if prov["npm"] != ollamaNPM || prov["name"] != ollamaName {
		t.Errorf("provider meta wrong: %v", prov)
	}
	entry := prov["models"].(map[string]any)["gemma4:12b"].(map[string]any)
	inner := entry["options"].(map[string]any)["options"].(map[string]any)
	if _, ok := inner["num_ctx"]; ok {
		t.Errorf("runner load option num_ctx written to the OpenCode provider: %v", inner)
	}
	if inner["temperature"].(float64) != 0.1 || inner["top_p"].(float64) != 0.9 || inner["top_k"].(float64) != 40 {
		t.Errorf("sampling not written: %v", inner)
	}
	lim := entry["limit"].(map[string]any)
	if lim["context"].(float64) != 16384 || lim["output"].(float64) != 8192 {
		t.Errorf("limit=%v", lim)
	}
}

func TestRender_PreservesPermissionAndUnknownKeys(t *testing.T) {
	existing := []byte(`{
  "$schema": "https://opencode.ai/config.json",
  "model": "openrouter/deepseek/deepseek-v4-flash",
  "permission": {"bash": {"git push*": "deny", "rm -rf /*": "deny"}},
  "operatorCustomKey": {"keep": true}
}`)
	out, err := Render(existing, Inputs{
		Provider: "openrouter", ChatModel: "deepseek/deepseek-v4-flash", CompletionModel: "deepseek/deepseek-v4-flash",
		Ollama: sampleOllama(),
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	perm := m["permission"].(map[string]any)["bash"].(map[string]any)
	if perm["git push*"] != "deny" || perm["rm -rf /*"] != "deny" {
		t.Errorf("permission.bash not preserved: %v", perm)
	}
	if m["operatorCustomKey"].(map[string]any)["keep"] != true {
		t.Errorf("unknown key dropped: %v", m["operatorCustomKey"])
	}
}

func TestRender_Idempotent(t *testing.T) {
	in := Inputs{Provider: "openrouter", ChatModel: "deepseek/deepseek-v4-flash", CompletionModel: "deepseek/deepseek-v4-flash", Repoint: true, Ollama: sampleOllama()}
	first, err := Render(nil, in)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Render(first, in)
	if err != nil {
		t.Fatal(err)
	}
	if string(first) != string(second) {
		t.Errorf("not idempotent:\nfirst=%s\nsecond=%s", first, second)
	}
}

func TestRender_DropsRetiredModel(t *testing.T) {
	existing := []byte(`{
  "provider": {"ollama": {"models": {"qwen2.5-coder:7b": {"options":{}}, "keepme:1b": {"options":{}}}}}
}`)
	out, err := Render(existing, Inputs{Ollama: sampleOllama()})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	models := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["qwen2.5-coder:7b"]; ok {
		t.Errorf("retired model not dropped: %v", models)
	}
	if _, ok := models["keepme:1b"]; !ok {
		t.Errorf("unrelated model must be preserved: %v", models)
	}
	if _, ok := models["gemma4:12b"]; !ok {
		t.Errorf("managed model missing: %v", models)
	}
}

func TestRender_MergeDoesNotClobberExistingModel(t *testing.T) {
	existing := []byte(`{"model":"openrouter/operator-pick","small_model":"openrouter/operator-pick"}`)
	out, err := Render(existing, Inputs{Provider: "openrouter", ChatModel: "deepseek/deepseek-v4-flash", CompletionModel: "deepseek/deepseek-v4-flash"})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	if m["model"] != "openrouter/operator-pick" {
		t.Errorf("merge clobbered operator model: %v", m["model"])
	}
}

func TestRender_RepointForcesModel(t *testing.T) {
	existing := []byte(`{"model":"openrouter/deepseek/deepseek-v4-flash"}`)
	out, err := Render(existing, Inputs{Provider: "ollama", ChatModel: "gemma4:12b", CompletionModel: "gemma4:12b", Repoint: true})
	if err != nil {
		t.Fatal(err)
	}
	if parse(t, out)["model"] != "ollama/gemma4:12b" {
		t.Errorf("repoint failed: %v", parse(t, out)["model"])
	}
}

func TestRender_SamplingOmittedWhenAbsent(t *testing.T) {
	op := sampleOllama()
	op.Sampling = Sampling{} // none pinned
	out, err := Render(nil, Inputs{Provider: "openrouter", ChatModel: "x", CompletionModel: "x", Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	entry := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["gemma4:12b"].(map[string]any)
	inner := entry["options"].(map[string]any)["options"].(map[string]any)
	for _, key := range []string{"temperature", "top_p", "top_k"} {
		if _, ok := inner[key]; ok {
			t.Errorf("sampling key %q must be omitted when not pinned: %v", key, inner)
		}
	}
	if _, ok := inner["num_predict"]; !ok {
		t.Errorf("num_predict must always be projected so the runner caps generation: %v", inner)
	}
	if entry["limit"].(map[string]any)["context"].(float64) != 16384 {
		t.Errorf("context budget lost: %v", entry)
	}
}

func TestRender_ProjectsAndRemovesManagedLocalAgent(t *testing.T) {
	op := sampleOllama()
	profile := testLocalAgent()
	out, err := Render([]byte(`{"agent":{"local":{"steps":24}}}`), Inputs{
		Provider: "ollama", ChatModel: "gemma4:12b", CompletionModel: "gemma4:12b", Repoint: true,
		Ollama: op, LocalAgent: &profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	if m["default_agent"] != localAgentID {
		t.Fatalf("default_agent = %v, want %q", m["default_agent"], localAgentID)
	}
	agent := m["agent"].(map[string]any)[localAgentID].(map[string]any)
	if agent["model"] != "ollama/gemma4:12b" || agent["mode"] != "primary" {
		t.Fatalf("local agent = %v", agent)
	}
	if _, ok := agent["steps"]; ok {
		t.Fatalf("obsolete step limit survived projection: %v", agent)
	}
	if agent["prompt"] != profile.Prompt {
		t.Fatalf("local agent prompt is not the contract profile prompt")
	}
	tools := agent["tools"].(map[string]any)
	for name, want := range profile.Tools {
		if tools[name] != want {
			t.Errorf("local agent tool %q = %v, want %v", name, tools[name], want)
		}
	}

	// Selecting a hosted model must remove the managed agent and its default
	// pointer, and must not disturb an operator's own agent.
	withOperator := []byte(`{"agent":{"reviewer":{"mode":"subagent"}}}`)
	out, err = Render(withOperator, Inputs{
		Provider: "openrouter", ChatModel: "deepseek/deepseek-v4-flash", CompletionModel: "deepseek/deepseek-v4-flash",
		Repoint: true, Ollama: op, LocalAgent: &profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err = Render(out, Inputs{
		Provider: "openrouter", ChatModel: "deepseek/deepseek-v4-flash", CompletionModel: "deepseek/deepseek-v4-flash",
		Repoint: true, Ollama: op,
	})
	if err != nil {
		t.Fatal(err)
	}
	m = parse(t, out)
	if _, ok := m["default_agent"]; ok {
		t.Errorf("default_agent survived a hosted selection: %v", m["default_agent"])
	}
	agents, _ := m["agent"].(map[string]any)
	if _, ok := agents[localAgentID]; ok {
		t.Errorf("managed local agent survived a hosted selection: %v", agents)
	}
	if agents["reviewer"] == nil {
		t.Errorf("operator agent was removed: %v", agents)
	}
}

func TestRender_EnforcesOutputBudgetAtTheRuntime(t *testing.T) {
	op := sampleOllama()
	op.MaxOutput = 2048
	out, err := Render(nil, Inputs{Provider: "ollama", ChatModel: "gemma4:12b", CompletionModel: "gemma4:12b", Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	entry := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["gemma4:12b"].(map[string]any)
	limit := entry["limit"].(map[string]any)
	if limit["output"].(float64) != 2048 {
		t.Fatalf("limit.output = %v, want 2048", limit["output"])
	}
	inner := entry["options"].(map[string]any)["options"].(map[string]any)
	if inner["num_predict"].(float64) != limit["output"].(float64) {
		t.Fatalf("num_predict %v must equal limit.output %v", inner["num_predict"], limit["output"])
	}

	// An output budget above half the window would starve the prompt.
	op.MaxOutput = 16384
	out, err = Render(nil, Inputs{Provider: "ollama", ChatModel: "gemma4:12b", CompletionModel: "gemma4:12b", Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	entry = parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["gemma4:12b"].(map[string]any)
	inner = entry["options"].(map[string]any)["options"].(map[string]any)
	if inner["num_predict"].(float64) != 8192 {
		t.Fatalf("oversized budget must be clamped to half the window, got num_predict %v", inner["num_predict"])
	}
}

func TestRender_StripsStaleRunnerLoadOptionsFromProjectedModels(t *testing.T) {
	existing := []byte(`{"provider":{"ollama":{"models":{"gemma4:12b":{
		"name":"Operator name",
		"limit":{"context":16384,"output":4096},
		"options":{"options":{"num_ctx":20480,"num_gpu":99,"temperature":0.5,"operator_option":"keep"}}
	}}}}}`)
	out, err := Render(existing, Inputs{Provider: "ollama", ChatModel: "gemma4:12b", CompletionModel: "gemma4:12b", Ollama: sampleOllama()})
	if err != nil {
		t.Fatal(err)
	}
	entry := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["gemma4:12b"].(map[string]any)
	if entry["name"] != "Operator name" {
		t.Errorf("operator display name lost: %v", entry["name"])
	}
	inner := entry["options"].(map[string]any)["options"].(map[string]any)
	for _, key := range []string{"num_ctx", "num_gpu"} {
		if _, ok := inner[key]; ok {
			t.Errorf("stale runner load option %q survived: %v", key, inner)
		}
	}
	if inner["operator_option"] != "keep" {
		t.Errorf("operator provider option lost: %v", inner)
	}
	if inner["temperature"].(float64) != 0.1 {
		t.Errorf("managed sampling must win over the stale value, got %v", inner["temperature"])
	}
}

func TestSelectOllamaModelRebindsManagedLocalAgent(t *testing.T) {
	op := sampleOllama()
	op.ExtraModels = []LocalModel{{
		Model:     "qwen3.5:4b",
		NumCtx:    32768,
		MaxOutput: 4096,
	}}
	profile := testLocalAgent()
	base, err := Render(nil, Inputs{
		Provider: "ollama", ChatModel: "gemma4:12b", CompletionModel: "gemma4:12b", Repoint: true,
		Ollama:     op,
		LocalAgent: &profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	out, err := SelectOllamaModel(base, "qwen3.5:4b")
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	agent := m["agent"].(map[string]any)[localAgentID].(map[string]any)
	if agent["model"] != "ollama/qwen3.5:4b" {
		t.Fatalf("local agent was not rebound: %v", agent["model"])
	}
	if m["default_agent"] != localAgentID {
		t.Fatalf("default_agent = %v", m["default_agent"])
	}
}

// --- Ensure orchestration (fake Resolver) -------------------------------------

type fakeResolver struct {
	installed      []string
	listErr        error
	role           RoleResolution
	roleErr        error
	policyModels   []string
	policyModelErr error
}

type localRightsFake struct {
	fakeResolver
	allowed      bool
	roleAllowed  bool
	rightsErr    error
	roleCheckErr error
}

func (f localRightsFake) LocalInferenceAllowed(context.Context, string) (bool, error) {
	return f.allowed, f.rightsErr
}

func (f localRightsFake) LocalChatRoleEligible(context.Context, string) (bool, error) {
	return f.roleAllowed, f.roleCheckErr
}

func TestEnsureDoesNotCreateConfigAfterCancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := Ensure(ctx, EnsureOptions{ConfigPath: path})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Ensure error = %v, want context cancellation", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("config stat error = %v, canceled ensure must not write", err)
	}
}

func (f fakeResolver) InstalledModels(ctx context.Context) ([]string, error) {
	return f.installed, f.listErr
}

func (f fakeResolver) LocalPolicyModels(ctx context.Context) ([]string, error) {
	return f.policyModels, f.policyModelErr
}

func (f fakeResolver) LocalRole(ctx context.Context, role string) (RoleResolution, error) {
	return f.role, f.roleErr
}

func TestEnsure_CloudKeyKeepsOpenRouterButWritesOllamaBlock(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	changed, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			role:      RoleResolution{Model: "gemma4:12b", Sampling: Sampling{Temperature: fptr(0.1)}},
		},
	})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	data, _ := readFile(path)
	m := parse(t, data)
	if m["model"] != "openrouter/deepseek/deepseek-v4-flash" {
		t.Errorf("active model should stay cloud: %v", m["model"])
	}
	if _, ok := m["provider"].(map[string]any)["ollama"]; !ok {
		t.Errorf("ollama provider block should be written when reachable")
	}
}

func TestEnsure_LocalSelectionProjectsCompactAgentAndRoleBudget(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	changed, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			role: RoleResolution{
				Model: "gemma4:12b", NumCtx: 16384, MaxOut: 4096,
				Sampling: Sampling{Temperature: fptr(0.1)},
			},
		},
	})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "ollama/gemma4:12b" || m["default_agent"] != localAgentID {
		t.Fatalf("model/default_agent = %v/%v, want ollama/gemma4:12b + %s", m["model"], m["default_agent"], localAgentID)
	}
	agent := m["agent"].(map[string]any)[localAgentID].(map[string]any)
	if agent["model"] != "ollama/gemma4:12b" {
		t.Fatalf("agent model = %v", agent["model"])
	}
	entry := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["gemma4:12b"].(map[string]any)
	limit := entry["limit"].(map[string]any)
	if limit["context"].(float64) != 16384 || limit["output"].(float64) != 4096 {
		t.Fatalf("projected limit = %v, want the role's 16384/4096", limit)
	}
	inner := entry["options"].(map[string]any)["options"].(map[string]any)
	if inner["num_predict"].(float64) != 4096 {
		t.Fatalf("num_predict = %v, want 4096", inner["num_predict"])
	}
}

func TestEnsure_CloudSelectionRemovesManagedLocalAgent(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	// First ensure selects the local model.
	if _, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			role:      RoleResolution{Model: "gemma4:12b", NumCtx: 16384},
		},
	}); err != nil {
		t.Fatal(err)
	}
	// The operator now explicitly prefers OpenRouter; the managed agent must go
	// even though the local model is still installed and selectable.
	defaults := DefaultDefaults(func(string) string { return "" })
	defaults.ProviderPreference = "openrouter"
	if _, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       defaults,
		HaveOpenRouter: true,
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			role:      RoleResolution{Model: "gemma4:12b", NumCtx: 16384},
		},
	}); err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "openrouter/deepseek/deepseek-v4-flash" {
		t.Fatalf("model = %v, want the cloud default", m["model"])
	}
	if _, ok := m["default_agent"]; ok {
		t.Fatalf("default_agent survived a cloud selection: %v", m["default_agent"])
	}
	if agents, ok := m["agent"].(map[string]any); ok {
		if _, present := agents[localAgentID]; present {
			t.Fatalf("managed local agent survived a cloud selection: %v", agents)
		}
	}
}

func TestEnsure_OllamaPreferenceWinsOverCloudCredentials(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	defaults := DefaultDefaults(func(string) string { return "" })
	defaults.ProviderPreference = "ollama"
	changed, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       defaults,
		HaveOpenCodeGo: true,
		HaveOpenRouter: true,
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			role:      RoleResolution{Model: "gemma4:12b", NumCtx: 16384},
		},
	})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "ollama/gemma4:12b" {
		t.Fatalf("model = %v, want the explicitly preferred local model", m["model"])
	}
	if m["default_agent"] != localAgentID {
		t.Fatalf("default_agent = %v, want the local agent", m["default_agent"])
	}
}

func TestEnsure_RegistersProviderCatalogModelsForCustomProviders(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:       path,
		Defaults:         DefaultDefaults(func(string) string { return "" }),
		HaveAbliteration: true,
		Resolver:         fakeResolver{listErr: errors.New("connection refused")},
		ProviderModels: func(_ context.Context, providerID string) ([]ProviderModel, error) {
			if providerID != abliterationProviderID {
				t.Fatalf("unexpected provider %q", providerID)
			}
			return []ProviderModel{{ID: "abliterated-model", Name: "Abliterated Model"}, {ID: "abliterated-model-large-v2", Name: "Abliterated Large v2"}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	models := m["provider"].(map[string]any)[abliterationProviderID].(map[string]any)["models"].(map[string]any)
	for want, name := range map[string]string{"abliterated-model": "Abliterated Model", "abliterated-model-large-v2": "Abliterated Large v2"} {
		entry, ok := models[want].(map[string]any)
		if !ok {
			t.Errorf("custom provider is missing model %q: %v", want, models)
			continue
		}
		if entry["name"] != name {
			t.Errorf("%s name = %v, want %q", want, entry["name"], name)
		}
	}
}

func TestEnsure_RegistersSubQProviderAndContextWindow(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		HaveSubQ:   true,
		Resolver:   fakeResolver{listErr: errors.New("connection refused")},
		ProviderModels: func(_ context.Context, providerID string) ([]ProviderModel, error) {
			if providerID != subqProviderID {
				t.Fatalf("unexpected provider %q", providerID)
			}
			return []ProviderModel{{ID: "subq-savant-1.4", Name: "SubQ Savant 1.4", ContextWindow: 4000000}}, nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	block := m["provider"].(map[string]any)[subqProviderID].(map[string]any)
	if block["options"].(map[string]any)["baseURL"] != subqBaseURL {
		t.Errorf("subq baseURL = %v", block["options"])
	}
	entry := block["models"].(map[string]any)["subq-savant-1.4"].(map[string]any)
	if got := entry["limit"].(map[string]any)["context"]; got != float64(4000000) {
		t.Errorf("subq context limit = %v, want 4000000", got)
	}
}

func TestEnsure_ProviderCatalogFailureLeavesTheProviderUsableForBuiltIns(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:       path,
		Defaults:         DefaultDefaults(func(string) string { return "" }),
		HaveAbliteration: true,
		Resolver:         fakeResolver{listErr: errors.New("connection refused")},
		ProviderModels: func(context.Context, string) ([]ProviderModel, error) {
			return nil, errors.New("resource-abliteration not installed")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if _, ok := m["provider"].(map[string]any)[abliterationProviderID]; !ok {
		t.Fatal("a catalog failure must not drop the provider block")
	}
}

func TestEnsure_NoKeyLocalReachableSelfHealsToOllama(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	// Seed an existing cloud config so the repoint path is exercised.
	writeFile(t, path, `{"model":"openrouter/deepseek/deepseek-v4-flash"}`)
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: false,
		Resolver:       fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := readFile(path)
	if parse(t, data)["model"] != "ollama/gemma4:12b" {
		t.Errorf("expected self-heal to ollama, got %v", parse(t, data)["model"])
	}
}

func TestEnsure_LocalFallbackFailsClosedWithoutResolvedPolicyRole(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	defaults := DefaultDefaults(func(key string) string {
		if key == "OPENCODE_OLLAMA_DEFAULT_MODEL" {
			return "gemma4:12b"
		}
		return ""
	})
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   defaults,
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			roleErr:   errors.New("resource-ollama policy unavailable"),
		},
	})
	if err == nil {
		t.Fatal("expected local fallback to fail when the policy role cannot be resolved")
	}
	if _, statErr := os.Stat(path); !os.IsNotExist(statErr) {
		t.Fatalf("config should not be written with a caller-supplied model fallback, stat err=%v", statErr)
	}
}

func TestEnsure_OllamaUnreachableNoBlockOnFresh(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       fakeResolver{listErr: errors.New("connection refused")},
	})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := readFile(path)
	m := parse(t, data)
	if _, ok := m["provider"]; ok {
		t.Errorf("no provider block expected when Ollama unreachable on a fresh config: %v", m["provider"])
	}
}

func TestEnsure_Idempotent(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	opts := EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b", Sampling: Sampling{Temperature: fptr(0.1)}}},
	}
	if _, err := Ensure(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	changed, err := Ensure(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Errorf("second Ensure must be a no-op (idempotent)")
	}
}

func TestEnsure_OllamaUsesRightsCheckedEdgeInsteadOfUpstreamHost(t *testing.T) {
	t.Setenv("OLLAMA_HOST", "127.0.0.1:43219")
	path := filepath.Join(t.TempDir(), "opencode.json")
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver:   fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := parse(t, mustRead(t, path))["provider"].(map[string]any)["ollama"].(map[string]any)
	if got := provider["options"].(map[string]any)["baseURL"]; got != "http://127.0.0.1:11434/api" {
		t.Fatalf("Ollama baseURL = %v, want the rights-checked activity edge", got)
	}
}

func TestEnsurePreservesAnAllowedActiveLocalSelectionWhenCloudCredentialsAppear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	writeFile(t, path, `{"model":"ollama/selected:8b","small_model":"ollama/selected:8b","provider":{"ollama":{"models":{"selected:8b":{}}}}}`)
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver: localRightsFake{
			fakeResolver: fakeResolver{
				installed:    []string{"selected:8b"},
				role:         RoleResolution{Model: "different-default:8b"},
				policyModels: []string{"selected:8b", "different-default:8b"},
			},
			allowed:     true,
			roleAllowed: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := parse(t, mustRead(t, path))
	if got := doc["model"]; got != "ollama/selected:8b" {
		t.Fatalf("routine ensure replaced the active local selection with %v", got)
	}
}

func TestEnsureRepointsARevokedActiveLocalModelToAnAllowedFallback(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	writeFile(t, path, `{"model":"ollama/revoked:8b","small_model":"ollama/revoked:8b","provider":{"ollama":{"models":{"revoked:8b":{},"allowed:8b":{}}}}}`)
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: localRightsFake{
			fakeResolver: fakeResolver{
				installed:    []string{"allowed:8b"},
				role:         RoleResolution{Model: "allowed:8b"},
				policyModels: []string{"revoked:8b", "allowed:8b"},
			},
			allowed: false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := parse(t, mustRead(t, path))
	if got := doc["model"]; got != "ollama/allowed:8b" {
		t.Fatalf("revoked active model was not replaced by the allowed fallback: %v", got)
	}
	models := doc["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["revoked:8b"]; ok {
		t.Fatalf("revoked model remains in the picker: %v", models)
	}
}

func TestEnsureRepointsASelectionWhoseChatRoleWasRemoved(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	writeFile(t, path, `{"model":"ollama/retired:8b","small_model":"ollama/retired:8b","provider":{"ollama":{"models":{"retired:8b":{},"allowed:8b":{}}}}}`)
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: localRightsFake{
			fakeResolver: fakeResolver{
				installed:    []string{"allowed:8b"},
				role:         RoleResolution{Model: "allowed:8b"},
				policyModels: []string{"retired:8b", "allowed:8b"},
			},
			allowed:     true,
			roleAllowed: false,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := parse(t, mustRead(t, path))["model"]; got != "ollama/allowed:8b" {
		t.Fatalf("selection with a removed chat role was not replaced by fallback: %v", got)
	}
}

func TestExecResolverRecognizesOnlyCurrentChatRoleModelsAndFallbacks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX command fixture")
	}
	path := filepath.Join(t.TempDir(), "resource-ollama")
	script := `#!/bin/sh
if [ "$2" = "roles" ]; then
cat <<'JSON'
{"roles":[{"role":"code.local","model":"current:8b","fallbacks":["fallback:8b","partial-fallback:8b","embed-fallback:latest"],"required_capabilities":["chat","generate","summarize"],"capabilities":["chat","generate","summarize"],"policy_sha256":"fixture"},{"role":"embedding.default","model":"embed:latest","required_capabilities":["embeddings"],"capabilities":["embeddings"],"policy_sha256":"fixture"}]}
JSON
else
cat <<'JSON'
{"models":[{"model":"current:8b","capabilities":["chat","generate","summarize"],"policy_sha256":"fixture"},{"model":"fallback:8b","capabilities":["chat","generate","summarize"],"policy_sha256":"fixture"},{"model":"partial-fallback:8b","capabilities":["chat","generate"],"policy_sha256":"fixture"},{"model":"embed:latest","capabilities":["embeddings"],"policy_sha256":"fixture"},{"model":"embed-fallback:latest","capabilities":["embeddings"],"policy_sha256":"fixture"}]}
JSON
fi
`
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	resolver := ExecResolver{Command: path}
	for model, want := range map[string]bool{"current:8b": true, "fallback:8b": true, "partial-fallback:8b": false, "embed:latest": false, "embed-fallback:latest": false, "retired:8b": false} {
		got, err := resolver.LocalChatRoleEligible(context.Background(), model)
		if err != nil || got != want {
			t.Errorf("LocalChatRoleEligible(%q) = %t err=%v, want %t", model, got, err, want)
		}
	}
	if err := os.WriteFile(path, []byte(strings.Replace(script, `"policy_sha256":"fixture"`, `"policy_sha256":"stale"`, 1)), 0o755); err != nil {
		t.Fatal(err)
	}
	// Catalog reads are cached per Ensure. A new resolver models the next
	// prehook, where a policy change between the role and model reads must still
	// fail closed instead of mixing revisions.
	if _, err := (&ExecResolver{Command: path}).LocalChatRoleEligible(context.Background(), "current:8b"); err == nil {
		t.Fatal("policy changes between role and model reads must fail closed")
	}

}

func TestEnsureWaitsForConfigLockBeforeReadingAndMerging(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	writeFile(t, path, `{"operatorCustomKey":{"version":"before"}}`)
	unlock, err := LockConfig(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := Ensure(context.Background(), EnsureOptions{
			ConfigPath: path,
			Defaults:   DefaultDefaults(func(string) string { return "" }),
			Resolver:   fakeResolver{},
		})
		done <- err
	}()
	select {
	case err := <-done:
		unlock()
		t.Fatalf("Ensure completed while another config transaction held the lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	writeFile(t, path, `{"operatorCustomKey":{"version":"latest"}}`)
	unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Ensure did not resume after the config lock was released")
	}
	var got map[string]any
	if err := json.Unmarshal(mustRead(t, path), &got); err != nil {
		t.Fatal(err)
	}
	if version := got["operatorCustomKey"].(map[string]any)["version"]; version != "latest" {
		t.Fatalf("Ensure overwrote the latest config state: operatorCustomKey.version=%v", version)
	}
}

func TestEnsurePrunesRetiredPolicyModelsFromOwnershipState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: fakeResolver{
			installed:    []string{"eligible:8b"},
			role:         RoleResolution{Model: "eligible:8b"},
			policyModels: []string{"retired:4b"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, `{"provider":{"ollama":{"models":{"retired:4b":{"name":"Retired policy model"},"operator/custom:1b":{"name":"Operator model"}}}}}`)
	_, err = Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver:   fakeResolver{},
	})
	if err != nil {
		t.Fatal(err)
	}
	models := parse(t, mustRead(t, path))["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["retired:4b"]; ok {
		t.Fatalf("retired policy model remains selectable after its role was removed: %v", models)
	}
	if _, ok := models["operator/custom:1b"]; !ok {
		t.Fatalf("unmanaged operator model was removed: %v", models)
	}
	writeFile(t, path, `{"provider":{"ollama":{"models":{"retired:4b":{"name":"Operator re-added model"},"operator/custom:1b":{"name":"Operator model"}}}}}`)
	_, err = Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: fakeResolver{
			installed:    []string{"current:8b"},
			role:         RoleResolution{Model: "current:8b"},
			policyModels: []string{"current:8b"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	models = parse(t, mustRead(t, path))["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["retired:4b"]; !ok {
		t.Fatalf("retired model could not be reclaimed as an operator model: %v", models)
	}
}

func TestLockConfigSerializesSymlinkAndTargetAliases(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "opencode.json")
	alias := filepath.Join(dir, "opencode-link.json")
	writeFile(t, target, `{}`)
	if err := os.Symlink(target, alias); err != nil {
		t.Skipf("symlink fixture is unavailable: %v", err)
	}
	unlockAlias, err := LockConfig(context.Background(), alias)
	if err != nil {
		t.Fatal(err)
	}
	acquired := make(chan struct{})
	go func() {
		unlockTarget, err := LockConfig(context.Background(), target)
		if err == nil {
			close(acquired)
			unlockTarget()
		}
	}()
	select {
	case <-acquired:
		unlockAlias()
		t.Fatal("target path acquired a separate lock while symlink alias held the config lock")
	case <-time.After(100 * time.Millisecond):
	}
	unlockAlias()
	select {
	case <-acquired:
	case <-time.After(5 * time.Second):
		t.Fatal("target path did not acquire the lock after symlink alias released it")
	}
}

func TestEnsure_CloudRoleResolutionFailsLoud(t *testing.T) {
	prev := resolveCloudModel
	resolveCloudModel = func(context.Context, string) (string, error) {
		return "", errors.New("resource-openrouter not found")
	}
	defer func() { resolveCloudModel = prev }()

	dir := t.TempDir()
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     dir + "/opencode.json",
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       fakeResolver{installed: []string{"gemma4:12b"}},
	})
	if err == nil {
		t.Fatal("expected Ensure to fail when the cloud role cannot be resolved (no concrete fallback)")
	}
}

func TestEnsure_ResolvesCloudModelFromRole(t *testing.T) {
	prev := resolveCloudModel
	var gotRole string
	resolveCloudModel = func(_ context.Context, role string) (string, error) {
		gotRole = role
		return "vendor/some-resolved-model", nil
	}
	defer func() { resolveCloudModel = prev }()

	dir := t.TempDir()
	path := dir + "/opencode.json"
	if _, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       fakeResolver{installed: []string{"gemma4:12b"}},
	}); err != nil {
		t.Fatal(err)
	}
	if gotRole != "code.default" {
		t.Errorf("expected role code.default, got %q", gotRole)
	}
	data, _ := readFile(path)
	if parse(t, data)["model"] != "openrouter/vendor/some-resolved-model" {
		t.Errorf("active model should be the resolved cloud slug: %v", parse(t, data)["model"])
	}
}

func TestRender_UsesRightsCheckedActivityEdge(t *testing.T) {
	op := sampleOllama()
	op.BaseURL = ollamaActivityEdgeURL + "/api"
	out, err := Render(nil, Inputs{Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	provider := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)
	if got := provider["options"].(map[string]any)["baseURL"]; got != "http://127.0.0.1:11434/api" {
		t.Fatalf("Ollama baseURL = %v, want the loopback activity edge", got)
	}
}

func TestRender_RemovesRevokedPolicyModelsAndPreservesUnmanagedModels(t *testing.T) {
	existing := []byte(`{"provider":{"ollama":{"models":{"revoked:8b":{"name":"Old policy model"},"operator/custom:1b":{"name":"Operator model"}}}}}`)
	op := sampleOllama()
	op.PolicyModels = []string{"revoked:8b"}
	out, err := Render(existing, Inputs{Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	models := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["revoked:8b"]; ok {
		t.Fatalf("revoked policy model remains selectable: %v", models)
	}
	if _, ok := models["operator/custom:1b"]; !ok {
		t.Fatalf("unmanaged operator model was removed: %v", models)
	}
}

func TestRender_ProjectsExtraOllamaModels(t *testing.T) {
	op := sampleOllama()
	op.ExtraModels = []LocalModel{{
		Model:     "chat:9b",
		NumCtx:    8192,
		MaxOutput: 1024,
		Sampling:  Sampling{Temperature: fptr(0.7), TopP: fptr(0.95)},
	}}
	out, err := Render(nil, Inputs{Provider: "openrouter", ChatModel: "x", CompletionModel: "x", Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	models := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	entry, ok := models["chat:9b"].(map[string]any)
	if !ok {
		t.Fatalf("extra model missing from provider block: %v", models)
	}
	inner := entry["options"].(map[string]any)["options"].(map[string]any)
	if _, ok := inner["num_ctx"]; ok || inner["temperature"].(float64) != 0.7 || inner["top_p"].(float64) != 0.95 {
		t.Errorf("extra model options = %v", inner)
	}
	limit := entry["limit"].(map[string]any)
	if limit["context"].(float64) != 8192 || limit["output"].(float64) != 1024 {
		t.Errorf("extra model limit = %v", limit)
	}
	if _, ok := models["gemma4:12b"]; !ok {
		t.Error("default local model must still be present")
	}
}

func TestRender_ExtraModelPreservesOperatorName(t *testing.T) {
	existing := []byte(`{"provider":{"ollama":{"models":{"chat:9b":{"name":"Operator Name","custom":true}}}}}`)
	op := sampleOllama()
	op.ExtraModels = []LocalModel{{Model: "chat:9b"}}
	out, err := Render(existing, Inputs{Provider: "openrouter", ChatModel: "x", CompletionModel: "x", Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	entry := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["chat:9b"].(map[string]any)
	if entry["name"] != "Operator Name" || entry["custom"] != true {
		t.Errorf("unmanaged keys not preserved: %v", entry)
	}
}

func TestParseLocalModelsFiltersAndRanks(t *testing.T) {
	raw := []byte(`{"roles":[
	  {"role":"code.local","model":"model-a","preference":30,"required_capabilities":["code","tools"],"capabilities":["generate","chat","code","tools"],"context_window_tokens":32768,"sampling":{"temperature":0.7,"top_p":0.95,"has_temperature":true,"has_top_p":true}},
	  {"role":"code.fallback","model":"model-a","preference":40,"required_capabilities":["code","tools"],"capabilities":["generate","chat","tools"],"context_window_tokens":32768,"sampling":{"temperature":0.3,"has_temperature":true}},
	  {"role":"embedding.default","model":"model-b","preference":10,"capabilities":["embedding"],"context_window_tokens":8192},
	  {"role":"chat.missing","model":"model-c","preference":20,"capabilities":["chat"],"context_window_tokens":32768},
	  {"role":"code.alt","model":"model-d","preference":80,"required_capabilities":["code","tools"],"capabilities":["generate","chat","tools"],"context_window_tokens":32768,"max_tokens":2048,"sampling":{"temperature":0.7,"has_temperature":true}}
	]}`)
	got, err := parseLocalModels(raw, []string{"model-a", "model-b", "model-d"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Model != "model-a" || got[1].Model != "model-d" {
		t.Fatalf("models = %+v, want model-a then model-d", got)
	}
	if got[0].Sampling.Temperature == nil || *got[0].Sampling.Temperature != 0.7 {
		t.Errorf("model-a should inherit chat.default sampling, got %+v", got[0].Sampling)
	}
	if got[0].NumCtx != 32768 || got[1].NumCtx != 32768 {
		t.Errorf("projected context = %d/%d, want 32768", got[0].NumCtx, got[1].NumCtx)
	}
	if got[1].MaxOutput != 2048 {
		t.Errorf("model-d max output = %d, want 2048", got[1].MaxOutput)
	}
}

func TestParseAuthorizedLocalModelsOmitsDeniedAndUnknownRights(t *testing.T) {
	raw := []byte(`{"roles":[
	  {"role":"code.local","model":"model-allowed","preference":10,"required_capabilities":["code","tools"],"capabilities":["chat","generate","tools"],"context_window_tokens":8192,"rights_decision":{"status":"allowed","use":"local_inference"}},
	  {"role":"code.denied","model":"model-denied","preference":20,"required_capabilities":["code","tools"],"capabilities":["chat","generate","tools"],"context_window_tokens":8192,"rights_decision":{"status":"denied","use":"local_inference"}},
	  {"role":"code.unknown","model":"model-unknown","preference":30,"required_capabilities":["code","tools"],"capabilities":["chat","generate","tools"],"context_window_tokens":8192,"rights_decision":{"status":"unknown","use":"local_inference"}}
	]}`)
	got, err := parseLocalModelsWithRights(raw, []string{"model-allowed", "model-denied", "model-unknown"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Model != "model-allowed" {
		t.Fatalf("authorized local models = %+v, want only model-allowed", got)
	}
	missing := []byte(`{"roles":[{"role":"code.local","model":"model-a","required_capabilities":["code","tools"],"capabilities":["chat","tools"]}]}`)
	if _, err := parseLocalModelsWithRights(missing, []string{"model-a"}, true); err == nil {
		t.Fatal("missing rights decision must fail closed")
	}
}

func TestRender_CapsProjectedContext(t *testing.T) {
	op := sampleOllama()
	op.ExtraModels = []LocalModel{{Model: "chat:9b", NumCtx: 262144}}
	out, err := Render(nil, Inputs{Provider: "openrouter", ChatModel: "x", CompletionModel: "x", Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	entry := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)["chat:9b"].(map[string]any)
	if entry["limit"].(map[string]any)["context"].(float64) != maxProjectedContext {
		t.Errorf("projected context not capped: %v", entry["limit"])
	}
}

func TestRender_ProjectsLocalModelsWithoutInstalledCodeDefault(t *testing.T) {
	op := &OllamaProvider{
		BaseURL:     "http://localhost:11434/api",
		NumCtx:      8192,
		ExtraModels: []LocalModel{{Model: "huihui_ai/granite4.1-abliterated:8b", NumCtx: 20480}},
	}
	out, err := Render(nil, Inputs{Ollama: op})
	if err != nil {
		t.Fatal(err)
	}
	models := parse(t, out)["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["huihui_ai/granite4.1-abliterated:8b"]; !ok {
		t.Fatalf("installed local chat model not projected: %v", models)
	}
	if _, ok := models[""]; ok {
		t.Fatalf("empty default model must not be projected: %v", models)
	}
}

func TestSelectOllamaModelRequiresProjectedCatalogAndPreservesOtherConfig(t *testing.T) {
	existing := []byte(`{"model":"openrouter/paid","small_model":"openrouter/cheap","permission":{"bash":{"git push*":"deny"}},"custom":{"keep":true},"provider":{"ollama":{"models":{"huihui_ai/granite4.1-abliterated:8b":{"name":"Granite abliterated"}}}}}`)
	out, err := SelectOllamaModel(existing, "huihui_ai/granite4.1-abliterated:8b")
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	want := "ollama/huihui_ai/granite4.1-abliterated:8b"
	if m["model"] != want || m["small_model"] != want {
		t.Fatalf("active models=%v/%v, want %q", m["model"], m["small_model"], want)
	}
	if m["custom"].(map[string]any)["keep"] != true || m["permission"].(map[string]any)["bash"].(map[string]any)["git push*"] != "deny" {
		t.Fatalf("unmanaged config was not preserved: %v", m)
	}
	if _, err := SelectOllamaModel(out, "unknown:latest"); err == nil {
		t.Fatal("unknown/unprojected model must not be activated")
	}
}

type listingResolver struct {
	fakeResolver
	extras []LocalModel
}

func TestEnsure_PromotesAdmittedLocalModelWhenCodingRoleIsUnavailable(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   DefaultDefaults(func(string) string { return "" }),
		Resolver: listingResolver{
			fakeResolver: fakeResolver{installed: []string{"huihui_ai/granite4.1-abliterated:8b"}, roleErr: errors.New("code.local is not installed")},
			extras:       []LocalModel{{Model: "huihui_ai/granite4.1-abliterated:8b", NumCtx: 20480}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	models := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["huihui_ai/granite4.1-abliterated:8b"]; !ok {
		t.Fatalf("eligible installed model is missing from provider catalog: %v", models)
	}
	if m["model"] != "ollama/huihui_ai/granite4.1-abliterated:8b" {
		t.Fatalf("admitted local model must become the default rather than a bare picker entry: %v", m["model"])
	}
	agent := m["agent"].(map[string]any)["local"].(map[string]any)
	if agent["model"] != "ollama/huihui_ai/granite4.1-abliterated:8b" || m["default_agent"] != "local" {
		t.Fatalf("local model was not bound to the compact agent: agent=%v default=%v", agent, m["default_agent"])
	}
}

func TestEnsure_ExplicitSelectedModelWinsOverLocalRoleDefault(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	defaults := DefaultDefaults(func(string) string { return "" })
	defaults.ProviderPreference = "ollama"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath: path,
		Defaults:   defaults,
		Resolver: listingResolver{
			fakeResolver: fakeResolver{installed: []string{"gemma4:12b", "target:8b"}, role: RoleResolution{Model: "gemma4:12b"}},
			extras:       []LocalModel{{Model: "target:8b"}},
		},
		SelectedOllamaModel: "target:8b",
		AdmitOllamaModel:    func(string) (bool, string) { return true, "" },
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "ollama/target:8b" || m["small_model"] != "ollama/target:8b" {
		t.Fatalf("explicit selection was replaced by the policy default: %v/%v", m["model"], m["small_model"])
	}
	agent := m["agent"].(map[string]any)["local"].(map[string]any)
	if agent["model"] != "ollama/target:8b" {
		t.Fatalf("compact agent bound to %v, want the explicitly selected model", agent["model"])
	}
}

func (r listingResolver) LocalModels(context.Context, []string) ([]LocalModel, error) {
	return r.extras, nil
}

func TestEnsure_DoesNotExposeLocalModelsWhileCloudDefaultIsActive(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver: listingResolver{
			fakeResolver: fakeResolver{installed: []string{"gemma4:12b", "chat:9b"}, role: RoleResolution{Model: "gemma4:12b"}},
			extras:       []LocalModel{{Model: "chat:9b", MaxOutput: 2048, Sampling: Sampling{Temperature: fptr(0.7)}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	models := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if len(models) != 0 {
		t.Fatalf("a cloud-default config must not expose local models to the build agent: %v", models)
	}
	if _, ok := m["agent"]; ok {
		t.Fatalf("a cloud-default config must not project a local agent: %v", m["agent"])
	}
}

func TestEnsure_ProjectionFailureIsNonFatal(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       failingLister{fakeResolver: fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}}},
	})
	if err != nil {
		t.Fatalf("projection failure must not fail ensure: %v", err)
	}
	if _, ok := parse(t, mustRead(t, path))["provider"].(map[string]any)["ollama"]; !ok {
		t.Error("ollama block should still be written")
	}
}

type failingLister struct{ fakeResolver }

func (f failingLister) LocalModels(context.Context, []string) ([]LocalModel, error) {
	return nil, errors.New("policy unavailable")
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := readFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestEnsure_CloudProviderDoesNotExposeLocalModelToBuildAgent(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "openrouter/deepseek/deepseek-v4-flash" {
		t.Errorf("cloud provider should stay active, got %v", m["model"])
	}
	models := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if len(models) != 0 {
		t.Errorf("a cloud-default config must not expose local models to the build agent: %v", models)
	}
	if _, ok := models["deepseek-v4.1-flash"]; ok {
		t.Errorf("cloud model must not be advertised as a local Ollama model: %v", models)
	}
}

func TestEnsure_OpenCodeGoDoesNotExposeLocalModelToBuildAgent(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:         path,
		Defaults:           DefaultDefaults(func(string) string { return "" }),
		HaveOpenCodeGo:     true,
		RunnerDefaultModel: func(context.Context, string) (string, error) { return "opencode-go/deepseek-v4.1-flash", nil },
		Resolver:           fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "opencode-go/deepseek-v4.1-flash" {
		t.Errorf("OpenCode Go should stay active, got %v", m["model"])
	}
	models := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if len(models) != 0 {
		t.Errorf("a Go-default config must not expose local models to the build agent: %v", models)
	}
}

func TestRender_OpenAICompatibleProviderBlocks(t *testing.T) {
	out, err := Render(nil, Inputs{
		Provider: "orcarouter", ChatModel: "openai/gpt-4o-mini", CompletionModel: "openai/gpt-4o-mini", Repoint: true,
		OpenAIProviders: []OpenAIProvider{
			{ID: "orcarouter", Name: "OrcaRouter", NPM: "@ai-sdk/openai-compatible", BaseURL: "https://api.orcarouter.ai/v1", Models: []ProviderModel{{ID: "openai/gpt-4o-mini", Name: "GPT-4o mini"}}},
			{ID: "abliteration", Name: "Abliteration", NPM: "@ai-sdk/openai-compatible", BaseURL: "https://api.abliteration.ai/v1", Models: []ProviderModel{{ID: "abliterated-model", Name: "Abliterated Model"}, {ID: "abliterated-model-large", Name: "Abliterated Large"}}},
			{ID: "subq", Name: "SubQ", NPM: "@ai-sdk/openai-compatible", BaseURL: "https://api.subq.ai/v1", Models: []ProviderModel{{ID: "subq-savant-1.4", Name: "SubQ Savant 1.4", ContextWindow: 4000000}}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	providers := m["provider"].(map[string]any)
	for _, id := range []string{"orcarouter", "abliteration", "subq"} {
		block := providers[id].(map[string]any)
		if block["npm"] != "@ai-sdk/openai-compatible" {
			t.Errorf("%s npm = %v", id, block["npm"])
		}
		if block["options"].(map[string]any)["baseURL"] == "" {
			t.Errorf("%s baseURL missing", id)
		}
		models := block["models"].(map[string]any)
		if len(models) == 0 {
			t.Errorf("%s models missing", id)
		}
		for _, entry := range models {
			if entry.(map[string]any)["name"] == nil {
				t.Errorf("%s model has no provider name: %v", id, entry)
			}
		}
	}
	if m["model"] != "orcarouter/openai/gpt-4o-mini" {
		t.Errorf("model = %v", m["model"])
	}
}

func testLocalAgent() LocalAgent {
	contract, err := harnesscontract.Load("")
	if err != nil {
		panic(err)
	}
	profile, ok := contract.AgentProfile("local-compact")
	if !ok {
		panic("local-compact profile missing")
	}
	return LocalAgent{
		Model:       "ollama/gemma4:12b",
		Description: profile.Description,
		Mode:        profile.Mode,
		Prompt:      profile.Prompt,
		Steps:       profile.Steps,
		Tools:       profile.Tools,
	}
}

func TestEnsure_DeniedLocalModelNeverBecomesTheAgentDefault(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver:       listingResolver{fakeResolver: fakeResolver{installed: []string{"unmeasured:8b"}, role: RoleResolution{Model: "unmeasured:8b"}}},
		AdmitOllamaModel: func(model string) (bool, string) {
			return false, "probe suite has not run"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "openrouter/deepseek/deepseek-v4-flash" {
		t.Fatalf("unadmitted local model became the default: %v", m["model"])
	}
	if _, ok := m["default_agent"]; ok {
		t.Fatalf("unadmitted local model projected a compact agent: %v", m["default_agent"])
	}
}

func TestEnsure_FiltersUnadmittedPickerModels(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	defaults := DefaultDefaults(func(string) string { return "" })
	defaults.ProviderPreference = "ollama"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       defaults,
		HaveOpenRouter: true,
		Resolver: listingResolver{
			fakeResolver: fakeResolver{installed: []string{"measured:12b", "unmeasured:8b"}, role: RoleResolution{Model: "measured:12b"}},
			extras: []LocalModel{
				{Model: "measured:12b"},
				{Model: "unmeasured:8b"},
			},
		},
		AdmitOllamaModel: func(model string) (bool, string) {
			if model == "measured:12b" {
				return true, ""
			}
			return false, "no evidence"
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	models := parse(t, mustRead(t, path))["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["measured:12b"]; !ok {
		t.Fatalf("admitted model missing: %v", models)
	}
	if _, ok := models["unmeasured:8b"]; ok {
		t.Fatalf("unadmitted model leaked into the picker: %v", models)
	}
}

func TestRender_PrunesLegacyChatAgentProjection(t *testing.T) {
	existing := []byte(`{"agents":{"chat-uncensored":{"description":"Chat-only projection for chat.uncensored (m)","permissions":[{"action":"*","resource":"*","effect":"deny"}]},"operator":{"mode":"subagent"}}}`)
	out, err := Render(existing, Inputs{Provider: "openrouter", ChatModel: "x", CompletionModel: "x"})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	agents, _ := m["agents"].(map[string]any)
	if _, ok := agents["chat-uncensored"]; ok {
		t.Fatalf("legacy chat-only agent survived: %v", agents)
	}
	if agents["operator"] == nil {
		t.Fatalf("operator agent was removed: %v", agents)
	}
}

func TestParseLocalModelsExcludesChatRolesEvenWhenTheModelDeclaresTools(t *testing.T) {
	// The observed failure: a chat role whose model advertises the tools
	// capability was projected as an agent model because the projection read
	// model capabilities instead of the role's required capabilities.
	raw := []byte(`{"roles":[
	  {"role":"chat.uncensored","model":"granite:8b","preference":60,"required_capabilities":["generate","chat","summarize"],"capabilities":["generate","chat","summarize","tools"],"context_window_tokens":20480},
	  {"role":"code.local","model":"gemma:12b","preference":70,"required_capabilities":["generate","code","tools"],"capabilities":["generate","chat","code","tools"],"context_window_tokens":16384}
	]}`)
	got, err := parseLocalModels(raw, []string{"granite:8b", "gemma:12b"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Model != "gemma:12b" {
		t.Fatalf("projected models = %+v, want only the tool-requiring role model", got)
	}
}

func TestEnsureCheckReportsDriftWithoutWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	opts := EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenRouter: true,
		Resolver: fakeResolver{
			installed: []string{"gemma4:12b"},
			role:      RoleResolution{Model: "gemma4:12b"},
		},
	}
	if changed, err := Ensure(context.Background(), opts); err != nil || !changed {
		t.Fatalf("seed ensure changed=%v err=%v", changed, err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	check := opts
	check.Check = true
	if changed, err := Ensure(context.Background(), check); err != nil || changed {
		t.Fatalf("current config check changed=%v err=%v", changed, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Fatal("check must not modify the config")
	}

	var document map[string]any
	if err := json.Unmarshal(before, &document); err != nil {
		t.Fatal(err)
	}
	document["provider"] = map[string]any{}
	stale, _ := json.MarshalIndent(document, "", "  ")
	if err := os.WriteFile(path, stale, 0o600); err != nil {
		t.Fatal(err)
	}
	if changed, err := Ensure(context.Background(), check); !changed || !errors.Is(err, ErrConfigDrift) {
		t.Fatalf("drift check changed=%v err=%v", changed, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(stale) {
		t.Fatal("drift check must leave the stale file untouched")
	}
}

func TestEnsureOpenCodeGoDefaultResolvesFromRunnerPolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	called := ""
	changed, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenCodeGo: true,
		RunnerDefaultModel: func(_ context.Context, role string) (string, error) {
			called = role
			return "opencode-go/policy-selected-model", nil
		},
		Resolver: fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil || !changed {
		t.Fatalf("changed=%v err=%v", changed, err)
	}
	if called != "code.flatrate" {
		t.Fatalf("resolved role = %q", called)
	}
	document := parse(t, mustRead(t, path))
	if document["model"] != "opencode-go/policy-selected-model" {
		t.Fatalf("model = %v", document["model"])
	}
}

func TestEnsureOpenCodeGoDefaultFallsBackWhenPolicyIsUnavailable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "opencode.json")
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenCodeGo: true,
		RunnerDefaultModel: func(context.Context, string) (string, error) {
			return "", errors.New("policy unavailable")
		},
		Resolver: fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	document := parse(t, mustRead(t, path))
	if document["model"] != "opencode-go/"+fallbackGoDefaultModel {
		t.Fatalf("model = %v", document["model"])
	}
}
