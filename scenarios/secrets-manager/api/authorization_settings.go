//nolint:gofumpt // golangci-lint's bundled formatter disagrees with the pinned formatter.
package main

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
)

// authorizationSettingsView is the operator-facing shape of the policy. It says
// what is in force, where it came from, and how to change it, so Settings can
// present the dial honestly instead of guessing.
type authorizationSettingsView struct {
	Mode         PolicyMode `json:"mode"`
	Source       string     `json:"source"`
	SettingsPath string     `json:"settings_path,omitempty"`
	// Open is the deliberate testing and pre-maturity mode. It verifies no
	// identity and grants every capability. The field is named plainly so no
	// screen can present it as anything softer than it is.
	OpenModeAvailable bool     `json:"open_mode_available"`
	Modes             []string `json:"modes"`
	// AgentTrustedByDefault states the first-class agent default: a verified
	// agent is trusted in every mode, independent of open. ProtectedSecrets
	// names the specific items that stay withheld (IDs only, never values).
	AgentTrustedByDefault bool     `json:"agent_trusted_by_default"`
	ProtectedSecrets      []string `json:"protected_secrets,omitempty"`
}

func currentAuthorizationSettingsView() authorizationSettingsView {
	policy := authorizationPolicy.Current()
	return authorizationSettingsView{
		Mode:                  policy.Mode(),
		Source:                authorizationPolicy.Source(),
		SettingsPath:          authorizationPolicy.Path(),
		OpenModeAvailable:     true,
		Modes:                 []string{string(PolicyModeStrict), string(PolicyModeOpen)},
		AgentTrustedByDefault: true,
		ProtectedSecrets:      ProtectedSecrets(),
	}
}

// getAuthorizationSettings reports the effective policy. Reading it is a
// metadata operation; the request still passes the boundary so a locked-down
// deployment never leaks configuration to an anonymous caller.
func (h *passwordManagerHandlers) getAuthorizationSettings(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, currentAuthorizationSettingsView())
}

// updateAuthorizationSettings changes the policy. Turning the product open is a
// privileged act, so it is gated by the same approver rule as a grant and it is
// recorded. A database test lease cannot isolate a process-wide policy change.
func (h *passwordManagerHandlers) updateAuthorizationSettings(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeVaultError(w, err)
		return
	}
	mode, err := parsePolicyMode(body.Mode)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	if database.IsTestMode(r.Context()) {
		writeVaultError(w, errAccessDenied)
		return
	}
	if err := preparePrivateMode(r, mode); err != nil {
		writeVaultError(w, err)
		return
	}
	if _, err := authorizationPolicy.SetMode(mode, true); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, actor := requestIdentity(r)
	h.manager.recordAudit(r.Context(), auditEvent{
		WorkspaceID: workspace, ActorID: actor, Action: "authorization.mode.set",
		Outcome: "success", Detail: "authorization mode set to " + string(mode),
	})
	writeJSON(w, http.StatusOK, currentAuthorizationSettingsView())
}

// registerAuthorizationSettingsRoutes wires the policy dial onto the API.
func (h *passwordManagerHandlers) registerAuthorizationSettingsRoutes(r *mux.Router) {
	r.HandleFunc("/settings/authorization", h.getAuthorizationSettings).Methods(http.MethodGet)
	r.HandleFunc("/settings/authorization", h.confirmPassword(h.updateAuthorizationSettings)).Methods(http.MethodPut)
}

func preparePrivateMode(r *http.Request, mode PolicyMode) error {
	if v, ok := r.Context().Value(privateSettingsKey{}).(*privateVault); ok && mode == PolicyModeStrict && authorizationPolicy.Current().Open() {
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.endOpenMode(r.Context())
	}
	return nil
}
