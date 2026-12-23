package desktophelper

import (
	"strings"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/environment"
)

// DesktopConsentEnv is the single source of truth for whether the desktop
// surface asks a person to approve access through an on-screen dialog. Every
// interactive desktop confirmation reads it, so the policy lives in one place
// instead of being re-encoded at each prompt.
const DesktopConsentEnv = "DEVICE_CONTROL_DESKTOP_CONSENT"

// InteractiveDesktopConsent reports whether a desktop operation must be
// approved through an on-screen dialog. The default is disabled: an agent is
// already running as this machine's user, so it is already authorized to use
// its own desktop, and gating that behind a human click only blocks the agent.
// Disabling the dialog never removes a structural check — the calling peer must
// still be the owning OS principal, the login and session must still be valid,
// and a Portal identity must still satisfy its own policy. Set the variable to
// "required" (or "on"/"true"/"1"/"yes") to restore the dialogs.
func InteractiveDesktopConsent(env environment.Reader) bool {
	switch strings.ToLower(strings.TrimSpace(environment.Value(env, DesktopConsentEnv))) {
	case "required", "on", "true", "1", "yes":
		return true
	default:
		return false
	}
}
