// Package config owns generation of the opencode.json the raw `opencode`
// binary reads (~/.config/opencode/opencode.json). It replaces the former
// nested-jq bash (`opencode::default_config_payload`, `ensure_config`,
// `ensure_ollama_provider`, `migrate_legacy_models`) with a typed builder.
//
// Two invariants the builder MUST hold:
//   - It preserves every key it does not manage byte-for-value — most
//     importantly `permission` (the governed bash map written by the
//     permissions adapter) and any operator/unknown keys.
//   - It is idempotent: rendering an already-current config yields the same
//     bytes, so callers only write on a real change.
//
// Model discovery and sampling are NOT decided here — they come from the
// Ollama probe SSOT (`resource-ollama models`/`policy`, see ensure.go). This
// package only assembles the document from concrete decisions.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/cliout"
)

// Managed top-level keys.
const (
	keySchema       = "$schema"
	keyModel        = "model"
	keySmallModel   = "small_model"
	keyInstructions = "instructions"
	keyProvider     = "provider"

	schemaURL        = "https://opencode.ai/config.json"
	ollamaProviderID = "ollama"
	ollamaNPM        = "ollama-ai-provider-v2"
	ollamaName       = "Ollama (local)"
	goProviderID     = "opencode-go"
	goNPM            = "@ai-sdk/openai-compatible"
	goName           = "OpenCode Go"
	goBaseURL        = "https://opencode.ai/zen/go/v1"

	orcaRouterProviderID = "orcarouter"
	orcaRouterNPM        = "@ai-sdk/openai-compatible"
	orcaRouterName       = "OrcaRouter"
	orcaRouterBaseURL    = "https://api.orcarouter.ai/v1"

	abliterationProviderID = "abliteration"
	abliterationNPM        = "@ai-sdk/openai-compatible"
	abliterationName       = "Abliteration"
	abliterationBaseURL    = "https://api.abliteration.ai/v1"

	subqProviderID = "subq"
	subqNPM        = "@ai-sdk/openai-compatible"
	subqName       = "SubQ"
	subqBaseURL    = "https://api.subq.ai/v1"

	// retiredOllamaModelSubstr is dropped from the provider block: its family
	// narrates tool calls as text instead of emitting structured tool_calls.
	retiredOllamaModelSubstr = "qwen2.5-coder"

	// maxProjectedContext caps a policy-declared model context when it is
	// projected into OpenCode, so a large policy value cannot force a local
	// runtime past the host-fit ceiling.
	maxProjectedContext = 32768
)

// Sampling carries the resolved, clamped sampling triple for the local model.
// A nil field means "not pinned" — the key is omitted and the model default
// applies.
type Sampling struct {
	Temperature *float64
	TopP        *float64
	TopK        *int
}

// OllamaProvider describes the local provider block to write when the daemon
// is reachable (or to migrate in place when a stale block already exists).
type OllamaProvider struct {
	BaseURL    string // full base URL including /api suffix
	ChatModel  string
	SmallModel string
	NumCtx     int
	Sampling   Sampling
	// PolicyModels lists identities owned by the current Ollama role policy,
	// including roles currently denied by rights. Replacing these entries on
	// each ensure prevents a revoked model from lingering in the picker.
	PolicyModels []string
	// ExtraModels are installed, policy-declared local models that should be
	// selectable in OpenCode's model picker even though they are not the
	// coding default. ensure.go derives them from the Ollama policy SSOT.
	ExtraModels []LocalModel
}

// LocalModel is one non-default local model projected into the provider block.
type LocalModel struct {
	Model     string
	NumCtx    int
	MaxOutput int
	Sampling  Sampling
}

// Inputs is the fully-decided render request (decisions made in ensure.go).
type GoProvider struct {
	BaseURL    string
	ChatModel  string
	SmallModel string
}

type Inputs struct {
	// Active model selection (provider/model). Empty Provider leaves model
	// management to the merge/repoint flags below.
	Provider        string
	ChatModel       string
	CompletionModel string

	// Repoint forces model/small_model onto Provider/*; otherwise absent
	// model/small_model are filled but existing values are preserved.
	Repoint bool

	// LegacyChatTarget/LegacyCompletionTarget migrate the retired
	// openrouter/qwen3-coder slugs to the current default when present.
	MigrateLegacy bool
	LegacyTargets []string // slugs to rewrite (e.g. openrouter/qwen3-coder, openrouter/qwen/qwen3-coder)
	LegacyChat    string
	LegacySmall   string

	// Ollama, when non-nil, writes/refreshes the local provider block.
	Ollama *OllamaProvider

	// Go, when non-nil, writes/refreshes the OpenCode Go provider block.
	Go *GoProvider

	// OpenAIProviders writes or refreshes additional OpenAI-compatible
	// provider blocks. This is the seam for OrcaRouter, abliteration, and any
	// future provider resource that speaks the OpenAI wire shape.
	OpenAIProviders []OpenAIProvider
}

