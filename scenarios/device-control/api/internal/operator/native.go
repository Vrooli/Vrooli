package operator

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/cli-core/cliutil"
	agents "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/agents/agents_v1connect"
	auth "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/auth/auth_v1connect"
	devices "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/devices/devices_v1connect"
	evidence "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/evidence/evidence_v1connect"
	flows "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/flows/flows_v1connect"
	sessions "github.com/vrooli/vrooli/packages/proto/gen/go/device-control/v1/sessions/sessions_v1connect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
)

// Native protects both REST and Connect registrations belonging to this
// module. A new procedure defaults to write scope. Named service gateways,
// validation jobs and Web Console workspaces have separate role verifiers.
func Native(m module.Module) module.Module {
	return protect(m, func(r *http.Request) bool {
		// StartAgent validates the exact server-held target grant and checks
		// it again at every effect. No other command accepts this evidence.
		if r.Method == http.MethodPost && (r.URL.Path == "/api/v1/agents/start" || r.URL.Path == agents.AgentServiceStartAgentProcedure) {
			if offered(r, cliutil.HeaderAgentIdentityToken, cliutil.HeaderWorkspaceTargetCredential) {
				return true
			}
		}
		_, ok := authorize(r, readRequest(r))
		return ok
	})
}

// Private is for local desktop RPC. Account admission uses a dedicated
// pinned Unix service. Web Console connects on its authenticated IPC peer.
func Private(m module.Module) module.Module {
	return protect(m, func(r *http.Request) bool {
		if !Local(r.Context()) {
			return false
		}
		_, ok := Authorize(r)
		return ok
	})
}

func readRequest(r *http.Request) bool {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		// Adapter checks can enumerate attached hardware. Require the same
		// permission as explicit discovery on both REST and RPC.
		return r.URL.Path != "/api/v1/strategies"
	}
	switch r.URL.Path {
	case auth.AuthenticationServiceListProfilesProcedure, auth.AuthenticationServiceGetProfileProcedure,
		devices.DeviceServiceListDevicesProcedure, devices.DeviceServiceInspectDeviceProcedure, devices.DeviceServiceInspectSystemInventoryProcedure,
		devices.DeviceServicePlanDeviceProcedure, devices.DeviceServiceSurfaceDeviceProcedure,
		sessions.SessionServiceListSessionsProcedure, evidence.EvidenceServiceListAuditProcedure,
		flows.FlowServiceListSavedFlowsProcedure, flows.FlowServiceGetSavedFlowProcedure:
		return true
	}
	return false
}

// WithDeadline limits a previously authorized request, including any stream
// or long-running command, to its verified principal's remaining lifetime.
func WithDeadline(r *http.Request) (*http.Request, context.CancelFunc) {
	if p, ok := identity.PrincipalFromContext(r.Context()); ok && !p.ExpiresAt.IsZero() {
		ctx, cancel := context.WithDeadline(r.Context(), p.ExpiresAt)
		return r.WithContext(ctx), cancel
	}
	return r, func() {}
}

func protect(m module.Module, admit func(*http.Request) bool) module.Module {
	mount := m.Mount
	m.Mount = func(router *mux.Router) {
		group := router.NewRoute().Subrouter()
		group.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Cache-Control", "private, no-store")
				if !admit(r) {
					code := "owner_required"
					if strings.HasPrefix(r.URL.Path, "/vrooli.") {
						code = "permission_denied"
					}
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(http.StatusForbidden)
					_ = json.NewEncoder(w).Encode(map[string]string{"code": code, "message": "Open a private Device Control session or supply the required operator permission."})
					return
				}
				r, cancel := WithDeadline(r)
				defer cancel()
				next.ServeHTTP(w, r)
			})
		})
		mount(group)
	}
	return m
}
