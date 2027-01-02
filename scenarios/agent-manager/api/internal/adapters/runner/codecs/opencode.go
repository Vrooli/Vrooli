// Package codecs — opencode.go is the [Codec] implementation for the
// OpenCode CLI (the raw `opencode` binary invoked with
// `run … --format json --print-logs`).
//
// What this codec owns:
//   - CLI args + env shape (BuildArgs, BuildContinueArgs, BuildEnv)
//   - The OpenCode JSON stream decoder (DecodeStreamLine, ParseTranscriptLine)
//   - Per-run state: captured session id, terminal step_finish marker
//   - step_finish handling — emits cost + message events, signals early
//     termination via OnEarlyTerminate when reason is terminal
//   - Log-file fallback for error messages when opencode exits with
//     just an exit-status string (PostClassify hook)
//
// The previous resource-opencode wrapper path (`resource-opencode run run …`)
// was deleted: the wrapper was refactored into a thin Go CLI wiring only
// lifecycle + permissions, so its `run`/`status` subcommands no longer
// exist. This codec now invokes the upstream binary directly, mirroring
// the codex and claude-code codecs.
package codecs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/adapters/runner/opencodearchive"
	"agent-manager/internal/domain"
	"agent-manager/internal/fallback"

	"github.com/vrooli/cli-core/agenttranscript"

	"github.com/google/uuid"
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
)

// =============================================================================
// Constants
// =============================================================================

const llamaCPPModelPrefix = "llama-cpp/"

// OpenCodeCLICommand is the binary name resolved on the host PATH.
const OpenCodeCLICommand = "opencode"

// OpenCodeResourceCommand is the legacy Vrooli wrapper name kept around
// for transition-period process detection in the reconciler/terminator.
const OpenCodeResourceCommand = "resource-opencode"

const opencodeTagEnvKey = "OPENCODE_AGENT_TAG"

// =============================================================================
// Codec
// =============================================================================

// OpenCode is the [Codec] implementation for the opencode CLI.
type OpenCode struct {
	baseCodec
	ollama  *ollamaLister
	caps    opencodeversion.Capabilities
	probeMu sync.Mutex
	probed  os.FileInfo
}

// OpenCode exposes no per-launch native tool allowlist.
var openCodeToolTranslations = map[domain.CanonicalTool]string{}

// opencodeBase is the identity shared by NewOpenCode and NewOpenCodeForTest.
func opencodeBase() baseCodec {
	return baseCodec{
		runnerType:     domain.RunnerTypeOpenCode,
		binaryDesc:     "opencode CLI",
		installHint:    "Run: vrooli resource install opencode",
		tagEnvKey:      opencodeTagEnvKey,
		continuePrefix: "opencode",
		sessionLoss:    openCodeSessionLoss,
		labels: Labels{
			StartMessage:         "OpenCode execution started",
			ContinueStartMessage: "OpenCode continuation started",
		},
	}
}

// NewOpenCode binds the command lazily, like the other production codecs.
func NewOpenCode() (*OpenCode, error) {
	base := resolveBinary(opencodeBase(), OpenCodeCLICommand)
	c := &OpenCode{
		baseCodec: base,
		ollama:    newOllamaLister(),
		caps:      opencodeversion.FromMajor(1),
	}
	c.newParser = c.NewTranscriptParser
	return c, nil
}

// NewOpenCodeForTest returns an OpenCode codec with a fake binary path
// and Available=false. Used by codec tests that exercise BuildArgs /
// decode paths without launching a real process.
func NewOpenCodeForTest() *OpenCode {
	c := &OpenCode{
		baseCodec: testBase(opencodeBase(), "/fake/opencode", "test opencode codec"),
		caps:      opencodeversion.FromMajor(1),
	}
	c.newParser = c.NewTranscriptParser
	return c
}

// NewOpenCodeForTestWithBinary is a test-only constructor for process replay.
func NewOpenCodeForTestWithBinary(path string) *OpenCode {
	c := NewOpenCodeForTest()
	c.binaryPath, c.available = path, true
	return c
}

// NewOpenCodeForTestWithCapabilities pins the capability profile so tests can
// exercise both major-version contracts without installing either binary.
func NewOpenCodeForTestWithCapabilities(caps opencodeversion.Capabilities) *OpenCode {
	c := NewOpenCodeForTest()
	c.caps = caps
	return c
}

// Probe the resolved executable, not the fixed-path fields reserved for tests.
// Recheck when a resource install replaces the executable under a live manager.
func (c *OpenCode) capabilities() opencodeversion.Capabilities {
	if c.binaryCommand == "" {
		if c.caps.Major != 0 {
			return c.caps
		}
		return opencodeversion.FromMajor(1)
	}
	c.probeMu.Lock()
	defer c.probeMu.Unlock()
	path := c.BinaryPath()
	info, err := os.Stat(path)
	if err == nil {
		if c.probed != nil && os.SameFile(c.probed, info) && c.probed.ModTime() == info.ModTime() && c.probed.Size() == info.Size() {
			return c.caps
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if caps, err := opencodeversion.Detect(ctx, path); err == nil {
			c.caps, c.probed = caps, info
			return caps
		}
	}
	return opencodeversion.FromMajor(1)
}

// HasChargeSource reports that OpenCode's native step_finish payload is the
// charge source; it does not require the shared pricing lookup.
func (c *OpenCode) HasChargeSource() bool { return true }

// ValidateContinuation reads OpenCode's native store in the exact environment
// selected for this launch. Never initialize a missing store, migrate its
// schema, borrow the global store, or invoke a provider to check a session.
func (c *OpenCode) ValidateContinuation(ctx context.Context, req runner.ContinueRequest) error {
	missing := func() error {
		return domain.NewRunnerSessionExpiredError(c.Type(), errors.New("OpenCode session is absent from the selected native store; start a fresh run"))
	}
	if strings.TrimSpace(req.SessionID) == "" {
		return missing()
	}
	logDir := openCodeLogDirForEnv(req.Environment)
	if logDir == "" {
		return &domain.RunnerError{RunnerType: c.Type(), Operation: "session_readiness", Cause: errors.New("cannot resolve OpenCode native data directory")}
	}
	path := opencodearchive.DatabasePathForEnv(req.Environment)
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return missing()
	}
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("OpenCode native store is not a regular file")
	}
	if err != nil {
		return &domain.RunnerError{RunnerType: c.Type(), Operation: "session_readiness", Cause: err}
	}
	readCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	table := c.capabilities().SessionTable
	if table == "" {
		table = "session"
	}
	exists, err := opencodearchive.SessionExists(readCtx, path, table, req.SessionID)
	if err != nil {
		// An unreadable/corrupt/unsupported store is uncertainty, not evidence
		// that a replacement session is safe. Keep it distinct from expiry.
		return &domain.RunnerError{RunnerType: c.Type(), Operation: "session_readiness", Cause: err}
	}
	if !exists {
		return missing()
	}
	return nil
}

