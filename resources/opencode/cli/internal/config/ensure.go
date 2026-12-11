package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/vrooli/platform-go"
)

// Defaults carries the static config defaults formerly in config/defaults.sh.
type Defaults struct {
	CloudRole          string // openrouter policy role backing the cloud default (code.default)
	ChatModel          string // cloud default chat model (resolved from CloudRole when empty)
	CompletionModel    string // cloud default completion model (resolved from CloudRole when empty)
	GoDefaultRole      string // runner policy role backing the OpenCode Go default (code.flatrate)
	GoDefaultModel     string // explicit OpenCode Go model override; empty resolves from GoDefaultRole
	NumCtx             int    // per-model num_ctx for the local coder
	LocalRole          string // ollama policy role backing local coding (code.local)
	OrcaRouterRole     string // policy role used when OrcaRouter is selected explicitly
	AbliterationRole   string // policy role used when Abliteration is selected explicitly
	SubQRole           string // policy role used when SubQ is selected explicitly
	ProviderPreference string // explicit provider id (OPENCODE_PROVIDER), empty for the default tier order
}

// fallbackGoDefaultModel is used only when the runner policy cannot be read
// (for example, during a first install before the CLI is on PATH). It is not
// the source of truth: the role resolution is. Keeping a fallback prevents a
// bootstrap deadlock without reintroducing a second authority in normal use.
const fallbackGoDefaultModel = "deepseek-v4.1-flash"

// DefaultDefaults returns the built-in defaults, honoring the same env
// overrides as the legacy shell configuration.
func DefaultDefaults(getenv func(string) string) Defaults {
	if getenv == nil {
		getenv = os.Getenv
	}
	numCtx := 16384
	if v := strings.TrimSpace(getenv("OPENCODE_OLLAMA_NUM_CTX")); v != "" {
		if n, err := parseInt(v); err == nil && n > 0 {
			numCtx = n
		}
	}
	cloudRole := strings.TrimSpace(getenv("OPENCODE_DEFAULT_CHAT_ROLE"))
	if cloudRole == "" {
		cloudRole = "code.default"
	}
	goModel := strings.TrimSpace(getenv("OPENCODE_GO_DEFAULT_MODEL"))
	return Defaults{
		CloudRole:          cloudRole,
		GoDefaultRole:      "code.flatrate",
		GoDefaultModel:     goModel,
		NumCtx:             numCtx,
		LocalRole:          "code.local",
		OrcaRouterRole:     "code.default",
		AbliterationRole:   "research.unrestricted.default",
		SubQRole:           "code.default",
		ProviderPreference: strings.TrimSpace(getenv("OPENCODE_PROVIDER")),
	}
}

// RoleResolution is the local-role view the config writer needs from the SSOT.
type RoleResolution struct {
	Model    string
	NumCtx   int
	MaxOut   int
	Sampling Sampling
}

// Resolver is the injectable seam over the Ollama probe SSOT
// (`resource-ollama`). The config writer NEVER probes the daemon directly.
type Resolver interface {
	InstalledModels(ctx context.Context) ([]string, error)
	LocalRole(ctx context.Context, role string) (RoleResolution, error)
}

// LocalModelLister is an optional Resolver extension. When implemented, every
// installed model that serves a chat/generate policy role is projected into
// OpenCode's provider block, so the picker follows the Ollama policy instead
// of a hand-maintained list. Fakes and older resolvers simply omit it.
type LocalModelLister interface {
	LocalModels(ctx context.Context, installed []string) ([]LocalModel, error)
}

// LocalPolicyModelLister exposes identities owned by the current policy
// catalog so Ensure can remove entries whose roles or rights were retired.
type LocalPolicyModelLister interface {
	LocalPolicyModels(ctx context.Context) ([]string, error)
}

// LocalInferenceRightChecker evaluates one catalog model against current
// trusted context without requiring the Ollama daemon to be running.
type LocalInferenceRightChecker interface {
	LocalInferenceAllowed(ctx context.Context, model string) (bool, error)
}

// LocalChatRoleChecker confirms that a model remains assigned to at least one
// current chat/generate role, independent of runtime installation state.
type LocalChatRoleChecker interface {
	LocalChatRoleEligible(ctx context.Context, model string) (bool, error)
}

// Ollama's public activity edge owns port 11434. OpenCode must always use this
// loopback endpoint so inference cannot bypass live artifact-rights checks by
// inheriting an upstream OLLAMA_HOST value.
const ollamaActivityEdgeURL = "http://127.0.0.1:11434"

// ProviderModelCatalog lists the concrete models a hosted provider resource
// declares. A custom OpenAI-compatible provider must name its models in
// opencode.json; OpenCode only discovers catalogs for its built-in providers.
type ProviderModelCatalog func(ctx context.Context, providerID string) ([]ProviderModel, error)

// EnsureOptions configures Ensure.
type EnsureOptions struct {
	ConfigPath       string
	Defaults         Defaults
	HaveOpenCodeGo   bool
	HaveOpenRouter   bool
	HaveOrcaRouter   bool
	HaveAbliteration bool
	HaveSubQ         bool
	Resolver         Resolver
	ProviderModels   ProviderModelCatalog
	// RunnerDefaultModel resolves the runner policy's default model for a
	// semantic role. Nil uses the installed resource-opencode CLI.
	RunnerDefaultModel func(ctx context.Context, role string) (string, error)
	// SelectedOllamaModel commits an explicit local selection into the same
	// config write that projects its resource-owned model catalog.
	SelectedOllamaModel string
	// AdmitOllamaModel is the capability gate for local agent models. It must
	// return false when the model has not passed the harness probe suite. A
	// nil gate means the caller did not configure admission.
	AdmitOllamaModel func(model string) (bool, string)
	// Check verifies that the rendered projection matches the file without
	// writing anything. It is the drift gate CI and `harness audit` can run.
	Check bool
	Logf  func(format string, args ...any)
}

