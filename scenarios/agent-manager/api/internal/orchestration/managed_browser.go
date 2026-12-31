// Resolves browser capabilities for managed runs.
package orchestration

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"

	"agent-manager/internal/browsercapability"
	"agent-manager/internal/domain"
	"github.com/google/uuid"
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
)

// managedBrowser grants only the declared agent default: the agent's own
// dedicated managed tab in a fresh context, with no operator consent. Custom
// backends and additional permissions still require explicit browser.session
// candidates.
func managedBrowser(runner domain.RunnerType) *browsercapability.Capability {
	return &browsercapability.Capability{
		Enabled: true, Mode: browsercapability.AgentDefaultMode,
		Candidates: []browsercapability.Candidate{{Harness: string(runner), ResourceRole: browsercapability.ResourceRoleSession}},
		Permissions: browsercapability.PermissionProfileSpec{
			ProfileID:   browsercapability.AgentDefaultProfileID,
			ProfileMode: browsercapability.SessionProfileFresh,
			Level:       browsercapability.ProfileAct,
			View:        true, Control: true,
			AllowedOrigins:       []string{"http://*", "https://*"},
			ExtensionIDs:         browserextension.InHouseExtensionIDs(),
			ExtensionPermissions: browserextension.InHouseExtensionPermissions(),
			ExtensionInstall:     true,
			ExtensionLoad:        true,
		},
		Budget: browsercapability.Budget{SessionMinutes: 60, Actions: 1000, Bytes: 256 << 20},
	}
}

func (o *Orchestrator) applyManagedBrowser(cfg *domain.RunConfig, req CreateRunRequest, profile *domain.AgentProfile) {
	// The implicit localhost runner default permits a separately brokered
	// session. A declared network ceiling must also constrain browser egress.
	restricted := func(network domain.NetworkAccess) bool {
		return network != "" && network != domain.NetworkAccessFull
	}
	restrictedSandbox := func(sandbox *domain.SandboxConfig) bool {
		return sandbox != nil && restricted(sandbox.NetworkMode)
	}
	if !req.recoveringManagedBrowser && ((req.NetworkAccess != nil && req.NetworkAccess.Effective() != domain.NetworkAccessFull) ||
		restrictedSandbox(req.SandboxConfig)) {
		return
	}
	if profile != nil && (restricted(profile.NetworkAccess) || restrictedSandbox(profile.SandboxConfig)) {
		return
	}
	snapshot := cfg.PolicySnapshot
	if snapshot == nil || req.ParentRunID != nil || cfg.RequireEffectContainment || len(cfg.AllowedEffects) > 0 ||
		len(cfg.AllowedTools) > 0 || len(cfg.DeniedTools) > 0 || cfg.NetworkAccess == domain.NetworkAccessNone ||
		(cfg.SandboxConfig != nil && cfg.SandboxConfig.NetworkMode == domain.NetworkAccessNone) {
		return
	}
	revision := o.rolePolicy.Active()
	if revision == nil || revision.Digest() != snapshot.CatalogDigest {
		return
	}
	role := revision.Catalog().Roles[snapshot.RoleRef]
	if !role.ManagedBrowser {
		return
	}
	capability := managedBrowser(cfg.RunnerType)
	capability.SelectedTabBrowser = role.SelectedTabBrowser
	if existing := cfg.Features.BrowserCapability; existing != nil {
		// Recheck the role on resume, retaining managed access after opt-out.
		if req.recoveringManagedBrowser && !capability.SelectedTabBrowser {
			existing.SelectedTabBrowser = false
		}
		if !browsercapability.Within(capability, existing) {
			return
		}
	} else {
		if req.EnableBrowser != nil && !*req.EnableBrowser {
			return
		}
		cfg.Features.BrowserCapability = capability
	}
	// A role that accepts explicit profiles can already have this candidate.
	// Retain the resolver's availability verdict and its original position.
	for _, candidate := range snapshot.BrowserCandidates {
		if candidate.RunnerType == cfg.RunnerType && candidate.ResourceRole == browsercapability.ResourceRoleSession {
			return
		}
	}
	snapshot.BrowserCandidates = append(snapshot.BrowserCandidates, domain.ExecutionBrowserCandidate{RunnerType: cfg.RunnerType, ResourceRole: browsercapability.ResourceRoleSession, Available: true})
}

