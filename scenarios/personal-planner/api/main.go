package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"

	repocontract "github.com/vrooli/repo-contract-go"

	"personal-planner/internal/calendar"
	"personal-planner/internal/middleware"
	"personal-planner/internal/module"
	"personal-planner/internal/modules"
	"personal-planner/internal/portability"
	"personal-planner/internal/review"
	"personal-planner/internal/server"
	"personal-planner/internal/workspaceaccess"

	"github.com/vrooli/api-core/schedule"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/browsersession"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/localhttp"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/projectmeta"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	accessH "personal-planner/handlers/access"
	calendarH "personal-planner/handlers/calendar"
	commitmentsH "personal-planner/handlers/commitments"
	focusH "personal-planner/handlers/focus"
	forecastsH "personal-planner/handlers/forecasts"
	goalsH "personal-planner/handlers/goals"
	healthH "personal-planner/handlers/health"
	integrationsH "personal-planner/handlers/integrations"
	portabilityH "personal-planner/handlers/portability"
	portfolioReadH "personal-planner/handlers/portfolioread"
	reviewH "personal-planner/handlers/review"
	searchH "personal-planner/handlers/search"
	sharingH "personal-planner/handlers/sharing"
	sourceintakeH "personal-planner/handlers/sourceintake"
	workH "personal-planner/handlers/work"
	workspaceH "personal-planner/handlers/workspace"
	testfixtures "personal-planner/internal/testfixtures"
)

// scenarioStorageRoots resolves all filesystem storage classes once at
// startup. Domain file stores receive the routed roots and select the
// request-appropriate class at their own storage seam.
func scenarioStorageRoots() (storage.Paths, error) {
	resolver, err := storage.NewResolver(storage.ResolverConfig{
		AppID:   "vrooli",
		Profile: storage.ProfileAuto,
	})
	if err != nil {
		return storage.Paths{}, fmt.Errorf("create storage resolver: %w", err)
	}
	scenarioID, err := storage.ScenarioNamespace("personal-planner")
	if err != nil {
		return storage.Paths{}, fmt.Errorf("resolve personal-planner storage namespace: %w", err)
	}
	return resolver.Resolve(storage.Options{ScenarioID: scenarioID})
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "personal-planner"}) {
		return
	}

	mode, authConfig, err := plannerAccessConfiguration(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	portfolioReader, err := plannerPortfolioReader(mode, os.Getenv("PERSONAL_PLANNER_PORTFOLIO_READER"))
	if err != nil {
		log.Fatalf("Portfolio reader configuration failed: %v", err)
	}
	// Resolve the historical database path without opening it. Only an explicit
	// offline adoption can place legacy records in a private workspace.
	legacyPath, err := workspaceaccess.LegacyDatabasePath()
	if err != nil {
		log.Fatalf("workspace storage configuration failed: %v", err)
	}
	primaryFileRoots, err := scenarioStorageRoots()
	if err != nil {
		log.Fatalf("file storage configuration failed: %v", err)
	}
	handler, cleanup, err := plannerRuntimeWithPortfolioReader(context.Background(), workspaceaccess.WorkspaceDirectory(legacyPath), primaryFileRoots, log.Default(), portfolioReader,
		accessH.ModuleForMode(workspaceaccess.OwnerKey, mode))
	if err != nil {
		log.Fatalf("workspace runtime failed: %v", err)
	}
	serverConfig := plannerServerConfiguration(mode, authConfig, handler)
	serverConfig.Cleanup = func(context.Context) error { return cleanup() }
	if localhttp.Supported {
		serverConfig.LocalOwnerSocket = localhttp.ScenarioNamespace(workspaceaccess.Resource)
	}
	if err := apiserver.Run(serverConfig); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

const personalLocalMode = "personal_local"

func plannerServerConfiguration(mode string, authConfig authn.Config, handler http.Handler) apiserver.Config {
	out := apiserver.Config{Authentication: &authConfig}
	if mode == personalLocalMode {
		out.BindAddress = "127.0.0.1"
		out.Handler = workspaceaccess.PersonalWorkspace(authConfig.OwnerBindings, handler)
	} else {
		out.Handler = workspaceaccess.LocalWorkspace(authConfig.OwnerBindings, handler)
	}
	return out
}

func plannerPortfolioReader(mode, configured string) (portfolioReadH.Reader, error) {
	if strings.TrimSpace(configured) != "" || mode != personalLocalMode {
		return portfolioReadH.ReaderFromEnvironment(configured)
	}
	account, err := user.Current()
	if err != nil {
		return nil, nil
	}
	return plannerPortfolioReaderAtHome(os.Getenv("HOME"), account.HomeDir)
}

// plannerPortfolioReaderAtHome discovers only the current account's local
// Portfolio install. Explicit argv remains the deployment seam for other
// hosts or service identities.
func plannerPortfolioReaderAtHome(home, accountHome string) (portfolioReadH.Reader, error) {
	if !filepath.IsAbs(home) || !filepath.IsAbs(accountHome) {
		return nil, nil
	}
	canonicalHome, err := filepath.EvalSymlinks(filepath.Clean(home))
	if err != nil {
		return nil, nil
	}
	canonicalAccountHome, err := filepath.EvalSymlinks(filepath.Clean(accountHome))
	if err != nil || canonicalHome != canonicalAccountHome {
		return nil, nil
	}
	portfolioRoot, err := repocontract.RuntimeHomeEntryPath(canonicalHome, repocontract.HomeKeyPortfolio)
	if err != nil {
		return nil, fmt.Errorf("resolve Portfolio runtime-home entry: %w", err)
	}
	path := filepath.Join(portfolioRoot, "steward", "bin", "steward.py")
	resolvedPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, nil
	}
	rel, err := filepath.Rel(canonicalHome, resolvedPath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, nil
	}
	info, err := os.Stat(resolvedPath)
	if err != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	return portfolioReadH.ExecReader{"python3", resolvedPath}, nil
}