// ErrConfigDrift means the on-disk OpenCode config does not match the policy
// projection. The caller must run the writable ensure path.
var ErrConfigDrift = errors.New("opencode.json is not current")

// Ensure decides the provider (OpenCode Go → OpenRouter → local Ollama),
// renders opencode.json preserving the permission map and unknown keys,
// and writes only on a real change. Returns whether the file changed.
func Ensure(ctx context.Context, opts EnsureOptions) (bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	logf := opts.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	d := opts.Defaults

	// admitLocal is the capability gate. An unmeasured local model is not
	// exposed as an agent model, and cannot become the local default, even when
	// the policy names it. A nil gate means this caller did not configure one
	// (tests and older embedders); the production CLI always sets it.
	admitLocal := func(model string) (bool, string) {
		if opts.AdmitOllamaModel == nil || strings.TrimSpace(model) == "" {
			return true, ""
		}
		return opts.AdmitOllamaModel(model)
	}

	installed, listErr := opts.Resolver.InstalledModels(ctx)
	ollamaReachable := listErr == nil && len(installed) > 0
	localModel := ""
	localNumCtx := 0
	localMaxOut := 0
	var sampling Sampling
	var localRoleErr error
	if ollamaReachable {
		rr, err := opts.Resolver.LocalRole(ctx, d.LocalRole)
		if err != nil {
			localRoleErr = err
		} else if rr.Model == "" {
			localRoleErr = fmt.Errorf("policy returned an empty model")
		} else if !containsModel(installed, rr.Model) {
			localRoleErr = fmt.Errorf("policy model %q is not installed", rr.Model)
		} else if ok, reason := admitLocal(rr.Model); !ok {
			localRoleErr = fmt.Errorf("policy model %q is not admitted for agent work: %s", rr.Model, reason)
			logf("WARNING: %v", localRoleErr)
		} else {
			localModel = rr.Model
			localNumCtx = rr.NumCtx
			localMaxOut = rr.MaxOut
			sampling = rr.Sampling
		}
	}

	var extras []LocalModel
	if ollamaReachable {
		if lister, ok := opts.Resolver.(LocalModelLister); ok {
			models, err := lister.LocalModels(ctx, installed)
			if err != nil {
				logf("WARNING: could not project Ollama policy models into OpenCode config: %v", err)
			} else {
				for _, model := range models {
					if ok, reason := admitLocal(model.Model); !ok {
						logf("WARNING: not exposing local model %q to agent selection: %s", model.Model, reason)
						continue
					}
					extras = append(extras, model)
				}
			}
		}
	}
	var policyModels []string
	if lister, ok := opts.Resolver.(LocalPolicyModelLister); ok {
		models, err := lister.LocalPolicyModels(ctx)
		if err != nil {
			if ollamaReachable {
				return false, fmt.Errorf("resolve Ollama policy model identities for picker reconciliation: %w", err)
			}
			logf("WARNING: could not reconcile Ollama policy models while its daemon is unavailable: %v", err)
		} else {
			policyModels = models
		}
	}

	var (
		provider        string
		chatModel       string
		completionModel string
		useOllama       bool
		useOpenCodeGo   bool
		useOpenRouter   bool
		useOrcaRouter   bool
		useAbliteration bool
		useSubQ         bool
	)

	// An explicit local selection is a decision, not a hint. It must win over the
	// cloud tier order so the same write projects the compact local agent that
	// owns the measured tool surface. Without this, selecting a local model from
	// a cloud-default config left OpenCode's full `build` agent active, exposing
	// `execute` and `experimental_image_generate` to a model measured on six
	// tools.
	if selected := strings.TrimSpace(opts.SelectedOllamaModel); selected != "" && !explicitNonOllamaPreference(d.ProviderPreference) {
		if !ollamaReachable {
			return false, fmt.Errorf("select local model %q: Ollama is not reachable", selected)
		}
		if containsModel(installed, selected) {
			if ok, reason := admitLocal(selected); !ok {
				return false, fmt.Errorf("select local model %q: %s", selected, reason)
			}
			useOllama = true
			provider = ollamaProviderID
			chatModel = selected
			completionModel = selected
			logf("Selected local Ollama model (provider=%s, model=%s)", provider, chatModel)
		}
	}

	// Explicit operator preference wins over the default tier order. The
	// provider must still have a usable key; otherwise the default order runs
	// and the warning explains why the preference was ignored.
	pref := strings.ToLower(strings.TrimSpace(d.ProviderPreference))
	switch pref {
	case ollamaProviderID:
		// An explicit local preference must win over the cloud tier order.
		// Without this case OPENCODE_PROVIDER=ollama was silently ignored and a
		// provisioned local model could not be made the default at all. When the
		// operator already selected a specific model, that choice wins over the
		// policy's default role.
		switch {
		case useOllama && chatModel != "":
			logf("Kept explicitly selected local Ollama model (provider=%s, model=%s)", provider, chatModel)
		case ollamaReachable && localModel != "":
			useOllama = true
			provider = ollamaProviderID
			chatModel = localModel
			completionModel = localModel
			logf("Selected local Ollama by OPENCODE_PROVIDER (provider=%s, model=%s)", provider, chatModel)
		default:
			logf("WARNING: OPENCODE_PROVIDER=%s requested but no installed local role %q is available", ollamaProviderID, d.LocalRole)
		}
	default:
		// The hosted OpenAI-compatible providers differ only in identity and
		// credential, so they are one table rather than three near-identical
		// branches. An unknown preference still falls through to the tier order.
		hosted := map[string]struct {
			label     string
			resource  string
			role      string
			env       string
			available bool
			use       *bool
		}{
			orcaRouterProviderID:   {"OrcaRouter", "resource-orcarouter", d.OrcaRouterRole, "ORCAROUTER_API_KEY", opts.HaveOrcaRouter, &useOrcaRouter},
			abliterationProviderID: {"Abliteration", "resource-abliteration", d.AbliterationRole, "ABLIT_KEY", opts.HaveAbliteration, &useAbliteration},
			subqProviderID:         {"SubQ", "resource-subq", d.SubQRole, "SUBQ_API_KEY", opts.HaveSubQ, &useSubQ},
		}
		choice, ok := hosted[pref]
		if !ok {
			break
		}
		if !choice.available {
			logf("WARNING: OPENCODE_PROVIDER=%s requested but %s is not configured", pref, choice.env)
			break
		}
		model, err := resolveProviderRole(ctx, choice.resource, choice.role)
		if err != nil {
			return false, fmt.Errorf("resolve %s role %q: %w", choice.label, choice.role, err)
		}
		*choice.use = true
		provider = pref
		chatModel = model
		completionModel = model
		logf("Selected %s by OPENCODE_PROVIDER (provider=%s, model=%s)", choice.label, provider, chatModel)
	}

	// Tier 1: OpenCode Go subscription (cheapest, subscription-billed)
	if provider == "" && opts.HaveOpenCodeGo {
		useOpenCodeGo = true
		provider = goProviderID
		goModel := strings.TrimSpace(d.GoDefaultModel)
		if goModel == "" {
			resolved, err := resolveRunnerDefaultModel(ctx, opts, d.GoDefaultRole)
			if err != nil {
				logf("WARNING: could not resolve OpenCode Go default role %q: %v; using bootstrap fallback %s", d.GoDefaultRole, err, fallbackGoDefaultModel)
				goModel = fallbackGoDefaultModel
			} else {
				goModel = strings.TrimPrefix(resolved, goProviderID+"/")
			}
		}
		if goModel == "" {
			goModel = fallbackGoDefaultModel
		}
		chatModel = goModel
		completionModel = goModel
		logf("Selected OpenCode Go subscription (provider=%s, model=%s)", provider, chatModel)
	}

	// Tier 2: OpenRouter metered API (fallback when no Go key)
	if provider == "" && !useOpenCodeGo && opts.HaveOpenRouter {
		useOpenRouter = true
		if d.ChatModel == "" || d.CompletionModel == "" {
			role := strings.TrimSpace(d.CloudRole)
			if role == "" {
				role = "code.default"
			}
			model, err := resolveCloudModel(ctx, role)
			if err != nil {
				return false, fmt.Errorf("resolve OpenRouter cloud default model (role %q): %w", role, err)
			}
			if d.ChatModel == "" {
				d.ChatModel = model
			}
			if d.CompletionModel == "" {
				d.CompletionModel = model
			}
		}
		provider = "openrouter"
		chatModel = d.ChatModel
		completionModel = d.CompletionModel
		logf("Selected OpenRouter API (provider=%s, model=%s)", provider, chatModel)
	}

	// Tier 3: Local Ollama (fallback when no cloud credentials)
	if provider == "" && !useOpenCodeGo && !useOpenRouter && ollamaReachable {
		if localModel != "" {
			useOllama = true
			provider = ollamaProviderID
			chatModel = localModel
			completionModel = localModel
			logf("Self-healed to local Ollama (provider=%s, model=%s)", provider, chatModel)
		} else if localRoleErr != nil {
			if len(extras) == 0 {
				return false, fmt.Errorf("resolve local Ollama role %q: %w", d.LocalRole, localRoleErr)
			}
			// No cloud credential and no admitted coding role: promote the
			// first admitted local model rather than expose it as a bare
			// picker entry under an unmeasured agent.
			fallback := extras[0]
			localModel = fallback.Model
			localNumCtx = fallback.NumCtx
			localMaxOut = fallback.MaxOutput
			sampling = fallback.Sampling
			useOllama = true
			provider = ollamaProviderID
			chatModel = fallback.Model
			completionModel = fallback.Model
			logf("WARNING: local Ollama default role %q is unavailable: %v; using admitted local model %s with the compact agent", d.LocalRole, localRoleErr, fallback.Model)
		}
	}

	canonicalPath, err := CanonicalConfigPath(opts.ConfigPath)
	if err != nil {
		return false, err
	}
	unlock, err := LockConfig(ctx, canonicalPath)
	if err != nil {
		return false, err
	}
	defer unlock()
	opts.ConfigPath = canonicalPath
	currentPolicyModels := append([]string(nil), policyModels...)
	if _, ok := opts.Resolver.(LocalPolicyModelLister); ok {
		previousModels, readErr := readPolicyModelState(canonicalPath)
		if readErr != nil {
			return false, readErr
		}
		policyModels = mergeModelIDs(previousModels, currentPolicyModels)
	}
	existing, readErr := os.ReadFile(opts.ConfigPath)
	if readErr != nil && !os.IsNotExist(readErr) {
		return false, fmt.Errorf("read %s: %w", opts.ConfigPath, readErr)
	}
	freshFile := os.IsNotExist(readErr) || len(bytes.TrimSpace(existing)) == 0

	in := Inputs{
		Provider:        provider,
		ChatModel:       chatModel,
		CompletionModel: completionModel,
	}

	currentModel := currentModelOf(existing)
	currentProvider := ""
	if i := strings.Index(currentModel, "/"); i >= 0 {
		currentProvider = currentModel[:i]
	}
	localSelectionRejected := false
	if currentProvider == ollamaProviderID {
		selectedLocalModel := strings.TrimSpace(strings.TrimPrefix(currentModel, ollamaProviderID+"/"))
		available := selectedLocalModel != "" && (listErr != nil || containsModel(installed, selectedLocalModel))
		if checker, ok := opts.Resolver.(LocalInferenceRightChecker); ok && selectedLocalModel != "" {
			var rightsAllowed bool
			rightsAllowed, err = checker.LocalInferenceAllowed(ctx, selectedLocalModel)
			if err != nil {
				return false, fmt.Errorf("revalidate explicitly selected Ollama model %q: %w", selectedLocalModel, err)
			}
			available = available && rightsAllowed
			if roleChecker, ok := opts.Resolver.(LocalChatRoleChecker); ok {
				roleAllowed, roleErr := roleChecker.LocalChatRoleEligible(ctx, selectedLocalModel)
				if roleErr != nil {
					return false, fmt.Errorf("revalidate chat-role eligibility for explicitly selected Ollama model %q: %w", selectedLocalModel, roleErr)
				}
				available = available && roleAllowed
			} else {
				available = available && (selectedLocalModel == localModel || containsLocalModel(extras, selectedLocalModel))
			}
		} else {
			available = available && (selectedLocalModel == localModel || containsLocalModel(extras, selectedLocalModel) || listErr != nil)
		}
		if selectedLocalModel != "" {
			if ok, reason := admitLocal(selectedLocalModel); !ok {
				available = false
				logf("WARNING: the explicitly selected local model %q is not admitted for agent work: %s", selectedLocalModel, reason)
			}
		}
		if available && !explicitNonOllamaPreference(d.ProviderPreference) {
			// Preserve an explicit local choice when cloud credentials appear
			// later. The activity edge still authorizes every actual inference.
			provider = ollamaProviderID
			chatModel = selectedLocalModel
			completionModel = selectedLocalModel
			useOllama = true
			useOpenCodeGo = false
			useOpenRouter = false
			useOrcaRouter = false
			useAbliteration = false
			useSubQ = false
			logf("Preserving explicitly selected local Ollama model %s", selectedLocalModel)
		} else if !available {
			localSelectionRejected = true
		}
	}
	in.Provider = provider
	in.ChatModel = chatModel
	in.CompletionModel = completionModel

	if localSelectionRejected {
		if provider == "" {
			return false, fmt.Errorf("active Ollama model %q is no longer installed or locally authorized, and no eligible fallback is available", strings.TrimPrefix(currentModel, ollamaProviderID+"/"))
		}
		in.Repoint = true
	} else if freshFile {
		in.Repoint = true
	} else if useOllama && (currentProvider == "" || currentProvider == "openrouter" || currentProvider == goProviderID) {
		in.Repoint = true
	} else if useOpenCodeGo && currentProvider != goProviderID {
		in.Repoint = true
	} else if useOpenRouter && currentProvider != "openrouter" {
		in.Repoint = true
	} else if useOrcaRouter && currentProvider != orcaRouterProviderID {
		in.Repoint = true
	} else if useAbliteration && currentProvider != abliterationProviderID {
		in.Repoint = true
	} else if useSubQ && currentProvider != subqProviderID {
		in.Repoint = true
	}

	if useOpenCodeGo {
		in.EnableGo = true
	}
	addOpenAIProvider := func(provider OpenAIProvider) {
		if opts.ProviderModels != nil {
			models, err := opts.ProviderModels(ctx, provider.ID)
			if err != nil {
				logf("WARNING: could not list %s models for OpenCode: %v", provider.ID, err)
			} else {
				provider.Models = models
			}
		}
		in.OpenAIProviders = append(in.OpenAIProviders, provider)
	}
	if opts.HaveOrcaRouter {
		addOpenAIProvider(OpenAIProvider{
			ID:      orcaRouterProviderID,
			Name:    orcaRouterName,
			NPM:     orcaRouterNPM,
			BaseURL: orcaRouterBaseURL,
		})
	}
	if opts.HaveAbliteration {
		addOpenAIProvider(OpenAIProvider{
			ID:      abliterationProviderID,
			Name:    abliterationName,
			NPM:     abliterationNPM,
			BaseURL: abliterationBaseURL,
		})
	}
	if opts.HaveSubQ {
		addOpenAIProvider(OpenAIProvider{
			ID:      subqProviderID,
			Name:    subqName,
			NPM:     subqNPM,
			BaseURL: subqBaseURL,
		})
	}
	if !useOllama {
		// A local model is only safe in the managed compact agent that matches
		// its measured tool surface. Exposing it as an extra in a cloud-default
		// config lets the full `build` agent select it, which is the exact
		// tool-surface mismatch that produced invented tool calls.
		extras = nil
	}
	if (ollamaReachable && (localModel != "" || len(extras) > 0)) || len(policyModels) > 0 {
		numCtx := localNumCtx
		if numCtx <= 0 {
			numCtx = d.NumCtx
		}
		projectedChatModel := ""
		if useOllama {
			projectedChatModel = chatModel
		}
		in.Ollama = &OllamaProvider{
			BaseURL:      ollamaActivityEdgeURL + "/api",
			ChatModel:    projectedChatModel,
			SmallModel:   projectedChatModel,
			NumCtx:       numCtx,
			MaxOutput:    localMaxOut,
			Sampling:     sampling,
			PolicyModels: policyModels,
			ExtraModels:  extras,
		}
	}
	if useOllama && chatModel != "" {
		if ok, reason := admitLocal(chatModel); !ok {
			logf("WARNING: refusing to project a compact agent for unmeasured local model %q: %s", chatModel, reason)
		} else {
			profile, profileErr := LocalAgentProfile()
			if profileErr != nil {
				return false, profileErr
			}
			profile.Model = ollamaProviderID + "/" + chatModel
			in.LocalAgent = &profile
		}
	}

	rendered, err := Render(existing, in)
	if err != nil {
		return false, err
	}
	if selected := strings.TrimSpace(opts.SelectedOllamaModel); selected != "" {
		rendered, err = SelectOllamaModel(rendered, selected)
		if err != nil {
			return false, fmt.Errorf("select prepared Ollama model: %w", err)
		}
	}

	if !freshFile && bytes.Equal(normalize(existing), normalize(rendered)) {
		if opts.Check {
			return false, nil
		}
		if _, ok := opts.Resolver.(LocalPolicyModelLister); ok {
			if err := writePolicyModelState(ctx, canonicalPath, currentPolicyModels); err != nil {
				return false, err
			}
		}
		return false, nil
	}
	if opts.Check {
		return true, fmt.Errorf("%w: %s", ErrConfigDrift, opts.ConfigPath)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if _, ok := opts.Resolver.(LocalPolicyModelLister); ok {
		// Persist ownership before config projection. If the config write fails,
		// the next ensure still knows which entries it owns and must reconcile.
		if err := writePolicyModelState(ctx, canonicalPath, policyModels); err != nil {
			return false, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(opts.ConfigPath), 0o755); err != nil {
		return false, fmt.Errorf("mkdir config dir: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if err := WriteConfigAtomically(ctx, opts.ConfigPath, rendered); err != nil {
		return false, fmt.Errorf("write %s: %w", opts.ConfigPath, err)
	}
	if _, ok := opts.Resolver.(LocalPolicyModelLister); ok {
		if err := writePolicyModelState(ctx, canonicalPath, currentPolicyModels); err != nil {
			return false, err
		}
	}

	switch {
	case freshFile:
		logf("Created OpenCode config at %s (provider=%s)", opts.ConfigPath, provider)
	case useOpenCodeGo:
		logf("Switched to OpenCode Go subscription (provider=%s, model=%s)", provider, chatModel)
	case useOrcaRouter:
		logf("Using OrcaRouter provider (provider=%s, model=%s)", provider, chatModel)
	case useAbliteration:
		logf("Using Abliteration provider (provider=%s, model=%s)", provider, chatModel)
	case useSubQ:
		logf("Using SubQ provider (provider=%s, model=%s)", provider, chatModel)
	case useOllama:
		logf("Self-healed OpenCode model -> %s/%s (no cloud key; local Ollama reachable)", provider, chatModel)
	default:
		logf("Updated OpenCode config at %s", opts.ConfigPath)
	}

	if provider == "" {
		logf("WARNING: No usable provider credentials found. Set OPENCODE_GO_KEY, OPENROUTER_API_KEY, ORCAROUTER_API_KEY, ABLIT_KEY, or SUBQ_API_KEY, or ensure Ollama is running.")
	}
	return true, nil
}

func explicitNonOllamaPreference(preference string) bool {
	preference = strings.TrimSpace(preference)
	return preference != "" && !strings.EqualFold(preference, ollamaProviderID)
}

func containsLocalModel(models []LocalModel, target string) bool {
	for _, model := range models {
		if strings.TrimSpace(model.Model) == target {
			return true
		}
	}
	return false
}

// LockConfig serializes every OpenCode config read-modify-write operation
// across processes. Atomic rename protects readers from partial files; this
// lock prevents independent ensure and selection commands from losing updates.
func LockConfig(ctx context.Context, path string) (func(), error) {
	absPath, err := CanonicalConfigPath(path)
	if err != nil {
		return nil, err
	}
	unlock, err := platform.AcquireFileLockContext(ctx, absPath+".lock")
	if err != nil {
		return nil, fmt.Errorf("lock OpenCode config: %w", err)
	}
	return unlock, nil
}

// CanonicalConfigPath resolves parent-directory aliases and a leaf config
// symlink so every read-modify-write command derives the same lock and state
// paths for the same underlying file.
func CanonicalConfigPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("OpenCode config path is required")
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve OpenCode config path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return "", fmt.Errorf("create OpenCode config directory: %w", err)
	}
	canonicalDir, err := filepath.EvalSymlinks(filepath.Dir(absPath))
	if err != nil {
		return "", fmt.Errorf("resolve OpenCode config directory: %w", err)
	}
	canonicalPath := filepath.Join(canonicalDir, filepath.Base(absPath))
	info, err := os.Lstat(canonicalPath)
	if err == nil && info.Mode()&os.ModeSymlink != 0 {
		canonicalPath, err = filepath.EvalSymlinks(canonicalPath)
	}
	if err != nil && !os.IsNotExist(err) {
		return "", fmt.Errorf("resolve OpenCode config symlink: %w", err)
	}
	return canonicalPath, nil
}

// WriteConfigAtomically replaces the OpenCode config without dropping its file
// mode, symlink, or unrelated content. It checks cancellation immediately
// before the rename commit point.
func WriteConfigAtomically(ctx context.Context, path string, data []byte) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	mode := os.FileMode(0o644)
	if linkInfo, err := os.Lstat(path); err == nil && linkInfo.Mode()&os.ModeSymlink != 0 {
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return fmt.Errorf("resolve OpenCode config symlink: %w", err)
		}
		path = resolved
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("inspect OpenCode config path: %w", err)
	}
	if info, err := os.Stat(path); err == nil {
		mode = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect OpenCode config permissions: %w", err)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create OpenCode config directory: %w", err)
	}
	temp, err := os.CreateTemp(dir, ".opencode.json-*")
	if err != nil {
		return fmt.Errorf("create temporary OpenCode config: %w", err)
	}
	tempPath := temp.Name()
	defer os.Remove(tempPath)
	if err := temp.Chmod(mode); err != nil {
		temp.Close()
		return fmt.Errorf("set OpenCode config permissions: %w", err)
	}
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return fmt.Errorf("write temporary OpenCode config: %w", err)
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return fmt.Errorf("sync temporary OpenCode config: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close temporary OpenCode config: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.Rename(tempPath, path); err != nil {
		return fmt.Errorf("replace OpenCode config: %w", err)
	}
	if dirHandle, err := os.Open(dir); err == nil {
		defer dirHandle.Close()
		if err := dirHandle.Sync(); err != nil {
			return fmt.Errorf("sync OpenCode config directory: %w", err)
		}
	}
	return nil
}