// Capabilities satisfies [Codec]. It reports only locally-pulled Ollama models
// discovered through OpenCode's first-class provider block; resource role
// resolution owns concrete coding-agent model selection.
func (c *OpenCode) Capabilities() runner.Capabilities {
	return codingAgentCapabilities(runner.Capabilities{
		// Managed OpenCode runs use the codec pipe in the project working tree.
		SpawnCapabilities:        []runner.SpawnCapability{{ExecutionMode: "codec_pipe", SandboxModes: []string{"off"}}},
		SupportsToolEvents:       true,
		SupportsCostTracking:     true,  // step_finish tokens + cost parsed in handleStepFinish
		SupportsImageAttachments: true,  // `opencode run -f/--file <FILE>`
		SupportsToolRestriction:  false, // OpenCode has no per-launch allowlist for its native tools.
		ToolRestrictionMappings:  canonicalToolMappings(openCodeToolTranslations),
		SupportsEffort:           true,
		EffortMappings:           map[string]string{}, // --variant is provider/model-specific; see ControlArgs.
		EffortModelSpecific:      true,
		SupportedModels:          c.ollama.list(),
		DynamicModelPrefixes:     []string{ollamaModelPrefix, llamaCPPModelPrefix},
		SupportedFeatures:        []string{},
		AllowedExtraFlags:        []string{"--verbose"},
	})
}

// ProbeModel satisfies [Codec]. Lightweight by design — it never makes a
// billable vendor call. Beyond the availability check it does a quota-free
// LOCAL validation: cloud models are confirmed against opencode's catalog
// cache and Ollama models against the locally-pulled tag list, so an
// undeclared/dead model surfaces a clear message instead of opencode's
// opaque ProviderModelNotFoundError. Any uncertain case degrades to nil.
func (c *OpenCode) ProbeModel(ctx context.Context, modelID string) error {
	if available, msg := c.Available(ctx); !available {
		return fmt.Errorf("opencode unavailable: %s", msg)
	}
	if strings.HasPrefix(strings.TrimSpace(modelID), llamaCPPModelPrefix) {
		return validateConfiguredLocalProviderModel(modelID, opencodeConfigPath())
	}
	if c.capabilities().Catalog == opencodeversion.CatalogNone {
		// OpenCode 2 does not publish the V1 models.json cache. Do not invent a
		// second catalog path; local validation is a V1-only capability until a
		// stable V2 probe exists, and this method's contract is to degrade to
		// "cannot confirm" rather than false-reject.
		return nil
	}
	var ollamaModels []string
	if c.ollama != nil {
		ollamaModels = c.ollama.list()
	}
	return validateOpenCodeModel(modelID, ollamaModels, opencodeCatalogPath())
}

// opencodeConfigPath follows the same normal XDG config location used by the
// OpenCode binary. The Agent Manager codec deliberately does not override these
// variables, so this validates the provider projection the runner will read.
func opencodeConfigPath() string {
	if dir := strings.TrimSpace(os.Getenv("OPENCODE_CONFIG_DIR")); dir != "" {
		return filepath.Join(dir, "opencode.json")
	}
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		base, _ = os.UserConfigDir()
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "opencode", "opencode.json")
}

// validateConfiguredLocalProviderModel accepts a managed llama.cpp model only
// when OpenCode's active config names it under the expected provider and points
// that provider at a loopback HTTP endpoint. It is a local config read, never a
// provider request or an expansion of Agent Manager's tool permissions.
func validateConfiguredLocalProviderModel(modelID, configPath string) error {
	modelID = strings.TrimSpace(modelID)
	model, ok := strings.CutPrefix(modelID, llamaCPPModelPrefix)
	if !ok || model == "" {
		return fmt.Errorf("local llama.cpp model must use %q followed by a model id", llamaCPPModelPrefix)
	}
	if strings.TrimSpace(configPath) == "" {
		return fmt.Errorf("OpenCode config path is unavailable for local model %q", modelID)
	}
	data, err := os.ReadFile(configPath)
	if err != nil {
		return fmt.Errorf("read OpenCode config for local model %q: %w", modelID, err)
	}
	var config struct {
		Providers map[string]struct {
			Options map[string]json.RawMessage `json:"options"`
			Models  map[string]json.RawMessage `json:"models"`
		} `json:"provider"`
	}
	if err := json.Unmarshal(data, &config); err != nil {
		return fmt.Errorf("decode OpenCode config for local model %q: %w", modelID, err)
	}
	provider, ok := config.Providers["llama-cpp"]
	if !ok {
		return fmt.Errorf("local llama.cpp provider is not projected in OpenCode config")
	}
	if _, ok := provider.Models[model]; !ok {
		return fmt.Errorf("local llama.cpp model %q is not projected in OpenCode config", model)
	}
	var baseURL string
	if err := json.Unmarshal(provider.Options["baseURL"], &baseURL); err != nil {
		return fmt.Errorf("local llama.cpp provider has no valid baseURL")
	}
	if err := validateLoopbackProviderBaseURL(baseURL); err != nil {
		return fmt.Errorf("local llama.cpp provider endpoint: %w", err)
	}
	if raw := provider.Options["apiKey"]; len(raw) > 0 {
		var key string
		if json.Unmarshal(raw, &key) != nil || strings.TrimSpace(key) != "" {
			return fmt.Errorf("local llama.cpp provider must not require or persist an API credential")
		}
	}
	return nil
}

func validateLoopbackProviderBaseURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Port() == "" {
		return fmt.Errorf("expected a loopback HTTP base URL with an explicit port")
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil || port < 1 || port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	if ip := net.ParseIP(strings.Trim(u.Hostname(), "[]")); ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("endpoint must use a loopback IP address")
	}
	return nil
}

// opencodeCatalogPath returns the path to opencode's local model catalog
// cache (populated by the opencode binary from models.dev). Empty when the
// user cache dir cannot be resolved.
func opencodeCatalogPath() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "opencode", "models.json")
}

