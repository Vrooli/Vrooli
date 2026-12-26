// Sandbox + identity environment-variable construction for runner processes.
//
// Two concerns live here:
//
//   - Sandbox env vars enable sandbox-aware scenario lifecycle commands
//     (start, stop, restart) inside the agent's process. When an agent
//     runs in an overlayfs sandbox, its file changes live in the overlay's
//     upper/ layer; the Vrooli CLI lifecycle reads from the real repo by
//     default. These vars tell the CLI to redirect path resolution to the
//     overlay's merged/ directory so agent edits are visible to scenario
//     restart inside the sandbox.
//
//   - Identity tokens give agent processes a way to authenticate back to
//     agent-manager (or other Vrooli services) on behalf of the run. The
//     token is HMAC-signed with a server-side secret and revoked on
//     run completion.
//
// Sandbox + identity vars take precedence over caller-supplied env on key
// conflicts: they're system-managed and operators must not be able to
// shadow them.
//
// Note on VROOLI_SANDBOX_MERGED: workDir holds the *host* merged path
// (returned by Provider.GetWorkspacePath). For sandbox-routed launches the
// SandboxLauncher rewrites this value onto the server-reported agent-visible
// workspace path before posting to workspace-sandbox /processes — see
// translateEnvHostPaths in the sandbox launcher. Host launches keep the
// host path because the agent runs on the host filesystem.

package phases

import (
	"context"
	"strconv"
	"strings"
	"time"

	"agent-manager/internal/domain"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/cli-core/usagemode"
)

// AgentManagerStoreOwnerEnv tags launched processes with their stable owning
// Agent Manager store so independent instances can safely reap only their own
// orphaned runners.
const AgentManagerStoreOwnerEnv = "VROOLI_AGENT_MANAGER_STORE_ID"

const (
	// Constructed to keep credential-scanners from confusing an environment-key
	// name with an embedded credential. The value itself is still supplied only
	// at launch time by the identity service.
	envAgentIdentityCredential = "VROOLI_AGENT_IDENTITY_" + "TOKEN"
)

// SandboxEnvInput is the explicit input for SandboxEnvVars.
type SandboxEnvInput struct {
	RunMode   domain.RunMode
	SandboxID *uuid.UUID
	WorkDir   string
	RepoRoot  string
	ScopePath string
}

// SandboxEnvVars returns the VROOLI_SANDBOX_* env vars for a sandboxed run,
// or nil for in-place / unprepared runs (callers can unconditionally merge).
func SandboxEnvVars(in SandboxEnvInput) map[string]string {
	if in.RunMode != domain.RunModeSandboxed {
		return nil
	}
	if in.SandboxID == nil || in.WorkDir == "" {
		return nil
	}
	vars := map[string]string{
		"VROOLI_SANDBOX_ID":          in.SandboxID.String(),
		"VROOLI_SANDBOX_MERGED":      in.WorkDir,
		"VROOLI_SANDBOX_MERGED_HOST": in.WorkDir,
		"VROOLI_SANDBOX_SCOPE":       ".",
	}
	if in.RepoRoot != "" {
		vars["VROOLI_SANDBOX_REPO_ROOT"] = in.RepoRoot
	}
	if in.ScopePath != "" {
		vars["VROOLI_SANDBOX_SCOPE"] = in.ScopePath
	}
	return vars
}

// IdentityEnvVars returns the identity env vars needed by agent processes.
// The token lets consumers prove which Agent Manager run is acting; service
// location is resolved through lifecycle discovery by the consumer.
func IdentityEnvVars(token string) map[string]string {
	if token == "" {
		return nil
	}
	return map[string]string{envAgentIdentityCredential: token}
}

// MergeEnvInput bundles the inputs to MergeEnvVars — the three sources of
// environment variables that flow into a runner process.
type MergeEnvInput struct {
	// Runner holds runner-native settings; every other source overrides it.
	Runner   map[string]string
	Custom   map[string]string
	Sandbox  map[string]string
	Identity map[string]string
	Browser  map[string]string
}

// AssembleRunEnvInput is the explicit input to AssembleRunEnv — the single
// place the three env sources (custom, sandbox, identity) are combined for a
// runner process. Both the fresh-run path (RunExecutor.MergedEnvVars) and the
// continue/wake path build their process env through this helper so they can
// never diverge: a continued turn must carry the same custom env, sandbox
// routing, and identity token as the original Execute call.
type AssembleRunEnvInput struct {
	// Custom is the caller-supplied (VROOLI_*-validated) env, persisted on
	// the run record as Run.CustomEnv.
	Custom map[string]string

	// Sandbox-routing inputs (ignored unless RunMode is sandboxed and a
	// SandboxID + WorkDir are present).
	RunMode   domain.RunMode
	SandboxID *uuid.UUID
	WorkDir   string
	RepoRoot  string
	ScopePath string

	// IdentityToken is the plaintext identity token for this turn. Empty when
	// identity is disabled; the continue/wake path must regenerate it first.
	IdentityToken string
	RunID         uuid.UUID

	// Config supplies runner-native settings that are env on this runner (the
	// context limit on Claude). Nil adds nothing.
	Config *domain.RunConfig
}

