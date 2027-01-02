package server

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browsersession"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/scopecatalog"
	"github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/capacity/capacityconnect"
	tasksconnect "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks/tasks_v1connect"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/apierrors"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/config"
	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/handlers"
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
// Without configured providers the plain readings are open to anyone, and
// everything else without proof to this computer and the devices at home: see
// fromHere, fromHome and reads. Planning, the queue and what other apps answer
// stay with this computer. Once authentication is
// configured (desktop local-session token or hosted providers), every
// non-public route is authenticated and requires the manifest-derived
// read/write/destructive capability for its operation. A production process
// with no configured authentication fails closed rather than exposing host
// readings, logs, settings or machine lifecycle mutations on the network.
//
// None of that is asked about a call from another computer: see carried.
type apiAuthPolicy struct {
	// cfg is the sign-in this deployment demands, if any.
	cfg authn.Config
	// signIn also knows the owner's sign-in, which counts whether or not the
	// deployment demands one.
	signIn authn.Config
	// callers knows who asks from another computer. Without it nobody there may.
	callers    authn.Provider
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
	// unsigned says what a caller without proof may do.
	unsigned unsignedRule
	// here is for what only a program or a person at this computer may ask,
	// whatever proof comes with it.
	here bool
}

type unsignedRule int

const (
	// unsignedByMode follows the deployment. Where no sign-in is set up this
	// computer and the devices at home may do it all, and anyone may see the
	// plain readings.
	unsignedByMode unsignedRule = iota
	// unsignedHere is for changing the queue. Where no sign-in is set up this
	// computer may, and a device at home signs in, as it does to plan.
	unsignedHere
	// unsignedIsPerson is for planning, which works at this computer without
	// signing in, in every deployment. An agent is still an agent, with its own
	// rights. What costs money asks for real proof where it is paid.
	unsignedIsPerson
)

func newAPIAuthPolicy(cfg *config.Config, log logx.Logger) *apiAuthPolicy {
	production := cfg != nil && cfg.IsProduction()
	callers := newCarriedCallers(agentStateDir())
	authCfg, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		if log != nil {
			log.Error("API authorization configuration is invalid", "error", err)
		}
		return &apiAuthPolicy{callers: callers, configErr: err, production: production, log: log}
	}
	return &apiAuthPolicy{cfg: authCfg, signIn: authCfg.WithOwnerSignIn(systemMonitorScenario), callers: callers, production: production, log: log}
}

func (p *apiAuthPolicy) middleware(next http.Handler) http.Handler {
	if p == nil {
		return next
	}
	authMiddleware := authn.Middleware(p.signIn)
	asPerson := authn.UIAvailabilityFallback(next)
	carried := p.carried(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if nodecaller.Carried(r) {
			carried.ServeHTTP(w, r)
			return
		}
		route := classifyAPIAuthRoute(r)
		if route.public {
			authMiddleware(next).ServeHTTP(w, r)
			return
		}
		if route.here && !fromHere(r) {
			writeAPIAuthFailure(w, r, p.log, http.StatusForbidden, "This can only be asked at this computer.")
			return
		}
		if p.configErr != nil {
			writeAPIAuthFailure(w, r, p.log, http.StatusServiceUnavailable, "API authorization configuration is unavailable.")
			return
		}
		if !p.cfg.Enabled() && p.production {
			writeAPIAuthFailure(w, r, p.log, http.StatusServiceUnavailable, "API authorization is not configured for this production deployment.")
			return
		}
		checked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			principal, ok := identity.PrincipalFromContext(r.Context())
			if route.unsigned == unsignedIsPerson && showsAgent(r) {
				if provenance.FromContext(r.Context()).IsVerifiedAgent() {
					next.ServeHTTP(w, r)
					return
				}
				writeAPIAuthFailure(w, r, p.log, http.StatusUnauthorized, "This agent's identity could not be verified.")
				return
			}
			signedIn := ok && principal.IsVerified()
			switch {
			case signedIn && principalAllowsEffect(principal, route.effect):
				next.ServeHTTP(w, r)
			// Where nobody has to sign in, having done so takes nothing away.
			case signedIn && (p.cfg.Enabled() || !p.admitsUnsigned(route, r)):
				writeAPIAuthFailure(w, r, p.log, http.StatusForbidden, "This session does not hold the capability required for this operation.")
			case !p.admitsUnsigned(route, r):
				if p.ownerMaySignIn() {
					w.Header().Set(signInHeader, "owner")
				}
				writeAPIAuthFailure(w, r, p.log, http.StatusUnauthorized, "Sign in with a verified operator session to use this API.")
			case route.unsigned == unsignedIsPerson:
				asPerson.ServeHTTP(w, r)
			default:
				next.ServeHTTP(w, r)
			}
		})
		authMiddleware(checked).ServeHTTP(w, r)
	})
}