// validateOpenCodeModel reports an error ONLY when it can positively confirm
// the model id is unusable. Every uncertain case — empty model, missing
// catalog cache, unreachable Ollama daemon, unknown provider — degrades to
// nil so preflight never false-rejects a run. ollamaModels is the list of
// locally-pulled models in "ollama/<tag>" form; catalogPath points at the
// opencode cloud-catalog cache.
func validateOpenCodeModel(modelID string, ollamaModels []string, catalogPath string) error {
	modelID = strings.TrimSpace(modelID)
	if modelID == "" {
		return nil // runner-default sentinel — accept
	}
	// Local Ollama models resolve through opencode's first-class ollama
	// provider, so the tag must actually be pulled on this host.
	if bare, isOllama := strings.CutPrefix(modelID, ollamaModelPrefix); isOllama {
		if len(ollamaModels) == 0 {
			return nil // daemon unreachable / cold cache — cannot confirm
		}
		for _, m := range ollamaModels {
			if m == ollamaModelPrefix+bare {
				return nil
			}
		}
		return fmt.Errorf("ollama model %q is not pulled locally — run `ollama pull %s` or choose an installed model", modelID, bare)
	}
	// Cloud models are "<provider>/<rest>"; confirm against the catalog.
	provider, rest, ok := strings.Cut(modelID, "/")
	if !ok || provider == "" || rest == "" || catalogPath == "" {
		return nil
	}
	data, err := os.ReadFile(catalogPath)
	if err != nil {
		return nil // no catalog cache — cannot confirm
	}
	var catalog map[string]struct {
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil
	}
	prov, ok := catalog[provider]
	if !ok {
		return nil // unknown provider — cannot confirm absence
	}
	if _, ok := prov.Models[rest]; ok {
		return nil
	}
	return fmt.Errorf("model %q is not available from provider %q in the opencode catalog — opencode would fail with ProviderModelNotFoundError; check the model id (e.g. \"openrouter/<vendor>/<model>\") or refresh the catalog", modelID, provider)
}

// BuildEnv satisfies [Codec]. The raw opencode binary reads its config
// from the default XDG location (~/.config/opencode/opencode.json) and its
// auth from ~/.local/share/opencode/auth.json — the same locations the
// resource-opencode `permissions` adapter and the resource install path
// write to. We deliberately do NOT override XDG_CONFIG_HOME/OPENCODE_CONFIG
// here so the managed config is the single source of truth. The key of the
// model's provider comes from the credential store when the process starts
// (orchestration/provider_key.go), not from that auth file.
func (c *OpenCode) BuildEnv(tag string, extras map[string]string) []string {
	return standardBuildEnv(opencodeTagEnvKey, tag, extras, "OPENCODE_NON_INTERACTIVE=true")
}

// BuildPrompt satisfies [Codec]. OpenCode passes the prompt as a CLI
// argument (in BuildArgs) and image attachments via `-f` flags; stdin is
// unused.
func (c *OpenCode) BuildPrompt(_ string, _ []runner.Attachment) string { return "" }

func (c *OpenCode) ControlArgs(cfg *domain.RunConfig) ([]string, error) {
	return opencodeControlArgsFor(c.capabilities(), cfg)
}

// BuildArgs satisfies [Codec]. The prompt is on the command line so the
// caller MUST close stdin — core.Runner does that automatically when the
// codec returns "" from BuildPrompt. Image attachments are passed via
// `-f/--file` (one per attachment).
func (c *OpenCode) BuildArgs(state State, req runner.ExecuteRequest) []string {
	caps := c.capabilities()
	args := []string{
		"run",
		req.EffectivePrompt(),
		"--format", "json",
		"--print-logs", // surface logs to stderr for the PostClassify fallback
	}
	if caps.PrivateServer {
		// A private server keeps a managed run from attaching to an unrelated
		// background service and inheriting its project/credential state.
		args = append(args, "--standalone")
	}
	// V1 `opencode run` attaches to a shared server that resolves its own
	// project directory and ignores the launched process's cwd, so it needs
	// --dir. V2 resolves the project from the process cwd (the runner sets
	// cmd.Dir) and has no --dir flag.
	if dir := strings.TrimSpace(req.WorkingDir); dir != "" {
		if caps.Directory == opencodeversion.DirectoryFlag {
			args = append(args, "--dir", dir)
		}
		if s, ok := state.(*opencodeState); ok {
			s.workingDir = dir
		}
	}
	cfg := req.GetConfig()
	if s, ok := state.(*opencodeState); ok {
		s.engineGoalLoop = req.EngineGoalLoop
		s.logDir = openCodeLogDirForEnv(req.Environment)
		s.model = strings.TrimSpace(cfg.Model)
		if s.model == "" {
			s.model = "unknown"
		}
	}
	// Centralize portable control translation with interactive launches.
	controlArgs, _ := c.ControlArgs(cfg)
	args = append(args, controlArgs...)
	args = appendAttachmentFlags(args, "-f", req.Attachments)
	if extras, ok := cfg.ExtraFlags[domain.RunnerTypeOpenCode]; ok {
		args = append(args, extras...)
	}
	return args
}

// BuildContinueArgs satisfies [Codec]. `opencode run --session <id>`
// resumes an existing session with a follow-up prompt and any image
// attachments via `-f/--file`.
func (c *OpenCode) BuildContinueArgs(state State, req runner.ContinueRequest) []string {
	caps := c.capabilities()
	invocation, err := agenttranscript.BuildNativeResumeInvocation("opencode", req.SessionID, req.Prompt)
	if err != nil {
		panic(err)
	}
	args := append([]string(nil), invocation.Args...)
	args = append(args,
		"--format", "json",
		"--print-logs",
	)
	if caps.PrivateServer {
		args = append(args, "--standalone")
	}
	// Pin the resumed session to the run's WorkingDir — see BuildArgs.
	if dir := strings.TrimSpace(req.WorkingDir); dir != "" {
		if caps.Directory == opencodeversion.DirectoryFlag {
			args = append(args, "--dir", dir)
		}
		if s, ok := state.(*opencodeState); ok {
			s.workingDir = dir
		}
	}
	controlArgs, _ := c.ControlArgs(req.GetConfig())
	if s, ok := state.(*opencodeState); ok {
		s.engineGoalLoop = req.EngineGoalLoop
		s.logDir = openCodeLogDirForEnv(req.Environment)
		s.model = strings.TrimSpace(req.GetConfig().Model)
	}
	args = append(args, controlArgs...)
	args = appendAttachmentFlags(args, "-f", req.Attachments)
	if extras, ok := req.GetConfig().ExtraFlags[domain.RunnerTypeOpenCode]; ok {
		args = append(args, extras...)
	}
	return args
}

// =============================================================================
// State
// =============================================================================

// opencodeState carries per-run mutable state.
type opencodeState struct {
	pendingTools   map[string]pendingOpenCodeTool
	lastText       *domain.RunEvent
	engineGoalLoop bool
	sessionID      string
	stepTermina    bool // set by step_finish parsing when reason is terminal
	turn           int
	model          string
	logDir         string // effective per-run data root, shared by fresh and resumed launches
	// workingDir is the run's pinned --dir (absolute). Stashed by
	// BuildArgs/BuildContinueArgs so the stream decoder can reject tool
	// results whose target path resolves outside it (defense-in-depth
	// against a model fabricating an absolute path — see toolTargetOutsideDir).
	// Empty (e.g. transcript replay, no resolved dir) disables the guard.
	workingDir string
	retainUser bool
	billing    domain.BillingSnapshot
}

func (s *opencodeState) SessionID() string { return s.sessionID }

