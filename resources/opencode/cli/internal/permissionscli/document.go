package permissionscli

import (
	"fmt"

	"github.com/vrooli/vrooli/resources/opencode/cli/internal/permissions"

	"github.com/vrooli/agentharness"
)

// PermissionPosture describes what a projection alone proves. The installed
// plugin canary exercises a temporary policy, not the caller's effective rules.
var PermissionPosture = agentharness.EnforcementPosture{
	Permissions: "hook_unverified",
	Caveats:     []string{"OpenCode uses native rules and a version-specific hook (V1 tool.execute.before, V2 permission.evaluate). Projection does not verify enforcement for this session. See the installed V2 policy canary in resources/opencode/README.md."},
}

func (h *Handlers) planDocument(path, _ string) (agentharness.PermissionPlanResult, func() error, error) {
	document, data, err := agentharness.LoadPermissionDocumentForRunner(path, h.Stdin, "opencode")
	if err != nil {
		return agentharness.PermissionPlanResult{}, nil, err
	}
	if document.Scope != "" && document.Scope != "user" {
		return agentharness.PermissionPlanResult{}, nil, fmt.Errorf("OpenCode supports only scope user, got %q", document.Scope)
	}
	live, err := h.Adapter.Load()
	if err != nil {
		return agentharness.PermissionPlanResult{}, nil, err
	}
	allow, ask, deny := agentharness.PermissionPatterns(document)
	desired := permissions.Policy{BashAllow: allow, BashAsk: ask, BashDeny: deny}
	result := agentharness.PlanPermissionProjection("opencode", document, data,
		agentharness.PermissionProjection{Allow: live.BashAllow, Ask: live.BashAsk, Deny: live.BashDeny}, []string{h.Adapter.SettingsPath}, PermissionPosture)
	return result, func() error { return h.Adapter.Save(desired, h.CLIVersion) }, nil
}