// OpenAIProvider describes one OpenAI-compatible provider block in
// opencode.json.
type OpenAIProvider struct {
	ID      string
	Name    string
	NPM     string
	BaseURL string
	// Models names the provider's selectable models. OpenCode can discover a
	// built-in provider's catalog, but a custom OpenAI-compatible provider is
	// only usable for the model IDs declared here.
	Models []ProviderModel
}

// ProviderModel is one selectable model and the provider's own display name.
type ProviderModel struct {
	ID            string
	Name          string
	ContextWindow int
}

// Render produces the new opencode.json bytes from the existing file content
// (which may be empty/nil for a fresh config) and the decided inputs. It is
// pure and deterministic.
func Render(existing []byte, in Inputs) ([]byte, error) {
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if err := json.Unmarshal(existing, &top); err != nil {
			return nil, fmt.Errorf("parse existing opencode.json: %w", err)
		}
	}

	// $schema is always present.
	if _, ok := top[keySchema]; !ok {
		top[keySchema] = mustRaw(schemaURL)
	}
	// instructions defaults to ["AGENTS.md"] when absent.
	if _, ok := top[keyInstructions]; !ok {
		top[keyInstructions] = mustRaw([]string{"AGENTS.md"})
	}

	if in.MigrateLegacy {
		migrateLegacy(top, in)
	}

	// model / small_model management.
	if in.Provider != "" {
		desiredModel := in.Provider + "/" + in.ChatModel
		desiredSmall := in.Provider + "/" + in.CompletionModel
		if in.Repoint {
			top[keyModel] = mustRaw(desiredModel)
			top[keySmallModel] = mustRaw(desiredSmall)
		} else {
			if _, ok := top[keyModel]; !ok {
				top[keyModel] = mustRaw(desiredModel)
			}
			if _, ok := top[keySmallModel]; !ok {
				top[keySmallModel] = mustRaw(desiredSmall)
			}
		}
	}

	if in.Ollama != nil {
		if err := writeOllamaProvider(top, in.Ollama); err != nil {
			return nil, err
		}
	}

	if in.Go != nil {
		if err := writeGoProvider(top); err != nil {
			return nil, err
		}
	}

	for _, provider := range in.OpenAIProviders {
		if err := writeOpenAIProvider(top, provider); err != nil {
			return nil, err
		}
	}

	return marshalDoc(top)
}

func migrateLegacy(top map[string]json.RawMessage, in Inputs) {
	legacy := make(map[string]bool, len(in.LegacyTargets))
	for _, s := range in.LegacyTargets {
		legacy[s] = true
	}
	if cur := rawString(top[keyModel]); legacy[cur] && in.LegacyChat != "" {
		top[keyModel] = mustRaw(in.LegacyChat)
	}
	if cur := rawString(top[keySmallModel]); legacy[cur] && in.LegacySmall != "" {
		top[keySmallModel] = mustRaw(in.LegacySmall)
	}
}

// writeOllamaProvider merges the native local provider block into provider.ollama,
// preserving any other providers and dropping the retired model family.
func writeOllamaProvider(top map[string]json.RawMessage, op *OllamaProvider) error {
	providers := map[string]json.RawMessage{}
	if raw, ok := top[keyProvider]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &providers); err != nil {
			return fmt.Errorf("parse provider block: %w", err)
		}
	}

	// Existing ollama block (preserve unmanaged sub-keys / extra models).
	ollama := map[string]json.RawMessage{}
	if raw, ok := providers[ollamaProviderID]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &ollama); err != nil {
			return fmt.Errorf("parse ollama provider: %w", err)
		}
	}
	ollama["npm"] = mustRaw(ollamaNPM)
	ollama["name"] = mustRaw(ollamaName)

	// options.baseURL (preserve other options).
	opts := map[string]json.RawMessage{}
	if raw, ok := ollama["options"]; ok && len(raw) > 0 {
		_ = json.Unmarshal(raw, &opts)
	}
	opts["baseURL"] = mustRaw(op.BaseURL)
	ollama["options"] = mustRaw(opts)

	// models map: drop retired family, then set chat/small entries.
	modelsMap := map[string]json.RawMessage{}
	if raw, ok := ollama["models"]; ok && len(raw) > 0 {
		_ = json.Unmarshal(raw, &modelsMap)
	}
	for k := range modelsMap {
		if strings.Contains(k, retiredOllamaModelSubstr) {
			delete(modelsMap, k)
		}
	}
	for _, model := range op.PolicyModels {
		if model = strings.TrimSpace(model); model != "" {
			delete(modelsMap, model)
		}
	}
	entry := ollamaModelEntry(op.NumCtx, op.Sampling, 0)
	if model := strings.TrimSpace(op.ChatModel); model != "" {
		modelsMap[model] = entry
	}
	if op.SmallModel != "" {
		modelsMap[op.SmallModel] = entry
	}
	for _, extra := range op.ExtraModels {
		model := strings.TrimSpace(extra.Model)
		if model == "" || model == op.ChatModel || model == op.SmallModel {
			continue
		}
		numCtx := extra.NumCtx
		if numCtx <= 0 {
			numCtx = op.NumCtx
		}
		if numCtx > maxProjectedContext {
			numCtx = maxProjectedContext
		}
		generated := ollamaModelEntry(numCtx, extra.Sampling, extra.MaxOutput)
		modelsMap[model] = mergeModelEntry(modelsMap[model], generated)
	}
	ollama["models"] = mustRaw(modelsMap)

	providers[ollamaProviderID] = mustRaw(ollama)
	top[keyProvider] = mustRaw(providers)
	return nil
}