// SetStateBilling satisfies [runner.BillingStateSetter] for the live decode
// path so a subscription run never emits a metered charge.
func (s *opencodeState) SetStateBilling(billing domain.BillingSnapshot) { s.billing = billing }

// NewState satisfies [Codec].
func (c *OpenCode) NewState() State { return &opencodeState{retainUser: true} }

// =============================================================================
// Stream-event types
// =============================================================================

// OpenCodeStreamEvent represents a single event from OpenCode's JSON
// output. Format: {"type":"...", "timestamp":..., "sessionID":"...", "part":{...}}.
type OpenCodeStreamEvent struct {
	Type      string         `json:"type"`
	Timestamp int64          `json:"timestamp,omitempty"`
	SessionID string         `json:"sessionID,omitempty"`
	Part      *OpenCodePart  `json:"part,omitempty"`
	Error     *OpenCodeError `json:"error,omitempty"`
}

// OpenCodePart is the body of a streaming event.
type OpenCodePart struct {
	ID        string          `json:"id,omitempty"`
	SessionID string          `json:"sessionID,omitempty"`
	MessageID string          `json:"messageID,omitempty"`
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	Reason    string          `json:"reason,omitempty"`
	Snapshot  string          `json:"snapshot,omitempty"`
	Cost      float64         `json:"cost,omitempty"`
	Tokens    *OpenCodeTokens `json:"tokens,omitempty"`
	Name      string          `json:"name,omitempty"`  // legacy tool name field
	Input     json.RawMessage `json:"input,omitempty"` // legacy tool input field
	Output    string          `json:"output,omitempty"`
	IsError   bool            `json:"isError,omitempty"`
	Time      *OpenCodeTime   `json:"time,omitempty"`
	// New fields for the actual OpenCode tool_use format.
	Tool   string         `json:"tool,omitempty"`
	CallID string         `json:"callID,omitempty"`
	State  *OpenCodeState `json:"state,omitempty"`
}

// OpenCodeState is the body of a tool_use event's "state" field.
type OpenCodeState struct {
	Status   string                 `json:"status,omitempty"`
	Input    map[string]interface{} `json:"input,omitempty"`
	Output   string                 `json:"output,omitempty"`
	Title    string                 `json:"title,omitempty"`
	Metadata map[string]interface{} `json:"metadata,omitempty"`
}

// OpenCodeTokens carries token counts in step_finish events.
type OpenCodeTokens struct {
	Input     int            `json:"input"`
	Output    int            `json:"output"`
	Reasoning int            `json:"reasoning,omitempty"`
	Cache     *OpenCodeCache `json:"cache,omitempty"`
}

// OpenCodeCache carries cache-token counts.
type OpenCodeCache struct {
	Read  int `json:"read"`
	Write int `json:"write"`
}

// OpenCodeTime carries timing metadata.
type OpenCodeTime struct {
	Start int64 `json:"start,omitempty"`
	End   int64 `json:"end,omitempty"`
}

// OpenCodeError carries error metadata.
type OpenCodeError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Type    string `json:"type,omitempty"`
}

// =============================================================================
// Stream decoding
// =============================================================================

// DecodeStreamLine satisfies [Codec]. Returns zero or more events.
// Captures session_id and terminal-step-finish markers on state.
func (c *OpenCode) DecodeStreamLine(state State, runID uuid.UUID, line string) ([]*domain.RunEvent, error) {
	s, ok := state.(*opencodeState)
	if !ok {
		return nil, fmt.Errorf("opencode: invalid state type %T", state)
	}

	line = strings.TrimSpace(line)
	if line == "" {
		return nil, nil
	}
	if line[0] != '{' && line[0] != '[' {
		// Non-JSON startup output — silently skip.
		return nil, nil
	}

	if line[0] == '[' {
		var streamEvents []OpenCodeStreamEvent
		if err := json.Unmarshal([]byte(line), &streamEvents); err != nil {
			return nil, domain.NewInternalError("invalid opencode JSON", err)
		}
		events := []*domain.RunEvent{}
		for _, ev := range streamEvents {
			c.captureSessionID(s, &ev)
			parsed, err := c.parseOpenCodeStreamEvent(s, runID, ev)
			if err != nil {
				return events, err
			}
			events = append(events, parsed...)
		}
		return events, nil
	}

	var streamEvent OpenCodeStreamEvent
	if err := json.Unmarshal([]byte(line), &streamEvent); err != nil {
		return nil, domain.NewInternalError("invalid opencode JSON", err)
	}
	c.captureSessionID(s, &streamEvent)
	return c.parseOpenCodeStreamEvent(s, runID, streamEvent)
}

func (c *OpenCode) captureSessionID(s *opencodeState, ev *OpenCodeStreamEvent) {
	if s.sessionID != "" {
		return
	}
	if ev.SessionID != "" {
		s.sessionID = ev.SessionID
		return
	}
	if ev.Part != nil && ev.Part.SessionID != "" {
		s.sessionID = ev.Part.SessionID
	}
}

// OnEarlyTerminate satisfies [Codec]. Reads the terminal-step-finish
// flag stashed by DecodeStreamLine and signals the scanner loop to exit.
func (c *OpenCode) OnEarlyTerminate(state State, _ string) bool {
	s, ok := state.(*opencodeState)
	if !ok {
		return false
	}
	return s.stepTermina
}

// openCodeNoOpExitCode is the synthetic exit code stamped on a run that
// exited cleanly but executed zero tool calls (a no-op). The process really
// exited 0; this marks the reclassified failure so it is not mistaken for a
// genuine non-zero process exit.
const openCodeNoOpExitCode = 1

// openCodeNoOpErrorMessage explains a zero-tool-call no-op run, adding a
// model/template hint when the agent emitted a tool call as plain text.
func openCodeNoOpErrorMessage(summary *domain.RunSummary) string {
	base := "opencode run made no tool calls — the agent took no action (no files read or changed), so the run did no work"
	if summary != nil && looksLikeUnexecutedToolCall(summary.Description) {
		return base + "; the model emitted a tool call as text instead of executing it. " +
			"the selected model or provider may not expose structured tool_calls; " +
			"select a model/provider combination that supports structured tool calls"
	}
	return base
}

// openCodeNoEffectErrorMessage explains a run that issued tool calls but had
// none complete successfully — the agent attempted actions that did not land
// (e.g. a write to a non-existent/wrong directory). Distinct from the
// zero-tool-call no-op: here the model DID try to act, it just failed to.
func openCodeNoEffectErrorMessage(toolCalls int, summary *domain.RunSummary) string {
	base := fmt.Sprintf("opencode run made %d tool call(s) but none completed successfully — "+
		"the agent's actions did not land (e.g. a write to a non-existent or wrong directory), "+
		"so the run did no effective work", toolCalls)
	if summary != nil && looksLikeUnexecutedToolCall(summary.Description) {
		return base + "; the model emitted a tool call as text instead of executing it"
	}
	return base
}

