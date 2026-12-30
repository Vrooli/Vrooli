// Package server puts the parts of the API together and serves them.
package server

import (
	"context"
	"net/http"

	"github.com/gorilla/handlers"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/vrooli/internal/operatorstate"
	accountH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/account"
	applyH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/apply"
	backupH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/backup"
	computersH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/computers"
	credentialsH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/credentials"
	firstjobH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/firstjob"
	fullsetupH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/fullsetup"
	gitsourceH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/gitsource"
	glossaryH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/glossary"
	handoffH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/handoff"
	healthH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/health"
	hostH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/host"
	houseH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/house"
	keysH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/keys"
	libraryH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/library"
	managedH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/managed"
	operatorinputsH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/operatorinputs"
	operatorstateH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/operatorstate"
	permissionsH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/permissions"
	readinessH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/readiness"
	releasecheckH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/releasecheck"
	setupH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/setup"
	supportH "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/support"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/checkup"
	computersdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/computers"
	credentialsdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/credentials"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/doors"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/engine"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/handoff"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/keystore"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/permissionowners"
	readinessdomain "github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/readiness"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/wiring"
)

// Server is the API: every part of it, joined to this computer.
type Server struct {
	router *mux.Router
	bridge *nodereach.Client
	// computers carries on with moves and waiting changes while main runs.
	computers *computersdomain.Service
	auth      authn.Config
}

// New joins the parts. auth says who may ask.
func New(auth authn.Config) *Server {
	srv := &Server{
		auth:   auth,
		router: mux.NewRouter(),
		bridge: nodereach.New(doors.Bridge()),
	}
	srv.setupRoutes()
	return srv
}

func (s *Server) setupRoutes() {
	// RESTException: ops_probe. Lifecycle probes and curl require these two
	// health endpoints without a generated client.
	s.router.HandleFunc("/health", healthH.Handler()).Methods("GET")
	s.router.HandleFunc("/api/v1/health", healthH.Handler()).Methods("GET")
	rooms := doors.House()
	apps := wiring.Library(rooms)
	elsewhere := targetproxy.Interceptor(s.bridge, apps.ThisComputer)
	operatorinputsH.Module(engine.ControlPlane{}, func(ctx context.Context) (string, error) {
		state, err := installation.LoadSettings(ctx)
		if err != nil {
			return "", err
		}
		return operatorstate.Revision(state), nil
	}, elsewhere).Mount(s.router)
	readinessH.Module(readinessdomain.Service{Evaluate: checkup.Readiness, Settled: checkup.Settled}, elsewhere).Mount(s.router)
	applyH.Module(engine.Selection(), elsewhere).Mount(s.router)
	credentialsH.Module(credentialsdomain.Service{ProvisionFn: checkup.ProvisionKey, DiagnoseFn: keystore.Diagnose, RevealFn: keystore.Reveal}, elsewhere).Mount(s.router)
	hosts := permissionowners.Host()
	hosts.ThisComputer = apps.ThisComputer
	hostH.Module(hosts, elsewhere).Mount(s.router)
	managedH.Module(wiring.Managed(apps.ThisComputer), elsewhere).Mount(s.router)
	fullsetupH.Module(wiring.FullSetup(apps.ThisComputer), elsewhere).Mount(s.router)
	releasecheckH.Module(wiring.ReleaseCheck(apps.ThisComputer), elsewhere).Mount(s.router)
	backupH.Module(wiring.WorkBackup(apps.ThisComputer)).Mount(s.router)
	permissionService := permissionowners.Service()
	operatorstateH.Module(permissionService, elsewhere).Mount(s.router)
	permissionsH.Module(permissionService, elsewhere).Mount(s.router)
	glossaryH.Module().Mount(s.router)
	handoffH.Module(handoff.Here(), elsewhere).Mount(s.router)
	s.router.Handle("/api/v2/handoff", handoffH.RESTHandoffHandler(handoff.Here())).Methods(http.MethodPost)
	changes := engine.ForLibrary(apps)
	libraryH.Module(apps, changes, libraryH.Others{Reach: s.bridge, Memory: &library.Remembered{Dir: installation.StateDir, Now: installation.Now}, Addresses: discovery.DefaultResolver()}).Mount(s.router)
	gitsourceH.Module(wiring.GitSource(func() authn.Config { return s.auth }, changes)).Mount(s.router)
	setupH.Module(wiring.Setup(apps, changes, engine.Unfinished), elsewhere).Mount(s.router)
	firstjobH.Module(wiring.FirstJobs(), elsewhere).Mount(s.router)
	houseH.Module(rooms, elsewhere).Mount(s.router)
	keys := wiring.Keys(apps)
	keysH.Module(keys, elsewhere).Mount(s.router)
	s.computers = wiring.Computers(s.bridge, func() authn.Config { return s.auth }, rooms, apps, changes, keys)
	apps.Elsewhere = s.computers.Asking
	computersH.Module(s.computers).Mount(s.router)
	computersH.MovingModule(s.computers.House(computersdomain.Here), elsewhere).Mount(s.router)
	wiring.Recovery(s.router)
	supporting, accounts := wiring.Support(apps)
	supportH.Module(supporting, elsewhere).Mount(s.router)
	accountH.Module(accounts, elsewhere).Mount(s.router)
	signin.Mount(s.router)
}

// securityHeadersMiddleware applies the baseline browser-facing API policy at
// one boundary so every handler, including errors and health probes, is safe.
func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-XSS-Protection", "0")
		next.ServeHTTP(w, r)
	})
}

// Handler verifies the caller before deciding whether the address may see anything.
func (s *Server) Handler() http.Handler {
	api := authn.Middleware(s.auth)(signin.RequireAddress(s.router))
	return handlers.RecoveryHandler()(securityHeadersMiddleware(api))
}

// Handle serves everything below a path. Connect handlers and the test routing
// own a whole subtree, and the router's own Handle matches one path only.
func (s *Server) Handle(path string, handler http.Handler) {
	s.router.PathPrefix(path).Handler(handler)
}

// Work carries on with moves and waiting changes until ctx ends.
func (s *Server) Work(ctx context.Context) { s.computers.Work(ctx) }