// --- helpers ------------------------------------------------------------------

func currentModelOf(existing []byte) string {
	if len(bytes.TrimSpace(existing)) == 0 {
		return ""
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(existing, &top); err != nil {
		return ""
	}
	return rawString(top[keyModel])
}

func containsModel(installed []string, model string) bool {
	for _, m := range installed {
		if m == model || m == model+":latest" {
			return true
		}
	}
	return false
}

func normalize(data []byte) []byte {
	var v any
	if err := json.Unmarshal(data, &v); err != nil {
		return data
	}
	out, err := json.Marshal(v)
	if err != nil {
		return data
	}
	return out
}

func parseInt(s string) (int, error) {
	var n int
	_, err := fmt.Sscanf(s, "%d", &n)
	return n, err
}

// --- cloud model role resolver (execs the resource-openrouter SSOT) -----------

var resolveCloudModel = execResolveCloudModel

func execResolveCloudModel(ctx context.Context, role string) (string, error) {
	return resolveProviderRole(ctx, "resource-openrouter", role)
}

// resolveRunnerDefaultModel reads the runner policy's own default for a
// semantic role. This is how the OpenCode Go default stays single-source: a
// policy refresh changes the default without a code edit. The resolver is
// injectable so tests do not depend on an installed CLI.
func resolveRunnerDefaultModel(ctx context.Context, opts EnsureOptions, role string) (string, error) {
	role = strings.TrimSpace(role)
	if role == "" {
		return "", fmt.Errorf("runner default role is required")
	}
	if opts.RunnerDefaultModel != nil {
		return opts.RunnerDefaultModel(ctx, role)
	}
	return execRunnerDefaultModel(ctx, role)
}

func execRunnerDefaultModel(ctx context.Context, role string) (string, error) {
	out, err := exec.CommandContext(ctx, "resource-opencode", "policy", "resolve", "--role", role, "--json").Output()
	if err != nil {
		return "", fmt.Errorf("exec resource-opencode policy resolve --role %s: %w", role, err)
	}
	var response struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(out, &response); err != nil {
		return "", fmt.Errorf("parse resource-opencode role %q: %w", role, err)
	}
	model := strings.TrimSpace(response.Model)
	if model == "" {
		return "", fmt.Errorf("resource-opencode resolved an empty model for role %q", role)
	}
	return model, nil
}

// resolveProviderRole asks any provider resource for the concrete model behind
// a role. This is the generic seam new providers use; no provider id is baked
// into the resolution path.
func resolveProviderRole(ctx context.Context, bin, role string) (string, error) {
	role = strings.TrimSpace(role)
	if role == "" {
		return "", fmt.Errorf("%s role is required", bin)
	}
	out, err := exec.CommandContext(ctx, bin, "policy", "resolve", "--role", role, "--field", "model").Output()
	if err != nil {
		return "", fmt.Errorf("exec %s policy resolve --role %s --field model: %w", bin, role, err)
	}
	model := strings.TrimSpace(string(out))
	if model == "" {
		return "", fmt.Errorf("%s resolved an empty model for role %q", bin, role)
	}
	return model, nil
}

// --- default Resolver (execs the resource-ollama SSOT) ------------------------

// ExecResolver reads the Ollama policy through its CLI. It caches the role and
// model catalogs for the lifetime of one Ensure call: the local path used to
// execute `policy roles` and `policy models` several times per write, making a
// config prehook pay repeated subprocess costs for identical data.
type ExecResolver struct {
	Command string

	mu        sync.Mutex
	roles     *policyRolesPayload
	rolesErr  error
	models    *policyModelsPayload
	modelsErr error
}

// NewExecResolver returns a resolver whose catalog reads are cached per Ensure.
func NewExecResolver() *ExecResolver { return &ExecResolver{} }

func (r *ExecResolver) bin() string {
	if strings.TrimSpace(r.Command) != "" {
		return r.Command
	}
	return "resource-ollama"
}

func (r *ExecResolver) InstalledModels(ctx context.Context) ([]string, error) {
	out, err := exec.CommandContext(ctx, r.bin(), "models", "list", "--json").Output()
	if err != nil {
		return nil, err
	}
	var payload struct {
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &payload); err != nil {
		return nil, err
	}
	return payload.Models, nil
}

// policyCatalog runs one policy listing and decodes it. Both catalogs are
// cached per ensure, so a projection does not spawn one subprocess per role.
func (r *ExecResolver) policyCatalog(ctx context.Context, noun string, target any) error {
	out, err := exec.CommandContext(ctx, r.bin(), "policy", noun, "--require-local-inference", "--json").Output()
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes.TrimSpace(out), target)
}