// looksLikeUnexecutedToolCall reports whether text is (just) a tool call
// rendered as JSON — an object carrying a function name and arguments,
// optionally wrapped in a ``` fence. A well-behaved run never leaves a raw
// tool-call blob as its final assistant message, so this is a strong signal
// the model narrated a tool call instead of invoking it.
func looksLikeUnexecutedToolCall(text string) bool {
	t := strings.TrimSpace(text)
	if strings.HasPrefix(t, "```") {
		if i := strings.IndexByte(t, '\n'); i >= 0 {
			t = t[i+1:]
		}
		t = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(t), "```"))
	}
	if !strings.HasPrefix(t, "{") {
		return false
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(t), &obj); err != nil {
		return false
	}
	if _, hasName := obj["name"]; !hasName {
		return false
	}
	_, hasArgs := obj["arguments"]
	if !hasArgs {
		_, hasArgs = obj["parameters"]
	}
	return hasArgs
}

// PostClassify satisfies [Codec]. When the wrapper exits with only an
// exit-status string (typical for opencode subprocess crashes), tail
// the latest log file and substitute the most recent error message.
func (c *OpenCode) PostClassify(state State, result *runner.ExecuteResult) {
	if result == nil {
		return
	}
	if result.Success {
		// A clean exit that produced no successful tool result did no
		// observable work. For an agentic coding runner this is a no-op,
		// not a success — even reading a file is a tool call with a result.
		// Two shapes both slip past a bare exit-code check:
		//   - zero tool calls:        the agent took no action at all.
		//   - calls but no successes: the agent attempted actions that never
		//     landed — e.g. a write to a hallucinated/non-existent directory,
		//     or (with some Ollama model templates) a tool call narrated as
		//     message text that opencode never executed.
		// Reclassify so the run reports as failed rather than as a silent
		// false success.
		if result.Metrics.SuccessfulToolResults == 0 {
			// A clean tool-free response can request another turn or report a blocker.
			// Only the bounded driver can interpret it. Failed actions still fail.
			if s, ok := state.(*opencodeState); ok && s.engineGoalLoop && (s.sessionID != "" || result.SessionID != "") && result.ExitCode == 0 && result.TerminalError == nil && result.ErrorMessage == "" && result.Metrics.ToolCallCount == 0 {
				return
			}
			result.Success = false
			result.ExitCode = openCodeNoOpExitCode
			if result.Metrics.ToolCallCount == 0 {
				result.ErrorMessage = openCodeNoOpErrorMessage(result.Summary)
			} else {
				result.ErrorMessage = openCodeNoEffectErrorMessage(result.Metrics.ToolCallCount, result.Summary)
			}
		}
		return
	}
	msg := strings.TrimSpace(result.ErrorMessage)
	if msg != "" && !strings.Contains(msg, "exit status") {
		return
	}
	logDir := openCodeLogDir()
	if s, ok := state.(*opencodeState); ok && s.logDir != "" {
		logDir = s.logDir
	}
	if fallback := resolveOpenCodeLogErrorInDir(logDir); fallback != "" {
		result.ErrorMessage = fallback
	}
}

// openCodeSessionLoss recognises OpenCode's session expiry: stderr that
// mentions "session" and one of "not found" / "expired" / "invalid". The match
// is case-insensitive because the live CLI prints "Error: Session not found"
// with a capital S. OpenCode does not currently surface a state-lost shape
// distinct from expiry, so all matches are ReasonSessionExpired.
func openCodeSessionLoss(stderr string) fallback.Reason {
	// The v2 server reports provider failures as "Failed to drain Session".
	// An expired API key says nothing about the conversation's lifetime.
	if fallback.ExpiredProviderKey(stderr) {
		return ""
	}
	lower := strings.ToLower(stderr)
	if strings.Contains(lower, "session") && (strings.Contains(lower, "not found") ||
		strings.Contains(lower, "expired") ||
		strings.Contains(lower, "invalid")) {
		return fallback.ReasonSessionExpired
	}
	return ""
}

// UpdateMetrics satisfies [Codec].
func (c *OpenCode) UpdateMetrics(event *domain.RunEvent, metrics *runner.ExecutionMetrics, lastAssistant *string) {
	if event == nil {
		return
	}
	switch data := event.Data.(type) {
	case *domain.MessageEventData:
		if data.Role == "assistant" {
			*lastAssistant = data.Content
			metrics.TurnsUsed++
		}
	case *domain.ToolCallEventData:
		metrics.ToolCallCount++
	case *domain.ToolResultEventData:
		// A result that reported success is proof the agent's action
		// actually landed (file read/written/edited). PostClassify reads
		// this to tell real work from a silent no-op.
		if data.Success {
			metrics.SuccessfulToolResults++
		}
	case *domain.MetricEventData:
		if data.Name == "tokens" {
			totalTokens := int(data.Value)
			if totalTokens > metrics.TokensInput+metrics.TokensOutput {
				metrics.TokensOutput = totalTokens - metrics.TokensInput
			}
		} else if data.Name == "cost" {
			metrics.CostEstimateUSD = data.Value
		}
	case *domain.UsageEventData:
		metrics.TokensInput = data.InputTokens
		metrics.TokensOutput = data.OutputTokens
		metrics.CacheReadTokens = data.CacheReadTokens
		metrics.CacheCreationTokens = data.CacheCreationTokens
	case *domain.ChargeEventData:
		if data.AmountMicroUSD != nil {
			metrics.CostEstimateUSD = float64(*data.AmountMicroUSD) / 1_000_000
		}
	}
}

// NewTranscriptParser satisfies [Codec]. Single-line parsing is provided by
// the embedded [baseCodec.ParseTranscriptLine], which delegates here.
func (c *OpenCode) NewTranscriptParser() runner.TranscriptParser {
	return &opencodeTranscriptParser{codec: c, state: &opencodeState{}}
}

// Version 2 verifies the full captured prefix. Native messages can finish
// in place after a snapshot exposed their partial contents.
func (p *opencodeTranscriptParser) TranscriptVersion() int { return 3 }

func (p *opencodeTranscriptParser) SetTranscriptModel(model string) {
	p.state.model = strings.TrimSpace(model)
	if p.state.model == "" {
		p.state.model = "unknown"
	}
}

func (p *opencodeTranscriptParser) SetTranscriptRetention(retain bool) { p.state.retainUser = retain }

func (p *opencodeTranscriptParser) SetTranscriptBilling(billing domain.BillingSnapshot) {
	p.state.billing = billing
}

type opencodeTranscriptParser struct {
	codec *OpenCode
	state *opencodeState
}