// SelectOllamaModel sets the active OpenCode model after verifying that the
// model is present in the resource-projected Ollama catalog. It preserves all
// unrelated config fields and does not add arbitrary model IDs to the provider.
func SelectOllamaModel(data []byte, model string) ([]byte, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return nil, fmt.Errorf("Ollama model reference must be non-empty")
	}
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &top); err != nil {
			return nil, fmt.Errorf("parse existing opencode.json: %w", err)
		}
	}
	var providers map[string]json.RawMessage
	if raw := top[keyProvider]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &providers); err != nil {
			return nil, fmt.Errorf("parse provider block: %w", err)
		}
	}
	var ollama map[string]json.RawMessage
	if raw := providers[ollamaProviderID]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &ollama); err != nil {
			return nil, fmt.Errorf("parse Ollama provider: %w", err)
		}
	}
	var models map[string]json.RawMessage
	if raw := ollama["models"]; len(raw) > 0 {
		if err := json.Unmarshal(raw, &models); err != nil {
			return nil, fmt.Errorf("parse Ollama model catalog: %w", err)
		}
	}
	if len(models[model]) == 0 {
		return nil, fmt.Errorf("Ollama model %q is not in the prepared OpenCode catalog; run config ensure after Ollama preparation", model)
	}
	top[keyModel] = mustRaw(ollamaProviderID + "/" + model)
	top[keySmallModel] = mustRaw(ollamaProviderID + "/" + model)
	return marshalDoc(top)
}

// SelectLocalLlamaCPPModel projects the pinned managed llama.cpp endpoint and
// model, then selects it in the same config write. It preserves sibling
// providers and permission settings and accepts only a loopback HTTP endpoint.
func SelectLocalLlamaCPPModel(data []byte, model, baseURL string, numCtx int) ([]byte, error) {
	model = strings.TrimSpace(model)
	if model == "" || strings.Contains(model, "/") {
		return nil, fmt.Errorf("local llama.cpp model id must be a non-empty unqualified model name")
	}
	if numCtx <= 0 || numCtx > maxProjectedContext {
		return nil, fmt.Errorf("local llama.cpp context must be between 1 and %d tokens", maxProjectedContext)
	}
	if err := validateLoopbackOpenAIBaseURL(baseURL); err != nil {
		return nil, err
	}
	top := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, &top); err != nil {
			return nil, fmt.Errorf("parse existing opencode.json: %w", err)
		}
	}
	if err := writeOpenAIProvider(top, OpenAIProvider{
		ID:      "llama-cpp",
		Name:    "llama.cpp (local)",
		NPM:     "@ai-sdk/openai-compatible",
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		Models:  []ProviderModel{{ID: model, Name: model, ContextWindow: numCtx}},
	}); err != nil {
		return nil, err
	}
	selection := "llama-cpp/" + model
	top[keyModel] = mustRaw(selection)
	top[keySmallModel] = mustRaw(selection)
	return marshalDoc(top)
}

func validateLoopbackOpenAIBaseURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() == "" {
		return fmt.Errorf("local llama.cpp base URL must be a loopback HTTP URL with an explicit port")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("local llama.cpp base URL port must be between 1 and 65535")
	}
	if ip := net.ParseIP(strings.Trim(u.Hostname(), "[]")); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("local llama.cpp base URL must use a loopback IP address")
	}
	return nil
}

// writeGoProvider writes or refreshes the OpenCode Go provider block.
func writeGoProvider(top map[string]json.RawMessage) error {
	return writeOpenAIProvider(top, OpenAIProvider{
		ID:      goProviderID,
		Name:    goName,
		NPM:     goNPM,
		BaseURL: goBaseURL,
	})
}

