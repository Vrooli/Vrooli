// Responsibility: per-process native harness model source configuration.
package cliutil

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/vrooli/cli-core/agentcatalog/harness"
	"github.com/vrooli/cli-core/harnesscontract"
)

// ModelSource describes a deliberate selection, not permission to spend. The
// credential issuer and inference door enforce the session's model and cap.
// SecretEnv names a credential supplied by the credential authority at spawn;
// neither this record nor the generated configuration contains the credential.
type ModelSource struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Model     string `json:"model,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	SecretEnv string `json:"secret_env,omitempty"`
	// ContextTokens and MaxOutputTokens are what a local model can hold and may
	// say in one turn. Zero means that its owner did not say.
	ContextTokens   int `json:"context_tokens,omitempty"`
	MaxOutputTokens int `json:"max_output_tokens,omitempty"`
}

const ModelSourceEnvironment = "VROOLI_MODEL_SOURCE"

// SupportsModelSource reports an implemented native adapter, not billing or
// supplier permission. Eligibility is still evaluated by the inference door.
func SupportsModelSource(runner string) bool {
	descriptor, ok := harness.Active().Lookup(runner)
	return ok && descriptor.ModelSourceProtocol != "" && descriptor.ModelSourceLimitation == ""
}

func modelSourceFromEnvironment(environment []string) (*ModelSource, error) {
	raw := environmentValue(environment, ModelSourceEnvironment)
	if raw == "" {
		return nil, nil
	}
	var source ModelSource
	if err := json.Unmarshal([]byte(raw), &source); err != nil {
		return nil, errors.New("invalid model source selection")
	}
	return &source, nil
}

// ResolveModelSource applies native per-process settings without writing the
// user's configuration. Subscription selection is deliberately an identity
// operation. Callers must obtain eligible sources from the route authority.
func ResolveModelSource(runner string, source ModelSource, args, environment []string) ([]string, []string, error) {
	if source.Kind == "subscription" {
		return args, environment, nil
	}
	if source.Kind != "own_key" && source.Kind != "local" && source.Kind != "vrooli_credits" {
		return nil, nil, errors.New("unknown model source kind")
	}
	if source.Model == "" || strings.ContainsAny(source.Model, "\r\n\x00") {
		return nil, nil, errors.New("model source requires a model")
	}
	base, err := url.Parse(source.BaseURL)
	if err != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
		return nil, nil, errors.New("model source requires a clean inference URL")
	}
	loopback := base.Hostname() == "localhost"
	if ip := net.ParseIP(base.Hostname()); ip != nil {
		loopback = ip.IsLoopback()
	}
	if base.Scheme != "https" && !(base.Scheme == "http" && loopback) {
		return nil, nil, errors.New("model source requires HTTPS or loopback HTTP")
	}
	if source.Kind != "local" && (source.SecretEnv == "" || environmentValue(environment, source.SecretEnv) == "") {
		return nil, nil, errors.New("model source credential is unavailable")
	}
	if !SupportsModelSource(runner) {
		return nil, nil, fmt.Errorf("%s has no qualified model source adapter", runner)
	}
	if source.SecretEnv != "" && !validSourceEnv(source.SecretEnv) {
		return nil, nil, errors.New("invalid model source credential reference")
	}
	// Copy before extending so a caller can reuse the original own-account launch.
	out := withoutNativeModelOverride(args)
	env := append([]string(nil), environment...)
	switch runner {
	case "opencode":
		options := map[string]any{"baseURL": strings.TrimRight(source.BaseURL, "/")}
		if source.SecretEnv != "" {
			options["apiKey"] = "{env:" + source.SecretEnv + "}"
		}
		model := map[string]any{"name": source.Model}
		settings := map[string]any{
			"model": "vrooli-source/" + source.Model,
			"provider": map[string]any{"vrooli-source": map[string]any{
				"npm": "@ai-sdk/openai-compatible", "name": source.ID,
				"options": options,
				"models":  map[string]any{source.Model: model},
			}},
		}
		if source.Kind == "local" {
			if err := openCodeLocalSession(source, settings, model); err != nil {
				return nil, nil, err
			}
		}
		config, err := json.Marshal(settings)
		if err != nil {
			return nil, nil, err
		}
		env = withEnvironmentValue(env, "OPENCODE_CONFIG_CONTENT", string(config))
		out = append(out, "--model", "vrooli-source/"+source.Model)
	case "codex":
		// JSON string quoting is compatible with TOML basic strings here and
		// prevents a URL or model from introducing another configuration key.
		quote := func(value string) string { encoded, _ := json.Marshal(value); return string(encoded) }
		out = append(out, "--model", source.Model, "-c", "model_provider=\"vrooli-source\"", "-c", "model="+quote(source.Model),
			"-c", "web_search=\"disabled\"",
			"-c", "model_providers.vrooli-source.name="+quote(source.ID),
			"-c", "model_providers.vrooli-source.base_url="+quote(strings.TrimRight(source.BaseURL, "/")),
			"-c", "model_providers.vrooli-source.wire_api=\"responses\"",
			"-c", "model_providers.vrooli-source.requires_openai_auth=false")
		if source.SecretEnv != "" {
			out = append(out, "-c", "model_providers.vrooli-source.env_key="+quote(source.SecretEnv))
		}
	case "grok":
		// Grok discovers custom models from an OpenAI-compatible endpoint and
		// routes inference to it. GROK_CONFIG supplies only the session default;
		// no user file is changed and the token never enters config.
		out = append(out, "--model", source.Model)
		env = withEnvironmentValue(env, "GROK_MODELS_BASE_URL", strings.TrimRight(source.BaseURL, "/"))
		config, err := json.Marshal(map[string]any{"models": map[string]any{"default": source.Model}})
		if err != nil {
			return nil, nil, err
		}
		env = withEnvironmentValue(env, "GROK_CONFIG", string(config))
		if source.SecretEnv != "" {
			// Grok validates its custom endpoint credential as an xAI-style key
			// before sending it. The door accepts this namespaced transport form
			// as an alias for the same scoped Vrooli session credential.
			env = withEnvironmentValue(env, "XAI_API_KEY", "xai-"+environmentValue(environment, source.SecretEnv))
		}
	case "claude-code":
		out = append(out, "--model", source.Model)
		env = withEnvironmentValue(env, "ANTHROPIC_BASE_URL", strings.TrimRight(source.BaseURL, "/"))
		env = withEnvironmentValue(env, "ANTHROPIC_API_KEY", environmentValue(environment, source.SecretEnv))
	case "antigravity", "agy":
		out = append(out, "--model", antigravityModelURI(source))
		env = antigravitySourceEnvironment(source, env)
	default:
		return nil, nil, fmt.Errorf("%s has no qualified model source adapter", runner)
	}
	return out, env, nil
}

// openCodeLocalSession fits a session to a local model's small window: the
// compact agent that the harness contract declares, and a bounded answer. A local
// server may ignore the newer name of that bound, so the older one goes along.
func openCodeLocalSession(source ModelSource, settings, model map[string]any) error {
	contract, err := harnesscontract.Load("")
	if err != nil {
		return fmt.Errorf("load the profile for local models: %w", err)
	}
	profile, ok := contract.AgentProfile("local-compact")
	if !ok {
		return errors.New("the harness contract declares no profile for local models")
	}
	agent := map[string]any{"description": profile.Description, "mode": profile.Mode, "prompt": profile.Prompt, "tools": profile.Tools, "model": settings["model"]}
	if profile.Steps > 0 {
		agent["steps"] = profile.Steps
	}
	settings["small_model"], settings["default_agent"], settings["agent"] = settings["model"], "local", map[string]any{"local": agent}
	if source.ContextTokens > 0 && source.MaxOutputTokens > 0 {
		model["limit"] = map[string]any{"context": source.ContextTokens, "output": source.MaxOutputTokens}
		model["options"] = map[string]any{"max_tokens": source.MaxOutputTokens}
	}
	return nil
}

func validSourceEnv(name string) bool {
	for i, ch := range name {
		if ch != '_' && (ch < 'A' || ch > 'Z') && (i == 0 || ch < '0' || ch > '9') {
			return false
		}
	}
	return name != ""
}

// An explicit source owns the model. Native -m/--model flags otherwise beat
// configuration overrides (notably Codex), routing a saved model by mistake.
func withoutNativeModelOverride(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out = append(out, args[i:]...)
			break
		}
		if arg == "-m" || arg == "--model" {
			if i+1 < len(args) {
				i++
			}
			continue
		}
		if strings.HasPrefix(arg, "--model=") || strings.HasPrefix(arg, "-m=") {
			continue
		}
		out = append(out, arg)
	}
	return out
}