// cachedPolicyCatalog memoizes one policy listing for the life of a resolver.
// A failed load is cached too: a missing policy should not spawn a subprocess
// for every role that asks.
func cachedPolicyCatalog[T any](r *ExecResolver, ctx context.Context, noun string, cached **T, cachedErr *error) (*T, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if *cached != nil || *cachedErr != nil {
		return *cached, *cachedErr
	}
	var payload T
	if err := r.policyCatalog(ctx, noun, &payload); err != nil {
		*cachedErr = err
		return nil, err
	}
	*cached = &payload
	return *cached, nil
}

func (r *ExecResolver) roleCatalog(ctx context.Context) (*policyRolesPayload, error) {
	return cachedPolicyCatalog(r, ctx, "roles", &r.roles, &r.rolesErr)
}

func (r *ExecResolver) modelCatalog(ctx context.Context) (*policyModelsPayload, error) {
	return cachedPolicyCatalog(r, ctx, "models", &r.models, &r.modelsErr)
}

func (r *ExecResolver) LocalRole(ctx context.Context, role string) (RoleResolution, error) {
	payload, err := r.roleCatalog(ctx)
	if err != nil {
		return RoleResolution{}, err
	}
	for _, candidate := range payload.Roles {
		if candidate.Role != role {
			continue
		}
		if candidate.RightsDecision == nil || !strings.EqualFold(strings.TrimSpace(candidate.RightsDecision.Status), "allowed") || !strings.EqualFold(strings.TrimSpace(candidate.RightsDecision.Use), "local_inference") {
			status := "missing"
			if candidate.RightsDecision != nil {
				status = candidate.RightsDecision.Status
			}
			return RoleResolution{}, fmt.Errorf("Ollama role %q local-inference rights are %s", role, status)
		}
		rr := RoleResolution{Model: candidate.Model, NumCtx: candidate.ContextWindowTokens}
		if candidate.MaxTokens != nil && *candidate.MaxTokens > 0 {
			rr.MaxOut = *candidate.MaxTokens
		}
		rr.Sampling = samplingFromPolicy(candidate.Sampling)
		return rr, nil
	}
	return RoleResolution{}, fmt.Errorf("Ollama policy did not return role %q", role)
}