// writeOpenAIProvider writes or refreshes one OpenAI-compatible provider block,
// preserving unmanaged keys and sibling providers.
func writeOpenAIProvider(top map[string]json.RawMessage, provider OpenAIProvider) error {
	id := strings.TrimSpace(provider.ID)
	if id == "" {
		return fmt.Errorf("openai-compatible provider id is required")
	}
	providers := map[string]json.RawMessage{}
	if raw, ok := top[keyProvider]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &providers); err != nil {
			return fmt.Errorf("parse provider block: %w", err)
		}
	}

	block := map[string]json.RawMessage{}
	if raw, ok := providers[id]; ok && len(raw) > 0 {
		if err := json.Unmarshal(raw, &block); err != nil {
			return fmt.Errorf("parse %s provider: %w", id, err)
		}
	}
	if strings.TrimSpace(provider.NPM) != "" {
		block["npm"] = mustRaw(strings.TrimSpace(provider.NPM))
	}
	if strings.TrimSpace(provider.Name) != "" {
		block["name"] = mustRaw(strings.TrimSpace(provider.Name))
	}

	opts := map[string]json.RawMessage{}
	if raw, ok := block["options"]; ok && len(raw) > 0 {
		_ = json.Unmarshal(raw, &opts)
	}
	if strings.TrimSpace(provider.BaseURL) != "" {
		opts["baseURL"] = mustRaw(strings.TrimRight(strings.TrimSpace(provider.BaseURL), "/"))
	}
	block["options"] = mustRaw(opts)

	if len(provider.Models) > 0 {
		models := map[string]json.RawMessage{}
		if raw, ok := block["models"]; ok && len(raw) > 0 {
			_ = json.Unmarshal(raw, &models)
		}
		for _, model := range provider.Models {
			id := strings.TrimSpace(model.ID)
			if id == "" {
				continue
			}
			entry := map[string]any{}
			if name := strings.TrimSpace(model.Name); name != "" {
				entry["name"] = name
			}
			if model.ContextWindow > 0 {
				entry["limit"] = map[string]int{"context": model.ContextWindow}
			}
			models[id] = mustRaw(entry)
		}
		block["models"] = mustRaw(models)
	}

	providers[id] = mustRaw(block)
	top[keyProvider] = mustRaw(providers)
	return nil
}

// ollamaModelEntry builds one models[<model>] entry: nested
// options.options.{sampling} (the native provider reads
// providerOptions.ollama.options.*) plus a matching limit budget. It never
// writes runner load options such as the context size: resource-ollama's
// runtime profile applies them to every caller (and its activity edge strips
// caller copies), because a differing value restarts the shared runner.
func ollamaModelEntry(numCtx int, sampling Sampling, maxOutput int) json.RawMessage {
	inner := map[string]json.RawMessage{}
	if sampling.Temperature != nil {
		inner["temperature"] = mustRaw(*sampling.Temperature)
	}
	if sampling.TopP != nil {
		inner["top_p"] = mustRaw(*sampling.TopP)
	}
	if sampling.TopK != nil {
		inner["top_k"] = mustRaw(*sampling.TopK)
	}
	half := numCtx / 2
	if maxOutput <= 0 || maxOutput > half {
		maxOutput = half
	}
	if maxOutput < 1 {
		maxOutput = 1
	}
	entry := map[string]json.RawMessage{
		"limit": mustRaw(map[string]int{"context": numCtx, "output": maxOutput}),
	}
	if len(inner) > 0 {
		entry["options"] = mustRaw(map[string]json.RawMessage{"options": mustRaw(inner)})
	}
	return mustRaw(entry)
}

// mergeModelEntry preserves unmanaged keys (for example an operator-supplied
// display name) while replacing the fields this writer owns.
func mergeModelEntry(existing, generated json.RawMessage) json.RawMessage {
	if len(existing) == 0 {
		return generated
	}
	var merged map[string]json.RawMessage
	if err := json.Unmarshal(existing, &merged); err != nil {
		return generated
	}
	var generatedMap map[string]json.RawMessage
	if err := json.Unmarshal(generated, &generatedMap); err != nil {
		return generated
	}
	for key, value := range generatedMap {
		merged[key] = value
	}
	return mustRaw(merged)
}

// DefaultPayload renders a fresh config (no existing file). Mirrors the former
// opencode::default_config_payload plus the local provider block when ollama
// inputs are supplied.
func DefaultPayload(in Inputs) ([]byte, error) {
	return Render(nil, in)
}

// marshalDoc emits deterministic, uniformly-indented JSON (Go map marshaling
// sorts keys), with a trailing newline.
func marshalDoc(top map[string]json.RawMessage) ([]byte, error) {
	out, err := cliout.MarshalIndent(top)
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

func mustRaw(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		// All inputs here are JSON-encodable; a failure is a programmer error.
		panic(fmt.Sprintf("config: marshal %T: %v", v, err))
	}
	return b
}

func rawString(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return s
}
