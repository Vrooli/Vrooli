package browser

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/capture/captureconnect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

// Browser archives and profiles belong to the local operator. Remote
// account users and delegated tools use their own partitioned surfaces.
func isPrivateOwner(r *http.Request) bool {
	_, ok := operator.Authorize(r)
	return ok && operator.Local(r.Context())
}

func privateOwner(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isPrivateOwner(r) {
			http.Error(w, "Private owner connection required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Restrict delegation to named procedures. Service requests must never reach
// a human account's token, BYOK or consent middleware.
func admitBrowserRPC(next http.Handler, owner chi.Middlewares, verifier authn.TokenVerifier) http.Handler {
	local := owner.Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPrivateOwner(r) {
			local.ServeHTTP(w, r)
			return
		}
		if r.Method == http.MethodPost && r.URL.EscapedPath() == captureconnect.CaptureServiceCaptureProcedure &&
			len(r.Header.Values("Authorization")) == 1 && strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			// Capture verifies the dedicated scope and reserves the caller's quota.
			next.ServeHTTP(w, r)
			return
		}
		if admitted, err := agentaccess.AdmitProgramRuntime(r, verifier); err == nil {
			next.ServeHTTP(w, admitted)
			return
		}
		http.Error(w, "Private owner or scoped service authorization required", http.StatusForbidden)
	})
}