func (p *apiAuthPolicy) admitsUnsigned(route apiAuthRoute, r *http.Request) bool {
	switch route.unsigned {
	case unsignedIsPerson:
		return fromHere(r)
	case unsignedHere:
		return !p.cfg.Enabled() && fromHere(r)
	}
	return !p.cfg.Enabled() && (isReading(route, r) || fromHere(r) || fromHome(r))
}

// opensToHome says whether any device at home can get in without signing in.
func (p *apiAuthPolicy) opensToHome() bool {
	return p.configErr == nil && !p.cfg.Enabled() && !p.production
}

// signInHeader marks the one refusal that the owner's sign-in at
// browsersession.DoorPath lifts. A page then asks for it and sends the same
// request again.
const signInHeader = "X-Vrooli-Sign-In"

// ownerMaySignIn is false in the packaged desktop app, whose session is its
// only proof.
func (p *apiAuthPolicy) ownerMaySignIn() bool {
	return slices.ContainsFunc(p.signIn.Providers, func(provider authn.Provider) bool {
		return provider != nil && provider.Source() == identity.SourceScenarioAuthenticator
	})
}

// fromHere says whether a request without proof may count as the person at this
// computer. The connection and the name it asked for must both be this
// computer's, or a web page could get in under a name it points here. A browser
// also says which page asks, and that must be one of our own. It never says who
// asks: every program here, an agent that hides its token too, looks the same.
func fromHere(r *http.Request) bool {
	return !nodecaller.Carried(r) && authn.FromThisComputer(r) &&
		(len(r.Header.Values("Origin")) == 0 || apihttp.MatchesWebSocketOrigin(r))
}

// fromHome says whether a request comes from a device in the home network, or
// from this computer under its network address. It is asked through our page
// server, which states the caller and the name the browser used, or directly.
//
// The name must be a private number or this computer's own name. A website can
// point any other name here, and would then pass for our page. A tunnel or proxy
// shows in its headers, in the public address of its caller, or in a second
// address. A browser names the asking page on every request that changes
// something, so one without a page only looks.
//
// It never says who asks: a guest's phone on the same network looks the same.
func fromHome(r *http.Request) bool {
	if nodecaller.Carried(r) {
		return false
	}
	for name := range r.Header {
		if strings.HasPrefix(name, "Cf-") || name == "Forwarded" || name == "X-Real-Ip" || name == "Via" {
			return false
		}
	}
	if len(r.Header.Values("Origin")) == 0 {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			return false
		}
	} else if !apihttp.MatchesWebSocketOrigin(r) {
		return false
	}
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	caller, name := peer.Addr().Unmap(), r.Host
	callers, names := r.Header.Values("X-Forwarded-For"), r.Header.Values("X-Forwarded-Host")
	if len(callers) != 0 || len(names) != 0 {
		// Only a page server on this computer is believed about its caller.
		if !caller.IsLoopback() || len(callers) != 1 || len(names) != 1 {
			return false
		}
		if caller, err = netip.ParseAddr(strings.TrimSpace(callers[0])); err != nil {
			return false
		}
		caller, name = caller.Unmap(), names[0]
	}
	return (caller.IsLoopback() || atHome(caller)) && namesThisComputerAtHome(name)
}