// GetBrowserRun projects the default for a profileless coding agent whose
// local launch lease is still valid. Recheck each read, including settlement.
// A deterministic signed receipt binds all operations to one run and revision.
func (o *Orchestrator) GetBrowserRun(ctx context.Context, id uuid.UUID) (*domain.Run, error) {
	run, err := o.GetStoredRun(ctx, id)
	if err != nil || run == nil || run.ResolvedConfig != nil || run.ExecutionMode != domain.ExecutionModeAttached || run.Status != domain.RunStatusRunning || len(o.identitySecret) == 0 {
		return run, err
	}
	revision := o.rolePolicy.Active()
	if revision == nil {
		return run, nil
	}
	catalog := revision.Catalog()
	role := catalog.Roles[catalog.DefaultRole]
	// The process is already running. Its verified harness is independent
	// of which model the default role would select for a new run.
	runner := domain.RunnerType(run.HarnessKind)
	if !runner.IsValid() || !role.ManagedBrowser {
		return run, nil
	}
	owner := o.verifiedAttachmentOwner(ctx, run)
	inConsole := owner == "web-console-session" && run.WebConsoleSessionID != ""
	if !inConsole && owner != "terminal" && owner != "desktop-app" {
		return run, nil
	}
	capability := managedBrowser(runner)
	capability.DefaultAttachedBudget = inConsole
	capability.SelectedTabBrowser = inConsole && role.SelectedTabBrowser
	mac := hmac.New(sha256.New, o.identitySecret)
	fmt.Fprintf(mac, "managed-browser/%s/%s", run.ID, revision.Digest())
	// Include the effective permissions so a policy code change invalidates old receipts.
	if err := json.NewEncoder(mac).Encode(capability); err != nil {
		return nil, err
	}
	capability.GrantReceipt = fmt.Sprintf("browser-grant:%x", mac.Sum(nil))
	projected := *run
	projected.ResolvedConfig = &domain.RunConfig{RunnerType: runner, Features: domain.FeatureFlags{BrowserCapability: capability}}
	return &projected, nil
}

// BrowserPaneThread identifies the native conversation for pane observation.
// Only interactive runs support parking the agent for user control.
func BrowserPaneThread(run *domain.Run) string {
	switch run.ExecutionMode.Normalized() {
	case domain.ExecutionModeInteractive:
		return run.SessionID
	case domain.ExecutionModeAttached:
		return run.HarnessSessionID
	}
	return ""
}

// ListBrowserPaneRuns includes attached harnesses only after live lease verification.
func (o *Orchestrator) ListBrowserPaneRuns(ctx context.Context, session, thread string) ([]*domain.Run, error) {
	if session == "" || thread == "" {
		return nil, nil
	}
	runs, err := o.runs.ListByWebConsoleSessionIDs(ctx, []string{session})
	if err != nil {
		return nil, err
	}
	var matched []*domain.Run
	for _, run := range runs {
		if run == nil || run.WebConsoleSessionID != session || (run.Status != domain.RunStatusRunning && !o.hasParkedBrowserPane(run)) {
			continue
		}
		if run.ExecutionMode == domain.ExecutionModeAttached {
			// The launcher lease ID differs from the native transcript ID. Only
			// include profileless attachments that require a fresh lease proof.
			if run.ResolvedConfig != nil || run.HarnessSessionID == "" {
				continue
			}
			run, err = o.GetBrowserRun(ctx, run.ID)
			if err != nil {
				return nil, err
			}
			if run == nil || run.ResolvedConfig == nil || run.WebConsoleSessionID != session || run.ExecutionMode != domain.ExecutionModeAttached || run.Status != domain.RunStatusRunning {
				continue
			}
		} else if BrowserPaneThread(run) != thread {
			continue
		}
		matched = append(matched, run)
	}
	return matched, nil
}