func (p *opencodeTranscriptParser) ParseTranscriptLine(runID uuid.UUID, line string) runner.TranscriptParseResult {
	// OpenCode's durable archive is a different record shape from its live
	// streaming events. Route {info, parts} records through the common dialect
	// parser so Agent Manager indexing and other consumers share extraction.
	var archive struct {
		Info *struct {
			ID        string
			Role      string
			SessionID string
			ModelID   string
			Model     struct{ ID string }
			Tokens    *OpenCodeTokens
			Time      struct{ Created, FirstToken, Streamed, Completed json.RawMessage }
		}
	}
	if json.Unmarshal([]byte(line), &archive) == nil && archive.Info != nil && archive.Info.Role != "" {
		info := archive.Info
		if info.SessionID != "" {
			p.state.sessionID = info.SessionID
		}
		result := runner.TranscriptParseResult{Timestamp: agenttranscript.ParseTimestampValue(info.Time.Created), SessionID: info.SessionID}
		messages := agenttranscript.ParseMessages("opencode", []byte(line))
		for _, message := range messages {
			if result.Timestamp.IsZero() && !message.OccurredAt.IsZero() {
				result.Timestamp = message.OccurredAt
			}
			if message.SessionID != "" {
				p.state.sessionID = message.SessionID
				result.SessionID = message.SessionID
			}
			event := domain.NewProviderMessageEvent(runID, message.Role, message.Text, domain.MessageEventData{
				ProviderOrigin: "opencode", ProviderEventType: "session_message",
				RawEvidenceRef: "opencode:session_message",
			})
			if !message.OccurredAt.IsZero() {
				event.Timestamp = message.OccurredAt
			}
			result.Events = append(result.Events, event)
		}
		// Count the message total once, including tool-only assistant turns.
		// Archive amounts do not establish which billing route served the request.
		if info.Role == "assistant" && info.Tokens != nil {
			model := info.ModelID
			if model == "" {
				model = info.Model.ID
			}
			usage := openCodeTokenEvent(runID, info.Tokens, model)
			counters := usage.Data.(*domain.UsageEventData)
			counters.SessionID, counters.MessageID = info.SessionID, info.ID
			first := agenttranscript.ParseTimestampValue(info.Time.FirstToken)
			end := agenttranscript.ParseTimestampValue(info.Time.Streamed)
			completed := agenttranscript.ParseTimestampValue(info.Time.Completed)
			if !result.Timestamp.IsZero() && !first.Before(result.Timestamp) && end.After(first) && (completed.IsZero() || !end.After(completed)) {
				counters.FirstTokenMS, counters.StreamedMS = first.UnixMilli(), end.UnixMilli()
			}
			usage.Timestamp = result.Timestamp
			result.Events = append(result.Events, usage)
		}
		return result
	}
	events, err := p.codec.DecodeStreamLine(p.state, runID, line)
	result := runner.TranscriptParseResult{
		Events:    events,
		SessionID: p.state.sessionID,
		Timestamp: agenttranscript.ParseTimestamp([]byte(line)),
		Err:       err,
	}

	var streamEvent OpenCodeStreamEvent
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &streamEvent); err == nil &&
		streamEvent.Part != nil && streamEvent.Type == "step_finish" {
		if isTerminalStepFinish(streamEvent.Part) {
			terminal := &runner.TranscriptTerminal{Success: true, ExitCode: 0}
			reason := strings.ToLower(strings.TrimSpace(streamEvent.Part.Reason))
			switch reason {
			case "error":
				terminal.Success = false
				terminal.ExitCode = 1
				terminal.ErrorMessage = runner.StripANSI(streamEvent.Part.Output)
				if terminal.ErrorMessage == "" {
					terminal.ErrorMessage = "opencode reported terminal error"
				}
			case "cancelled", "canceled":
				terminal.Success = false
				terminal.ExitCode = 130
				terminal.ErrorMessage = "opencode session cancelled"
			}
			result.Terminal = terminal
		}
	}
	return result
}

// =============================================================================
// Stream parser
// =============================================================================

// parseOpenCodeStreamEvent dispatches a parsed OpenCodeStreamEvent to the
// per-event-type handlers and returns zero or more domain events.
func (c *OpenCode) parseOpenCodeStreamEvent(state *opencodeState, runID uuid.UUID, streamEvent OpenCodeStreamEvent) ([]*domain.RunEvent, error) {
	if streamEvent.Error != nil {
		code := streamEvent.Error.Code
		if code == "" {
			code = streamEvent.Error.Type
		}
		if code == "" {
			code = "execution_error"
		}
		return []*domain.RunEvent{domain.NewErrorEvent(runID, code, runner.StripANSI(streamEvent.Error.Message), false)}, nil
	}

	switch streamEvent.Type {
	case "step_start":
		state.lastText = nil
		state.turn++
		return []*domain.RunEvent{domain.NewLogEvent(runID, "info", "OpenCode step started")}, nil

	case "text":
		if streamEvent.Part != nil && streamEvent.Part.Text != "" {
			state.lastText = newOpenCodeMessageEvent(runID, streamEvent, "assistant", runner.StripANSI(streamEvent.Part.Text), false)
			return []*domain.RunEvent{state.lastText}, nil
		}

	case "tool_call", "tool_use", "tool-call":
		if streamEvent.Part != nil {
			return state.toolEvents(runID, streamEvent.Part, parseOpenCodeToolUse(runID, streamEvent.Part, state.workingDir)), nil
		}

	case "tool_result", "tool-result":
		if streamEvent.Part != nil {
			return state.toolEvents(runID, streamEvent.Part, parseOpenCodeToolResult(runID, streamEvent.Part, state.workingDir)), nil
		}

	case "step_finish":
		if streamEvent.Part != nil {
			return c.handleStepFinish(state, runID, streamEvent.Part), nil
		}

	case "error":
		if streamEvent.Part != nil && streamEvent.Part.IsError {
			return []*domain.RunEvent{domain.NewErrorEvent(runID, "execution_error", runner.StripANSI(streamEvent.Part.Output), false)}, nil
		}

	case "user_message":
		if state.retainUser && streamEvent.Part != nil && streamEvent.Part.Text != "" {
			return []*domain.RunEvent{domain.NewMessageEvent(runID, "user", runner.StripANSI(streamEvent.Part.Text))}, nil
		}

	case "thinking":
		if streamEvent.Part != nil && streamEvent.Part.Text != "" {
			return []*domain.RunEvent{domain.NewLogEvent(runID, "debug", fmt.Sprintf("Thinking: %s", runner.StripANSI(streamEvent.Part.Text)))}, nil
		}

	case "assistant", "response", "message", "assistant_message":
		if streamEvent.Part != nil {
			text := runner.StripANSI(streamEvent.Part.Text)
			if text == "" {
				text = runner.StripANSI(streamEvent.Part.Output)
			}
			if text != "" {
				return []*domain.RunEvent{newOpenCodeMessageEvent(runID, streamEvent, "assistant", text, false)}, nil
			}
		}

	case "content", "content_block":
		if streamEvent.Part != nil && streamEvent.Part.Text != "" {
			role := "assistant"
			if streamEvent.Part.Type == "user" {
				role = "user"
			}
			return []*domain.RunEvent{newOpenCodeMessageEvent(runID, streamEvent, role, runner.StripANSI(streamEvent.Part.Text), false)}, nil
		}
	}

	// Part.Type as secondary classification: OpenCode often signals tool
	// invocations via part.type="tool" with a generic top-level type.
	if streamEvent.Part != nil && streamEvent.Part.Type != "" {
		switch streamEvent.Part.Type {
		case "text", "assistant":
			if streamEvent.Part.Text != "" {
				state.lastText = newOpenCodeMessageEvent(runID, streamEvent, "assistant", runner.StripANSI(streamEvent.Part.Text), false)
				return []*domain.RunEvent{state.lastText}, nil
			}
		case "tool", "tool-call", "tool_call", "tool_use":
			return state.toolEvents(runID, streamEvent.Part, parseOpenCodeToolUse(runID, streamEvent.Part, state.workingDir)), nil
		case "tool-result", "tool_result":
			return state.toolEvents(runID, streamEvent.Part, parseOpenCodeToolResult(runID, streamEvent.Part, state.workingDir)), nil
		}
	}

	return []*domain.RunEvent{domain.NewLogEvent(
		runID, "debug", fmt.Sprintf("OpenCode event [%s]", streamEvent.Type),
	)}, nil
}