// atHome says whether an address exists only inside a local network.
func atHome(address netip.Addr) bool {
	return address.IsPrivate() || address.IsLinkLocalUnicast()
}

func namesThisComputerAtHome(authority string) bool {
	name := strings.TrimSpace(authority)
	if host, _, err := net.SplitHostPort(name); err == nil {
		name = host
	}
	if address, err := netip.ParseAddr(strings.Trim(name, "[]")); err == nil {
		return atHome(address.Unmap())
	}
	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		return false
	}
	own, _, _ := strings.Cut(hostname, ".")
	name = strings.TrimSuffix(name, ".")
	return strings.EqualFold(name, own) || strings.EqualFold(name, own+".local")
}

// seesAsThePersonHere says whether another app on this computer may take a
// request for one of the person at it. The owner may see everything anyway, and
// the proof they bring through a tunnel is good for this app only.
func seesAsThePersonHere(r *http.Request) bool {
	principal, _ := identity.PrincipalFromContext(r.Context())
	return fromHere(r) || !nodecaller.Carried(r) && authn.ProvenOwner(principal, systemMonitorDestructive)
}

// showsAgent says whether a call carries any agent identity, proven or not.
func showsAgent(r *http.Request) bool {
	return provenance.FromContext(r.Context()).IsAgent() || provenance.OperationProofOffered(r.Context()) ||
		len(r.Header.Values("X-Agent-Identity-Token")) > 0
}

func principalAllowsEffect(principal identity.Principal, effect apiAuthEffect) bool {
	if !principal.IsVerified() {
		return false
	}
	// The owner's own sign-in, the desktop session among them, carries no coarse
	// scopes and needs none.
	return authn.ProvenOwner(principal, string(effect)) || scopecatalog.Resolve(principal.Scopes, string(effect))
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
	case strings.HasPrefix(path, browsersession.DoorPath):
		// Signing in is how a caller gets proof, so it cannot ask for any.
		return apiAuthRoute{public: true}
	case strings.HasPrefix(path, "/api/v1/owner/"):
		return apiAuthRoute{public: true}
	case strings.HasPrefix(path, "/vrooli."):
		return apiAuthRoute{effect: connectProcedureEffect(path), unsigned: connectUnsignedRule(path), here: path == tasksconnect.TaskServiceRestTasksProcedure}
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
	if strings.HasSuffix(path, "/maintenance/metrics/retention/apply") || strings.HasSuffix(path, "/maintenance/metrics/compaction/apply") {
		return authEffectDestructive
	}
	return authEffectWrite
}

func connectUnsignedRule(path string) unsignedRule {
	service, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if service == tasksconnect.TaskServiceName || !strings.HasPrefix(service, "vrooli.system_monitor.") {
		return unsignedIsPerson
	}
	switch path {
	case capacityconnect.CapacityServiceQueueJobProcedure, capacityconnect.CapacityServiceQueueKindJobProcedure,
		capacityconnect.CapacityServiceControlJobProcedure:
		return unsignedHere
	}
	return unsignedByMode
}

func connectProcedureEffect(path string) apiAuthEffect {
	if !strings.HasPrefix(path, "/vrooli.system_monitor.") {
		// The app that owns it decides about its own calls. This is only the
		// right to use this app to make them.
		if handlers.RelayReads(path) {
			return authEffectRead
		}
		return authEffectWrite
	}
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
		// These match the command list Bridge reads, so a caller needs the same
		// permission here as on the way in. A typed command can do anything its
		// user can, which is why it is not an ordinary write.
		switch method {
		case "QueueJob":
			return authEffectDestructive
		case "SetCapacityPolicy", "QueueKindJob", "ControlJob":
			return authEffectWrite
		}
		return authEffectRead
	case "TaskService":
		// A task can be a typed command on any computer, so planning or
		// changing one asks for the same as a typed command does.
		switch method {
		case "PlanTask", "UpdateTask", "StartTrial", "RestTasks":
			return authEffectDestructive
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
