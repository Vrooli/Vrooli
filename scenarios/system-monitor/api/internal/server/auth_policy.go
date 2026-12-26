package server

import (
	"errors"
	"net/http"
	"os"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/scopecatalog"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/httputil"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/logx"
)

const (
	systemMonitorRead        = "system-monitor:read"
	systemMonitorWrite       = "system-monitor:write"
	systemMonitorDestructive = "system-monitor:destructive"
)

// apiAuthPolicy is the single admission boundary for the Vega HTTP API.
//
// Local evaluation and single-user desktop usage without configured providers
// keep the historical trusted-local behavior. Once authentication is
// configured (desktop local-session token or hosted providers), every
// non-public route is authenticated and requires the manifest-derived
// read/write/destructive capability for its operation. A production process
// with no configured authentication fails closed rather than exposing host
// readings, logs, settings or machine lifecycle mutations on the network.
type apiAuthPolicy struct {
	cfg        authn.Config
	configErr  error
	production bool
	log        logx.Logger
}

type apiAuthEffect string

const (
	authEffectRead        apiAuthEffect = systemMonitorRead
	authEffectWrite       apiAuthEffect = systemMonitorWrite
	authEffectDestructive apiAuthEffect = systemMonitorDestructive
)

type apiAuthRoute struct {
	public bool
	effect apiAuthEffect
}

func newAPIAuthPolicy(cfg *config.Config, log logx.Logger) *apiAuthPolicy {
	production := cfg != nil && cfg.IsProduction()
	authCfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		if log != nil {
			log.Error("API authorization configuration is invalid", "error", err)
		}
		return &apiAuthPolicy{configErr: err, production: production, log: log}
	}
	return &apiAuthPolicy{cfg: authCfg, production: production, log: log}
}

func (p *apiAuthPolicy) middleware(next http.Handler) http.Handler {
	if p == nil {
		return next
	}
	authMiddleware := authn.Middleware(p.cfg)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		route := classifyAPIAuthRoute(r)
		if route.public {
			authMiddleware(next).ServeHTTP(w, r)
			return
		}
		if p.configErr != nil {
			writeAPIAuthFailure(w, r, p.log, http.StatusServiceUnavailable, "API authorization configuration is unavailable.")
			return
		}
		if !p.cfg.Enabled() {
			if p.production {
				writeAPIAuthFailure(w, r, p.log, http.StatusServiceUnavailable, "API authorization is not configured for this production deployment.")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		checked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := identity.PrincipalFromContext(r.Context())
			if !ok || !principal.IsVerified() {
				writeAPIAuthFailure(w, r, p.log, http.StatusUnauthorized, "Sign in with a verified operator session to use this API.")
				return
			}
			if !principalAllowsEffect(principal, route.effect) {
				writeAPIAuthFailure(w, r, p.log, http.StatusForbidden, "This session does not hold the capability required for this operation.")
				return
			}
			next.ServeHTTP(w, r)
		})
		authMiddleware(checked).ServeHTTP(w, r)
	})
}

func principalAllowsEffect(principal identity.Principal, effect apiAuthEffect) bool {
	if !principal.IsVerified() {
		return false
	}
	// A verified desktop local session is the owner of this machine and uses
	// the manifest's personal_local mode without coarse scopes.
	if principal.Source == identity.SourcePersonalLocal {
		return principal.IsHuman()
	}
	return scopecatalog.Resolve(principal.Scopes, string(effect))
}

// classifyAPIAuthRoute names the public exceptions and required capability for
// one request. Health probes remain public for lifecycle supervisors. The
// hosted-account endpoint has its own verified-owner flow in mountHostedAccount.
// Owner-alert routes verify a per-session Agent Manager identity token inside
// the handler and are deliberately not satisfied by a generic browser session.
func classifyAPIAuthRoute(r *http.Request) apiAuthRoute {
	if r == nil {
		return apiAuthRoute{public: true}
	}
	if r.Method == http.MethodOptions {
		return apiAuthRoute{public: true}
	}
	path := r.URL.Path
	switch {
	case path == "/health", path == "/api/v1/health":
		return apiAuthRoute{public: true}
	case path == "/api/v1/auth/hosted/account":
		return apiAuthRoute{public: true}
	case strings.HasPrefix(path, "/api/v1/owner/"):
		return apiAuthRoute{public: true}
	case strings.HasPrefix(path, "/vrooli."):
		return apiAuthRoute{effect: connectProcedureEffect(path)}
	case strings.HasPrefix(path, "/api/v1/"), strings.HasPrefix(path, "/debug/pprof"):
		return apiAuthRoute{effect: restRouteEffect(r.Method, path)}
	default:
		return apiAuthRoute{public: true}
	}
}