type pendingOpenCodeTool struct {
	name     string
	scopeErr error
}

// toolEvents emits one call per invocation. A split result may repeat the
// input or omit it entirely. A result without a preceding call still consumes
// a slot, even when the provider omits its input.
func (s *opencodeState) toolEvents(runID uuid.UUID, part *OpenCodePart, events []*domain.RunEvent) []*domain.RunEvent {
	id := part.toolCallID()
	result, done := events[len(events)-1].Data.(*domain.ToolResultEventData)
	pending, found := s.pendingTools[id]
	if !done {
		if id == "" {
			return events
		}
		call := events[0].Data.(*domain.ToolCallEventData)
		if found && pending.name == call.ToolName {
			return nil
		}
		if s.pendingTools == nil {
			s.pendingTools = make(map[string]pendingOpenCodeTool)
		}
		s.pendingTools[id] = pendingOpenCodeTool{call.ToolName, toolTargetOutsideDir(call.ToolName, call.Input, s.workingDir)}
		return events
	}
	if found && (result.ToolName == "" || pending.name == result.ToolName) {
		delete(s.pendingTools, id)
		result.ToolName = pending.name
		if result.Success && pending.scopeErr != nil {
			result.Success = false
			result.Error = pending.scopeErr.Error()
		}
		return events[len(events)-1:]
	}
	if len(events) == 1 {
		return []*domain.RunEvent{domain.NewToolCallEvent(runID, result.ToolName, id, nil), events[0]}
	}
	return events
}

func (part *OpenCodePart) toolCallID() string {
	if part.CallID != "" {
		return part.CallID
	}
	return part.ID
}

// parseOpenCodeToolUse extracts a tool_call (and possibly a bundled
// tool_result when state.status == completed) from a part. workingDir is the
// run's pinned --dir; a completed write/edit whose target resolves outside it
// is downgraded to an error result (see toolTargetOutsideDir).
func parseOpenCodeToolUse(runID uuid.UUID, part *OpenCodePart, workingDir string) []*domain.RunEvent {
	toolName := part.Tool
	if toolName == "" {
		toolName = part.Name
	}
	if toolName == "" {
		toolName = "unknown_tool"
	}

	// Inputs come from State.Input first (current OpenCode), with a
	// legacy fallback to the part-level Input field.
	input := make(map[string]interface{})
	if part.State != nil && part.State.Input != nil {
		input = part.State.Input
	} else if part.Input != nil {
		if err := json.Unmarshal(part.Input, &input); err != nil {
			recordParseFailure(runID, siteOpenCodeToolInput, err.Error(), string(part.Input))
		}
	}

	// OpenCode sometimes bundles call + result in one event with
	// status=="completed".
	call := domain.NewToolCallEvent(runID, toolName, part.toolCallID(), input)
	if part.State != nil && (part.State.Status == "completed" || part.State.Status == "error") {
		output := runner.StripANSI(part.State.Output)
		if output == "" {
			output = runner.StripANSI(part.Output)
		}
		return []*domain.RunEvent{call, openCodeResult(runID, part, toolName, input, output, workingDir)}
	}
	return []*domain.RunEvent{call}
}

// A completed tool invocation can still report an unsuccessful process.
func openCodeResult(runID uuid.UUID, part *OpenCodePart, name string, input map[string]interface{}, output, workingDir string) *domain.RunEvent {
	var exit *int
	if part.State != nil && (name == "bash" || name == "shell") {
		metadata := part.State.Metadata
		// OpenCode 2 streams an envelope around the native tool metadata.
		if inner, ok := metadata["metadata"].(map[string]interface{}); ok {
			metadata = inner
		}
		if raw, ok := metadata["exit"].(float64); ok && float64(int(raw)) == raw {
			code := int(raw)
			exit = &code
		}
	}
	var failure error
	switch {
	case part.IsError || (part.State != nil && part.State.Status == "error"):
		if output == "" {
			output = "OpenCode tool failed"
		}
		failure = fmt.Errorf("%s", output)
		output = ""
	case exit != nil && *exit != 0:
		failure = fmt.Errorf("%s exited with code %d", name, *exit)
	default:
		failure = toolTargetOutsideDir(name, input, workingDir)
	}
	event := domain.NewToolResultEvent(runID, name, part.toolCallID(), output, failure)
	event.Data.(*domain.ToolResultEventData).ExitCode = exit
	return event
}

// toolTargetOutsideDir reports an error when a mutating tool's target path
// resolves outside the run's pinned working directory. It is the
// defense-in-depth half of the grounding fix: even with the directory in the
// model's context, a weak model can still emit a write to a fabricated
// absolute path. Such a result did not land useful work inside the run's
// scope, so it must NOT count as a successful tool result.
//
// Only mutating tools (write/edit/patch) are guarded — reads and shell
// commands legitimately touch paths elsewhere. An empty workingDir, a missing
// path, or a relative path (resolves under the dir by definition) all pass.
func toolTargetOutsideDir(toolName string, input map[string]interface{}, workingDir string) error {
	dir := strings.TrimSpace(workingDir)
	if dir == "" || input == nil {
		return nil
	}
	if !isMutatingOpenCodeTool(toolName) {
		return nil
	}
	target := openCodeToolTargetPath(input)
	if target == "" || !filepath.IsAbs(target) {
		return nil // no target, or relative → resolves under the dir
	}
	rel, err := filepath.Rel(dir, filepath.Clean(target))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("tool %q targeted %q outside the run's working directory %q — "+
			"the write did not land in scope and is rejected as ineffective", toolName, target, dir)
	}
	return nil
}