// LocalModels projects the installed, policy-declared agent models so
// OpenCode's picker follows the Ollama policy rather than a manual list. A
// chat-only role is not an agent model and is never projected here.
func (r *ExecResolver) LocalModels(ctx context.Context, installed []string) ([]LocalModel, error) {
	payload, err := r.roleCatalog(ctx)
	if err != nil {
		return nil, err
	}
	return localModelsFromRoles(*payload, installed, true)
}

func (r *ExecResolver) LocalPolicyModels(ctx context.Context) ([]string, error) {
	payload, err := r.modelCatalog(ctx)
	if err != nil {
		return nil, err
	}
	models := make([]string, 0, len(payload.Models))
	for _, entry := range payload.Models {
		if model := strings.TrimSpace(entry.Model); model != "" {
			models = append(models, model)
		}
	}
	sort.Strings(models)
	return models, nil
}

func (r *ExecResolver) LocalInferenceAllowed(ctx context.Context, model string) (bool, error) {
	payload, err := r.modelCatalog(ctx)
	if err != nil {
		return false, err
	}
	for _, entry := range payload.Models {
		if strings.TrimSpace(entry.Model) != strings.TrimSpace(model) {
			continue
		}
		if entry.RightsDecision == nil {
			return false, fmt.Errorf("Ollama model %q has no local-inference rights decision", model)
		}
		return strings.EqualFold(strings.TrimSpace(entry.RightsDecision.Status), "allowed") && strings.EqualFold(strings.TrimSpace(entry.RightsDecision.Use), "local_inference"), nil
	}
	return false, fmt.Errorf("Ollama policy does not contain model %q", model)
}