func restRouteEffect(method, path string) apiAuthEffect {
	if method == http.MethodGet || method == http.MethodHead {
		return authEffectRead
	}
	if path == "/api/v1/compute/preview" {
		return authEffectRead
	}
	if strings.HasSuffix(path, "/maintenance/metrics/retention/apply") || strings.HasSuffix(path, "/maintenance/metrics/compaction/apply") {
		return authEffectDestructive
	}
	return authEffectWrite
}

func connectProcedureEffect(path string) apiAuthEffect {
	trimmed := strings.TrimPrefix(path, "/vrooli.system_monitor.v1.")
	servicePart, method, ok := strings.Cut(trimmed, "/")
	if !ok {
		return authEffectWrite
	}
	servicePart = strings.Trim(servicePart, "/")
	if index := strings.LastIndex(servicePart, "."); index >= 0 {
		servicePart = servicePart[index+1:]
	}
	switch servicePart {
	case "HealthService", "MetricsService", "DeviceGraphService", "LogsService", "ForensicsService":
		return authEffectRead
	case "MaintenanceService":
		if method == "MetricsRetentionApply" || method == "MetricsCompactionApply" {
			return authEffectDestructive
		}
		return authEffectRead
	case "ReportsService":
		if method == "GenerateReport" {
			return authEffectWrite
		}
		return authEffectRead
	case "SettingsService":
		switch method {
		case "UpdateSettings", "ResetSettings", "SetMaintenanceState":
			return authEffectWrite
		default:
			return authEffectRead
		}
	case "CapacityService":
		if method == "SetCapacityPolicy" {
			return authEffectWrite
		}
		return authEffectRead
	case "AlertsService":
		if method == "AcknowledgeAlert" {
			return authEffectWrite
		}
		return authEffectRead
	case "InvestigationsService":
		switch method {
		case "TriggerInvestigation", "UpdateInvestigationStatus", "UpdateInvestigationFindings",
			"UpdateInvestigationProgress", "AddInvestigationStep", "ResetCooldown",
			"UpdateCooldownPeriod", "UpdateTrigger", "StopAgent":
			return authEffectWrite
		default:
			return authEffectRead
		}
	case "ScriptsService":
		switch method {
		case "UpdateScript", "ExecuteScript", "PruneRuns":
			return authEffectWrite
		default:
			return authEffectRead
		}
	default:
		// Unknown procedures fail closed to a write capability instead of
		// inheriting a read classification from an unverified descriptor.
		return authEffectWrite
	}
}

func writeAPIAuthFailure(w http.ResponseWriter, r *http.Request, log logx.Logger, status int, message string) {
	if r != nil && strings.HasPrefix(r.URL.Path, "/vrooli.") {
		code := connect.CodeUnauthenticated
		switch status {
		case http.StatusForbidden:
			code = connect.CodePermissionDenied
		case http.StatusServiceUnavailable:
			code = connect.CodeUnavailable
		}
		err := connect.NewErrorWriter().Write(w, r, connect.NewError(code, errors.New(message)))
		if err != nil {
			http.Error(w, message, status)
		}
		return
	}
	var apiErr *apierrors.APIError
	switch status {
	case http.StatusForbidden:
		apiErr = apierrors.Forbidden(message)
	case http.StatusServiceUnavailable:
		apiErr = apierrors.Unavailable("API authorization")
		apiErr.UserMessage = message
		apiErr.Recovery = apierrors.RecoveryCheckConfig
	default:
		apiErr = apierrors.Unauthorized(message)
	}
	httputil.HandleError(w, log, r, apiErr)
}