// isMutatingOpenCodeTool reports whether an opencode tool name writes to the
// filesystem (and thus has a guardable target path). Matched
// case-insensitively against the file-mutating tool family.
func isMutatingOpenCodeTool(toolName string) bool {
	switch strings.ToLower(strings.TrimSpace(toolName)) {
	case "write", "edit", "patch", "multiedit", "apply_patch", "applypatch":
		return true
	default:
		return false
	}
}

// openCodeToolTargetPath extracts the filesystem target from a tool input.
// opencode's file tools key it as "filePath"; tolerate "path"/"file" too.
func openCodeToolTargetPath(input map[string]interface{}) string {
	for _, key := range []string{"filePath", "path", "file"} {
		if v, ok := input[key]; ok {
			if s, ok := v.(string); ok {
				if s = strings.TrimSpace(s); s != "" {
					return s
				}
			}
		}
	}
	return ""
}

// parseOpenCodeToolResult extracts a tool_result (and possibly a
// preceding tool_call when state.input is non-nil) from a part.
func parseOpenCodeToolResult(runID uuid.UUID, part *OpenCodePart, workingDir string) []*domain.RunEvent {
	toolName := part.Tool
	if toolName == "" {
		toolName = part.Name
	}

	output := runner.StripANSI(part.Output)
	if output == "" && part.State != nil {
		output = runner.StripANSI(part.State.Output)
	}

	var events []*domain.RunEvent
	var input map[string]interface{}
	if part.State != nil && part.State.Input != nil {
		input = part.State.Input
		events = append(events, domain.NewToolCallEvent(runID, toolName, part.toolCallID(), input))
	}
	return append(events, openCodeResult(runID, part, toolName, input, output, workingDir))
}

// handleStepFinish builds the cost + assistant-message events from a
// step_finish part and stashes the terminal flag on state.
func (c *OpenCode) handleStepFinish(state *opencodeState, runID uuid.UUID, part *OpenCodePart) []*domain.RunEvent {
	events := []*domain.RunEvent{}

	if state.turn == 0 {
		state.turn = 1
	}
	if costEvents := markUsageTurn(buildOpenCodeCostEvent(runID, part, state.model, state.billing), state.turn); len(costEvents) > 0 {
		events = append(events, costEvents...)
	}
	terminal := isTerminalStepFinish(part)
	if msgEvent := extractOpenCodeAssistantMessage(runID, part, terminal); msgEvent != nil {
		events = append(events, msgEvent)
	} else if part.Reason == "stop" && state.lastText != nil && part.MessageID != "" && part.SessionID != "" {
		// OpenCode 2 emits text separately. A snapshot hash is not a message.
		// Only the matching successful finish can attest the preceding text.
		if m, ok := state.lastText.Data.(*domain.MessageEventData); ok && m.MessageID == part.MessageID && m.ConversationID == part.SessionID {
			events = append(events, newProviderTerminalEvidence(runID, state.lastText, part.Reason, "step_finish", "opencode:step_finish"))
		}
	}
	state.lastText = nil

	if terminal {
		state.stepTermina = true
	}
	return events
}

func buildOpenCodeCostEvent(runID uuid.UUID, part *OpenCodePart, model string, billing domain.BillingSnapshot) []*domain.RunEvent {
	usage := openCodeTokenEvent(runID, part.Tokens, model)
	charge := nativeChargeEvent(runID, domain.RunnerTypeOpenCode, model, billing, part.Cost)
	return []*domain.RunEvent{usage, charge}
}

func openCodeTokenEvent(runID uuid.UUID, tokens *OpenCodeTokens, model string) *domain.RunEvent {
	var inputTokens, outputTokens, cacheRead, cacheWrite int
	if tokens != nil {
		inputTokens = tokens.Input
		outputTokens = tokens.Output
		if tokens.Cache != nil {
			cacheRead = tokens.Cache.Read
			cacheWrite = tokens.Cache.Write
		}
	}
	return &domain.RunEvent{
		ID:        uuid.New(),
		RunID:     runID,
		EventType: domain.EventTypeMetric,
		Timestamp: time.Now(),
		Data: &domain.UsageEventData{
			PayloadKind:         domain.PayloadKindUsage,
			InputTokens:         inputTokens,
			OutputTokens:        outputTokens,
			CacheCreationTokens: cacheWrite,
			CacheReadTokens:     cacheRead,
			RunnerType:          string(domain.RunnerTypeOpenCode),
			Model:               model,
		},
	}
}

// extractOpenCodeAssistantMessage tries Text → Output → Snapshot (when
// not a hash) for the assistant's final message in a step_finish.

func extractOpenCodeAssistantMessage(runID uuid.UUID, part *OpenCodePart, terminal bool) *domain.RunEvent {
	content := ""
	if part.Text != "" {
		content = runner.StripANSI(part.Text)
	} else if part.Output != "" {
		content = runner.StripANSI(part.Output)
	} else if part.Snapshot != "" && !isLikelyHash(part.Snapshot) {
		content = runner.StripANSI(part.Snapshot)
	}
	if content == "" {
		return nil
	}
	return domain.NewProviderMessageEvent(runID, "assistant", content, domain.MessageEventData{
		MessageID:         part.MessageID,
		ConversationID:    part.SessionID,
		TurnID:            part.ID,
		ProviderOrigin:    "opencode",
		CompletionReason:  part.Reason,
		Terminal:          terminal,
		ProviderEventType: "step_finish",
		RawEvidenceRef:    "opencode:step_finish",
	})
}

func newOpenCodeMessageEvent(runID uuid.UUID, event OpenCodeStreamEvent, role, content string, terminal bool) *domain.RunEvent {
	part := event.Part
	evidence := domain.MessageEventData{ProviderOrigin: "opencode", ProviderEventType: event.Type, RawEvidenceRef: "opencode:" + event.Type, Terminal: terminal}
	if part != nil {
		evidence.MessageID = part.MessageID
		evidence.ConversationID = part.SessionID
		if evidence.ConversationID == "" {
			evidence.ConversationID = event.SessionID
		}
		evidence.TurnID = part.ID
		evidence.CompletionReason = part.Reason
	}
	return domain.NewProviderMessageEvent(runID, role, content, evidence)
}

// isTerminalStepFinish reports whether a step_finish reason should end
// the run.
func isTerminalStepFinish(part *OpenCodePart) bool {
	if part == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(part.Reason)) {
	case "stop", "length", "error", "cancelled", "canceled":
		return true
	default:
		return false
	}
}

// isLikelyHash detects 40-char or 64-char hex strings (git or sha256
// digests) so we don't accidentally treat them as prose snapshots.
func isLikelyHash(value string) bool {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return false
	}
	if len(trimmed) != 40 && len(trimmed) != 64 {
		return false
	}
	for _, r := range trimmed {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}