func plannerAccessConfiguration(getenv func(string) string) (string, authn.Config, error) {
	mode := strings.TrimSpace(getenv("VROOLI_AUTH_MODE"))
	switch mode {
	case personalLocalMode:
		// Retain the installation's owner binding without constructing
		// identity providers in local mode.
		config, err := authn.FromEnvironment(func(key string) string {
			switch key {
			case "HOME", "VROOLI_AUTH_OWNER_BINDINGS", "VROOLI_AUTH_OWNER_BINDINGS_FILE", "VROOLI_SCENARIO", "SCENARIO_NAME":
				return getenv(key)
			}
			return ""
		})
		return mode, config, err
	case "", "remote_vrooli", "local_multi_user":
		if mode == "" {
			mode = "remote_vrooli"
		}
		config, err := plannerAuthentication(getenv)
		return mode, config, err
	default:
		return "", authn.Config{}, fmt.Errorf("unsupported Planner authentication mode %q", mode)
	}
}

func plannerRuntime(ctx context.Context, root string, primaryFileRoots storage.Paths, logger *log.Logger, sessionModules ...module.Module) (http.Handler, func() error, error) {
	return plannerRuntimeWithPortfolioReader(ctx, root, primaryFileRoots, logger, nil, sessionModules...)
}

func plannerRuntimeWithPortfolioReader(ctx context.Context, root string, primaryFileRoots storage.Paths, logger *log.Logger, portfolioReader portfolioReadH.Reader, sessionModules ...module.Module) (http.Handler, func() error, error) {
	if err := workspaceaccess.PrepareRoot(root); err != nil {
		return nil, nil, err
	}
	dsn, err := storage.SQLiteDSNAt(filepath.Join(root, "routing.db"), storage.SQLiteTuning{})
	if err != nil {
		return nil, nil, err
	}
	db, err := database.Open(ctx, database.Config{Driver: database.DriverSQLite, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		return nil, nil, err
	}
	schemas := modules.AllSchemas()
	// Test Genie installs a fresh SQLite database through the normal lease.
	db.SetTestPoolInitializer(func(ctx context.Context, testDB *sql.DB) error {
		return database.EnsureSchemas(ctx, testDB, schemas...)
	})
	clock := schedule.System()
	noticeSender := plannerNoticeSender(os.Getenv("PERSONAL_PLANNER_NOTIFICATION_URL"), logger)
	var noticeSetup func() review.DeliverySetup
	if noticeSender != nil {
		noticeSetup = plannerNoticeSetup(credentialauthority.Default)
	}
	googleCalendar := integrationsH.LoadGoogleCalendar(os.Getenv)
	deps := server.Deps{Clock: clock, Logger: logger}
	var transfers *portability.TransferJobs
	var previews *calendar.SchedulePreviewJobs
	mountDomains := func(workspaceDB *database.RoutedDB) http.Handler {
		return server.New(deps,
			focusH.Module(workspaceDB, clock, logger), calendarH.Module(workspaceDB, clock, logger, previews),
			commitmentsH.Module(workspaceDB, clock, logger), forecastsH.Module(workspaceDB, clock, logger),
			goalsH.Module(workspaceDB, clock, logger), integrationsH.Module(workspaceDB, clock, logger, googleCalendar),
			reviewH.Module(workspaceDB, clock, logger, noticeSetup), workH.Module(workspaceDB, clock, logger),
			workspaceH.Module(workspaceDB, clock, logger), portabilityH.Module(workspaceDB, clock, transfers), portfolioReadH.Module(workspaceDB, clock, portfolioReader), sourceintakeH.Module(workspaceDB, clock), sharingH.OwnerModule(workspaceDB, clock, logger),
			searchH.Module(workspaceDB, clock, logger),
		).Handler()
	}
	testMux := http.NewServeMux()
	if testfixtures.Enabled(projectmeta.IsDevelopment(), os.Getenv(apihttp.TestModeForceEnableEnv) == "1") {
		testMux.Handle(testfixtures.ReferenceScaleV1Path, testfixtures.ReferenceScaleHandler(db))
	}
	testMux.Handle("/", mountDomains(db))
	private, err := workspaceaccess.NewStore(root, schemas, mountDomains, testMux, logger)
	if err != nil {
		return nil, nil, errors.Join(err, db.Close())
	}
	transfers, err = portability.NewTransferJobs(ctx, db.Primary(), private, primaryFileRoots.CacheDir, clock, logger)
	if err != nil {
		logger.Printf("Planner background workspace transfers unavailable: %v", err)
	}
	previews, err = calendar.NewSchedulePreviewJobs(ctx, db.Primary(), private, clock, logger)
	if err != nil {
		logger.Print("Planner background schedule previews unavailable")
	}
	scheduleReader, _ := portfolioReader.(portfolioReadH.ScheduleReader)
	stopReminders := startPlannerReminders(ctx, private, clock, noticeSender, noticeSetup, logger, scheduleReader)
	stopCalendarRefresh := startCalendarRefresh(ctx, private, clock, logger, googleCalendar)

	// The routing control plane is host-local. It accepts SQL storage leases
	// from Test Genie directly, never through a browser or the UI proxy.
	rootMux := localRoutingMux{http.NewServeMux()}
	fileRoots := filerouting.New(primaryFileRoots)
	routing := devrouting.NewService(db, fileRoots)
	devrouting.RegisterWithFileRootsService(rootMux, db, fileRoots, routing)
	public := server.New(deps, append([]module.Module{healthH.Module(db, "personal-planner-api", "1.0.0"), sharingH.ViewerModule(private, clock, logger)}, sessionModules...)...).Handler()
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health", "/api/v1/health", accessH.StatusPath, sharingH.ViewPath:
			public.ServeHTTP(w, r)
		default:
			private.ServeHTTP(w, r)
		}
	})
	rootMux.ServeMux.Handle("/", workspaceaccess.BrowserBoundary(routing.PinnedTestModeMiddleware(workspaceaccess.TestWorkspace(db, app))))
	return middleware.NewSecurityHeadersMiddleware()(rootMux), func() error {
		stopCalendarRefresh()
		stopReminders()
		if previews != nil {
			previews.Close()
		}
		var transferErr error
		if transfers != nil {
			transferErr = transfers.Close()
		}
		return errors.Join(transferErr, private.Close(), db.Close())
	}, nil
}