func (r *ExecResolver) LocalChatRoleEligible(ctx context.Context, model string) (bool, error) {
	roles, err := r.roleCatalog(ctx)
	if err != nil {
		return false, err
	}
	models, err := r.modelCatalog(ctx)
	if err != nil {
		return false, err
	}
	modelCapabilities := make(map[string][]string, len(models.Models))
	modelPolicySHA := ""
	for _, entry := range models.Models {
		entrySHA := strings.TrimSpace(entry.PolicySHA256)
		if entrySHA == "" {
			return false, fmt.Errorf("Ollama policy model catalog has a model without a policy digest")
		}
		if modelPolicySHA == "" {
			modelPolicySHA = entrySHA
		} else if entrySHA != modelPolicySHA {
			return false, fmt.Errorf("Ollama policy model catalog has inconsistent policy digests")
		}
		if identity := strings.TrimSpace(entry.Model); identity != "" {
			modelCapabilities[identity] = entry.Capabilities
		}
	}
	if len(models.Models) == 0 {
		return false, fmt.Errorf("Ollama policy model catalog is empty")
	}
	for _, role := range roles.Roles {
		if strings.TrimSpace(role.PolicySHA256) == "" || strings.TrimSpace(role.PolicySHA256) != modelPolicySHA {
			return false, fmt.Errorf("Ollama policy role and model catalogs describe different policy revisions")
		}
	}
	capabilities := modelCapabilities[strings.TrimSpace(model)]
	if !servesChat(capabilities) {
		return false, nil
	}
	for _, role := range roles.Roles {
		if strings.TrimSpace(role.Model) == strings.TrimSpace(model) && servesChat(role.RequiredCapabilities) && satisfiesCapabilities(capabilities, role.RequiredCapabilities) {
			return true, nil
		}
		if servesChat(role.RequiredCapabilities) {
			for _, fallback := range role.Fallbacks {
				if strings.TrimSpace(fallback) == strings.TrimSpace(model) && satisfiesCapabilities(capabilities, role.RequiredCapabilities) {
					return true, nil
				}
			}
		}
	}
	return false, nil
}

