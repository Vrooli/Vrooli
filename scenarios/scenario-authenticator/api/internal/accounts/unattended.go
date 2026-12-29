package accounts

import (
	"context"
	"os"
	"path/filepath"
	"slices"

	"github.com/vrooli/api-core/serviceprincipal"
)

// Setup and `service-principals sync --apply` issue the principals scenarios
// declare without anyone typing a password. That is a policy the operator has
// on and can turn off (VROOLI_AGENT_SERVICE_PRINCIPAL_ADMIN=0). This file is
// its bound: what may be issued to a session that has no password.

// unattendedScopes is every scope such a principal may carry. It is a list of
// what is allowed, so a new scope takes a password until it is added here. None
// of these changes an account or spends money, and none may.
//
// Declared today and left out, because it does:
// compute-manager:deployment-lifecycle (rents computers),
// treasury:x402-authorize, -cancel and -settle (move payments),
// lpbs:account-credit.lifecycle, lpbs:credits.grant-accepted-crypto-receipt,
// lpbs:ai-inference.call, lpbs:ai-inference.run-assertion.issue and
// lpbs:browser-session.settle-and-receipt (give or use up credit),
// lpbs:admin-recovery.reset (resets an administrator), and
// notification-hub:root-rebaseline (the operator's own approval).
var unattendedScopes = map[string]bool{
	"agent-manager:browser-evidence.attest": true, "agent-manager:browser-pane.delegate": true,
	"agent-manager:browser-tab-consent": true, "agent-manager:inference-policy.resolve": true,
	"agent-manager:managed-review.admission": true, "agent-manager:managed-review.callback": true,
	"agent-manager:write":                    true,
	"device-control:browser-evidence.verify": true, "device-control:browser-pane.issue": true,
	"device-control:browser-workflows": true, "device-control:capture": true, "device-control:verifications.run": true,
	"integration-hub:mail.binding.resolve": true, "integration-hub:mail.modify": true,
	"integration-hub:mail.read": true, "integration-hub:mail.send": true,
	"integration-hub:provider-account.resolve": true,
	"lpbs:analytics.read":                      true, "lpbs:deployment.manage": true, "lpbs:release.manage": true,
	"lpbs:remote-profiles.proxy": true, "lpbs:remote-profiles.reconcile": true,
	"money-ledger:compute-invoice": true, "money-ledger:write": true,
	"notification-hub:ask-read": true, "notification-hub:send": true,
	"personal-planner:time-requests": true, "research-desk:read": true,
	"scenario-to-android:read": true, "scenario-to-android:write": true, "scenario-to-cloud:read": true,
	"scenario-to-desktop:candidate-artifacts:write": true, "scenario-to-desktop:read": true,
	"test-genie:qualification":   true,
	"treasury:x402-receipt-read": true,
	"vrooli-bridge:dispatch":     true, "vrooli-events:publish": true,
	"vrooli-mail:verification-code.read": true, "vrooli-mail:write": true,
	"web-console:read": true, "web-console:write": true,
}

// TreeDeclarations reads what the tree under root declares: the control plane's
// file and each scenario's. A file that cannot be read declares nothing, so one
// broken file holds back only its own principals.
func TreeDeclarations(root string) func() []serviceprincipal.Declaration {
	return func() []serviceprincipal.Declaration {
		file := filepath.FromSlash(serviceprincipal.DeclarationFile)
		paths, _ := filepath.Glob(filepath.Join(root, "scenarios", "*", file))
		var declared []serviceprincipal.Declaration
		for _, path := range append(paths, filepath.Join(root, file)) {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			if found, err := serviceprincipal.ParseDeclarations(data); err == nil {
				declared = append(declared, found...)
			}
		}
		return declared
	}
}

// unattendedRefusal says why profile may not be issued without a password, or
// nothing when it may: the tree declares exactly this principal, resource,
// audience and scopes, and every scope is on the list.
func (s *Service) unattendedRefusal(ctx context.Context, profile ServicePrincipalProfile) string {
	switch {
	case s.unattendedOff:
		return "turned_off"
	case s.declarations == nil:
		return "no_declarations"
	}
	audience, err := s.resolveAudience(ctx, "default", profile.Resource)
	if err != nil {
		return "unknown_resource"
	}
	if slices.ContainsFunc(profile.Scopes, func(scope string) bool { return !unattendedScopes[scope] }) {
		return "scope_needs_password"
	}
	declared := false
	for _, d := range s.declarations() {
		if d.Name != profile.Name {
			continue
		}
		if d.Resource != profile.Resource || d.Audience != audience || !sameSet(d.Scopes, profile.Scopes) {
			return "differs_from_declaration"
		}
		declared = true
	}
	if !declared {
		return "not_declared"
	}
	return ""
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}
