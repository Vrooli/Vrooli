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

func TestRender_MigrateLegacy(t *testing.T) {
	existing := []byte(`{"model":"openrouter/qwen/qwen3-coder","small_model":"openrouter/qwen3-coder"}`)
	out, err := Render(existing, Inputs{
		MigrateLegacy: true,
		LegacyTargets: []string{"openrouter/qwen3-coder", "openrouter/qwen/qwen3-coder"},
		LegacyChat:    "openrouter/deepseek/deepseek-v4-flash",
		LegacySmall:   "openrouter/deepseek/deepseek-v4-flash",
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, out)
	if m["model"] != "openrouter/deepseek/deepseek-v4-flash" || m["small_model"] != "openrouter/deepseek/deepseek-v4-flash" {
		t.Errorf("legacy not migrated: model=%v small=%v", m["model"], m["small_model"])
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
	if _, ok := entry["options"]; ok {
		t.Errorf("provider options must be omitted when no sampling is pinned: %v", entry)
	}
	if entry["limit"].(map[string]any)["context"].(float64) != 16384 {
		t.Errorf("context budget lost: %v", entry)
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
	if _, err := resolver.LocalChatRoleEligible(context.Background(), "current:8b"); err == nil {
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
	  {"role":"chat.default","model":"model-a","preference":30,"capabilities":["generate","chat","summarize"],"context_window_tokens":32768,"sampling":{"temperature":0.7,"top_p":0.95,"has_temperature":true,"has_top_p":true}},
	  {"role":"summarize.default","model":"model-a","preference":40,"capabilities":["generate","chat"],"context_window_tokens":32768,"sampling":{"temperature":0.3,"has_temperature":true}},
	  {"role":"embedding.default","model":"model-b","preference":10,"capabilities":["embedding"],"context_window_tokens":8192},
	  {"role":"chat.missing","model":"model-c","preference":20,"capabilities":["chat"],"context_window_tokens":32768},
	  {"role":"chat.uncensored","model":"model-d","preference":80,"capabilities":["generate","chat"],"context_window_tokens":32768,"max_tokens":2048,"sampling":{"temperature":0.7,"has_temperature":true}}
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
	  {"role":"chat.default","model":"model-allowed","preference":10,"capabilities":["chat","generate"],"context_window_tokens":8192,"rights_decision":{"status":"allowed","use":"local_inference"}},
	  {"role":"chat.denied","model":"model-denied","preference":20,"capabilities":["chat","generate"],"context_window_tokens":8192,"rights_decision":{"status":"denied","use":"local_inference"}},
	  {"role":"chat.unknown","model":"model-unknown","preference":30,"capabilities":["chat","generate"],"context_window_tokens":8192,"rights_decision":{"status":"unknown","use":"local_inference"}}
	]}`)
	got, err := parseLocalModelsWithRights(raw, []string{"model-allowed", "model-denied", "model-unknown"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Model != "model-allowed" {
		t.Fatalf("authorized local models = %+v, want only model-allowed", got)
	}
	missing := []byte(`{"roles":[{"role":"chat.default","model":"model-a","capabilities":["chat"]}]}`)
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

func TestEnsure_ProjectsLocalChatModelWhenCodingRoleIsUnavailable(t *testing.T) {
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
	if _, ok := m["model"]; ok {
		t.Fatalf("explicit-only local model must not silently become the default: %v", m["model"])
	}
}

func (r listingResolver) LocalModels(context.Context, []string) ([]LocalModel, error) {
	return r.extras, nil
}

func TestEnsure_ProjectsPolicyModelsIntoProviderBlock(t *testing.T) {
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
	models := parse(t, mustRead(t, path))["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["chat:9b"]; !ok {
		t.Fatalf("policy model not projected into provider block: %v", models)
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

func TestEnsure_CloudProviderKeepsLocalModelInOllamaBlock(t *testing.T) {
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
	if _, ok := models["gemma4:12b"]; !ok {
		t.Errorf("local model missing from ollama block: %v", models)
	}
	if _, ok := models["deepseek-v4.1-flash"]; ok {
		t.Errorf("cloud model must not be advertised as a local Ollama model: %v", models)
	}
}

func TestEnsure_OpenCodeGoKeepsLocalModelInOllamaBlock(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/opencode.json"
	_, err := Ensure(context.Background(), EnsureOptions{
		ConfigPath:     path,
		Defaults:       DefaultDefaults(func(string) string { return "" }),
		HaveOpenCodeGo: true,
		Resolver:       fakeResolver{installed: []string{"gemma4:12b"}, role: RoleResolution{Model: "gemma4:12b"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, mustRead(t, path))
	if m["model"] != "opencode-go/deepseek-v4.1-flash" {
		t.Errorf("OpenCode Go should stay active, got %v", m["model"])
	}
	models := m["provider"].(map[string]any)["ollama"].(map[string]any)["models"].(map[string]any)
	if _, ok := models["gemma4:12b"]; !ok {
		t.Errorf("local model missing from ollama block: %v", models)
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