func satisfiesCapabilities(modelCapabilities, requiredCapabilities []string) bool {
	available := make(map[string]struct{}, len(modelCapabilities))
	for _, capability := range modelCapabilities {
		available[strings.TrimSpace(capability)] = struct{}{}
	}
	for _, capability := range requiredCapabilities {
		required := strings.TrimSpace(capability)
		if required == "" {
			continue
		}
		if _, ok := available[required]; !ok {
			return false
		}
	}
	return true
}

type policyRolesPayload struct {
	Roles []policyRole `json:"roles"`
}

type policyRole struct {
	Role                 string   `json:"role"`
	Model                string   `json:"model"`
	Fallbacks            []string `json:"fallbacks"`
	RequiredCapabilities []string `json:"required_capabilities"`
	Preference           int      `json:"preference"`
	Capabilities         []string `json:"capabilities"`
	ContextWindowTokens  int      `json:"context_window_tokens"`
	MaxTokens            *int     `json:"max_tokens"`
	PolicySHA256         string   `json:"policy_sha256"`
	RightsDecision       *struct {
		Status string `json:"status"`
		Use    string `json:"use"`
	} `json:"rights_decision,omitempty"`
	Sampling *policySampling `json:"sampling"`
}

// policySampling is the policy's declared sampling stance. The Has* flags are
// load-bearing: a zero value means "not pinned", not "pin zero".
type policySampling struct {
	Temperature    float64 `json:"temperature"`
	TopP           float64 `json:"top_p"`
	TopK           int     `json:"top_k"`
	HasTemperature bool    `json:"has_temperature"`
	HasTopP        bool    `json:"has_top_p"`
	HasTopK        bool    `json:"has_top_k"`
}