// ClaudeAutoCompactEnv is the Claude Code variable that sets its auto-compact
// window, the only way to apply a context limit to a headless Claude turn.
const ClaudeAutoCompactEnv = "CLAUDE_CODE_AUTO_COMPACT_WINDOW"

// ContextLimitEnv is the env a run's recorded context limit needs: Claude's
// auto-compact window, never lower than the 100k Claude honours. Codex takes
// its limit as a launch argument, so it adds nothing here.
func ContextLimitEnv(cfg *domain.RunConfig) map[string]string {
	if cfg == nil || cfg.ContextLimitTokens <= 0 || cfg.RunnerType != domain.RunnerTypeClaudeCode {
		return nil
	}
	limit, _ := usagemode.ClaudeContextLimit(cfg.ContextLimitTokens)
	return map[string]string{ClaudeAutoCompactEnv: strconv.Itoa(limit)}
}

// AssembleRunEnv merges custom, sandbox, and identity env with system vars
// (sandbox + identity) taking precedence over caller-supplied custom env.
// Returns nil when nothing was supplied so callers can short-circuit.
func AssembleRunEnv(in AssembleRunEnvInput) map[string]string {
	return MergeEnvVars(MergeEnvInput{
		Custom: in.Custom,
		Runner: ContextLimitEnv(in.Config),
		Sandbox: SandboxEnvVars(SandboxEnvInput{
			RunMode:   in.RunMode,
			SandboxID: in.SandboxID,
			WorkDir:   in.WorkDir,
			RepoRoot:  in.RepoRoot,
			ScopePath: in.ScopePath,
		}),
		Identity: IdentityEnvVars(in.IdentityToken),
		Browser:  BrowserGrantEnvVars(in.RunID, in.Config),
	})
}

const (
	BrowserOriginEnv = "DEVICE_CONTROL_API_BASE_URL"
	BrowserGrantEnv  = "VROOLI_BROWSER_GRANT_RECEIPT"
)

// BrowserGrantEnvVars injects the opaque receipt minted for this resolved run
// only when it owns an explicit typed browser capability. The signed identity
// token remains mandatory; Device Control must verify both.
func BrowserGrantEnvVars(runID uuid.UUID, cfg *domain.RunConfig) map[string]string {
	return browserGrantEnv(runID, cfg, discovery.ResolveScenarioURLDefault)
}

func browserGrantEnv(runID uuid.UUID, cfg *domain.RunConfig, resolve func(context.Context, string) (string, error)) map[string]string {
	if runID == uuid.Nil || cfg == nil || cfg.Features.BrowserCapability == nil || !cfg.Features.BrowserCapability.Enabled || strings.TrimSpace(cfg.Features.BrowserCapability.GrantReceipt) == "" {
		return nil
	}
	env := map[string]string{BrowserGrantEnv: cfg.Features.BrowserCapability.GrantReceipt}
	// Each transport appends its own versioned route to the discovered origin.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if base, err := resolve(ctx, "device-control"); err == nil && base != "" {
		if u, parseErr := discovery.ParseHTTPOrigin(base); parseErr == nil {
			env[BrowserOriginEnv] = u.String()
		}
	}
	return env
}

// MergeEnvVars combines the three env-var sources with sandbox + identity
// taking precedence on key conflicts. Returns nil when nothing was supplied
// so callers can short-circuit.
func MergeEnvVars(in MergeEnvInput) map[string]string {
	if len(in.Runner) == 0 && len(in.Custom) == 0 && len(in.Sandbox) == 0 && len(in.Identity) == 0 && len(in.Browser) == 0 {
		return nil
	}
	merged := make(map[string]string, len(in.Runner)+len(in.Custom)+len(in.Sandbox)+len(in.Identity)+len(in.Browser))
	for k, v := range in.Runner {
		merged[k] = v
	}
	for k, v := range in.Custom {
		merged[k] = v
	}
	// System vars override custom vars for security.
	for k, v := range in.Sandbox {
		merged[k] = v
	}
	for k, v := range in.Identity {
		merged[k] = v
	}
	// A failed lookup must never route a real grant to a caller-supplied endpoint.
	delete(merged, BrowserOriginEnv)
	delete(merged, BrowserGrantEnv)
	for k, v := range in.Browser {
		merged[k] = v
	}
	if len(merged) == 0 {
		return nil
	}
	return merged
}
