package handlers

import (
	"net/http"
	"os"
	"strings"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scopecatalog"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
)

const machineWriteCapability = "system-monitor:write"

// requireMachineMutationOperator protects machine lifecycle mutations when
// authentication is configured for this deployment (desktop local session,
// hosted providers, or multi-user scenario authenticator). The local
// evaluation server has no providers configured and remains unchanged; a
// production rollout that enables authn cannot let an anonymous network caller
// rename, re-grant or forget machines through Vega's server-side Bridge client.
func (h *MetricsHandler) requireMachineMutationOperator(w http.ResponseWriter, r *http.Request) bool {
	cfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		httputil.HandleError(w, h.log, r, apierrors.Unavailable("machine authorization configuration"))
		return false
	}
	if !cfg.Enabled() {
		if h.config != nil && h.config.IsProduction() {
			httputil.HandleError(w, h.log, r, apierrors.Unavailable("machine authorization configuration"))
			return false
		}
		return true
	}
	principal, authErr := cfg.Authenticate(r.Context(), r)
	if authErr != nil || !principal.IsVerified() || !principal.IsHuman() {
		httputil.HandleError(w, h.log, r, apierrors.Unauthorized("Sign in with a verified local operator session to manage machines."))
		return false
	}
	if principal.Source != identity.SourcePersonalLocal && len(principal.Scopes) > 0 && !scopecatalog.Resolve(principal.Scopes, machineWriteCapability) {
		httputil.HandleError(w, h.log, r, apierrors.Forbidden("This session cannot change machine links or permissions."))
		return false
	}
	if strings.TrimSpace(r.Header.Get("X-Agent-Identity-Token")) != "" {
		httputil.HandleError(w, h.log, r, apierrors.Forbidden("Attached agents cannot change machine links or permissions."))
		return false
	}
	return true
}