// samplingFromPolicy copies only the pinned fields, so an unpinned control keeps
// the model default instead of being forced to zero.
func samplingFromPolicy(policy *policySampling) Sampling {
	var sampling Sampling
	if policy == nil {
		return sampling
	}
	if policy.HasTemperature {
		value := policy.Temperature
		sampling.Temperature = &value
	}
	if policy.HasTopP {
		value := policy.TopP
		sampling.TopP = &value
	}
	if policy.HasTopK {
		value := policy.TopK
		sampling.TopK = &value
	}
	return sampling
}

type policyModelsPayload struct {
	Models []policyModel `json:"models"`
}

type policyModel struct {
	Model          string   `json:"model"`
	Capabilities   []string `json:"capabilities"`
	PolicySHA256   string   `json:"policy_sha256"`
	RightsDecision *struct {
		Status string `json:"status"`
		Use    string `json:"use"`
	} `json:"rights_decision,omitempty"`
}

func parseLocalModels(raw []byte, installed []string) ([]LocalModel, error) {
	return parseLocalModelsWithRights(raw, installed, false)
}

func parseLocalModelsWithRights(raw []byte, installed []string, requireRights bool) ([]LocalModel, error) {
	var payload policyRolesPayload
	if err := json.Unmarshal(bytes.TrimSpace(raw), &payload); err != nil {
		return nil, fmt.Errorf("decode ollama policy roles: %w", err)
	}
	return localModelsFromRoles(payload, installed, requireRights)
}

func localModelsFromRoles(payload policyRolesPayload, installed []string, requireRights bool) ([]LocalModel, error) {
	byModel := map[string]LocalModel{}
	rank := map[string]int{}
	for _, role := range payload.Roles {
		model := strings.TrimSpace(role.Model)
		if model == "" || !containsModel(installed, model) || !servesAgent(role.RequiredCapabilities) {
			continue
		}
		if requireRights && role.RightsDecision == nil {
			return nil, fmt.Errorf("Ollama policy role %q has no local-inference rights decision", role.Role)
		}
		if requireRights && (!strings.EqualFold(strings.TrimSpace(role.RightsDecision.Status), "allowed") || !strings.EqualFold(strings.TrimSpace(role.RightsDecision.Use), "local_inference")) {
			continue
		}
		// One entry per model. The most preferred role (lowest policy
		// preference) owns its sampling stance.
		if previous, ok := rank[model]; ok && previous > 0 && (role.Preference == 0 || previous <= role.Preference) {
			continue
		}
		entry := LocalModel{Model: model, NumCtx: role.ContextWindowTokens, Sampling: samplingFromPolicy(role.Sampling)}
		if role.MaxTokens != nil {
			entry.MaxOutput = *role.MaxTokens
		}
		byModel[model] = entry
		rank[model] = role.Preference
	}
	models := make([]LocalModel, 0, len(byModel))
	for _, model := range byModel {
		models = append(models, model)
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Model < models[j].Model })
	return models, nil
}

// servesChat reports whether a role can serve a chat turn. It is used only by
// explicit-selection eligibility, not by agent projection.
func servesChat(capabilities []string) bool {
	for _, capability := range capabilities {
		switch strings.ToLower(strings.TrimSpace(capability)) {
		case "chat", "generate":
			return true
		}
	}
	return false
}

// servesAgent reports whether a role's capabilities make it selectable as an
// OpenCode agent model. A chat-only role is deliberately excluded: every model
// in the provider list is reachable from the default coding agent, so exposing
// a chat model there is how a model that was never measured for tool use
// becomes an agent.
func servesAgent(capabilities []string) bool {
	for _, capability := range capabilities {
		if strings.EqualFold(strings.TrimSpace(capability), "tools") {
			return true
		}
	}
	return false
}