type localRoutingMux struct{ *http.ServeMux }

func (m localRoutingMux) Handle(pattern string, handler http.Handler) {
	m.ServeMux.Handle(pattern, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, _ := net.SplitHostPort(r.RemoteAddr)
		if !net.ParseIP(host).IsLoopback() || r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-Host") != "" ||
			r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") != "" {
			http.NotFound(w, r)
			return
		}
		handler.ServeHTTP(w, r)
	}))
}

func plannerAuthentication(getenv func(string) string) (authn.Config, error) {
	providers := strings.Split(getenv("VROOLI_AUTH_PROVIDERS"), ",")
	if !slices.ContainsFunc(providers, func(value string) bool { return strings.EqualFold(strings.TrimSpace(value), "scenario_authenticator") }) {
		providers = append(providers, "scenario_authenticator")
	}
	authConfig, err := authn.FromEnvironment(func(key string) string {
		switch key {
		case "VROOLI_AUTH_PROVIDERS":
			return strings.Join(providers, ",")
		case "VROOLI_AUTH_SCENARIO_COOKIE":
			return browsersession.ScopedAccessCookie(workspaceaccess.Resource)
		}
		if value := getenv(key); value != "" {
			return value
		}
		switch key {
		case "VROOLI_AUTH_SCENARIO_AUDIENCE":
			return "scenario-authenticator:" + workspaceaccess.Resource
		}
		return ""
	})
	if err != nil {
		return authn.Config{}, err
	}
	authConfig = authConfig.WithManagedCloudflare(workspaceaccess.Resource)
	for i, left := range authConfig.OwnerBindings {
		for _, right := range authConfig.OwnerBindings[i+1:] {
			if left.CanonicalSubject == right.CanonicalSubject && left.Source != right.Source {
				authConfig.IdentityMappings = append(authConfig.IdentityMappings, authn.IdentityMapping{LeftSource: left.Source, LeftSubject: left.Subject, RightSource: right.Source, RightSubject: right.Subject})
			}
		}
	}
	return authConfig, nil
}
