package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // Desktop hosts may have neither an IANA database nor a Go installation.

	repocontract "github.com/vrooli/repo-contract-go"

	"personal-planner/internal/calendar"
	"personal-planner/internal/goals"
	"personal-planner/internal/livechanges"
	"personal-planner/internal/module"
	"personal-planner/internal/modules"
	"personal-planner/internal/portability"
	"personal-planner/internal/portfolioread"
	"personal-planner/internal/portfoliosync"
	"personal-planner/internal/requests"
	"personal-planner/internal/review"
	"personal-planner/internal/server"
	"personal-planner/internal/workspace"
	"personal-planner/internal/workspaceaccess"

	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/cli-core/cliutil"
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
	inboxH "personal-planner/handlers/inbox"
	integrationsH "personal-planner/handlers/integrations"
	portabilityH "personal-planner/handlers/portability"
	portfolioReadH "personal-planner/handlers/portfolioread"
	requestsH "personal-planner/handlers/requests"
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

	install, err := plannerInstallation(os.Getenv)
	if err != nil {
		log.Fatalf("Planner configuration failed: %v", err)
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
	handler, cleanup, err := plannerRuntimeWithOptions(context.Background(), workspaceaccess.WorkspaceDirectory(legacyPath), primaryFileRoots, log.Default(),
		install.options, accessH.ModuleForMode(workspaceaccess.OwnerKey, install.mode))
	if err != nil {
		log.Fatalf("workspace runtime failed: %v", err)
	}
	serverConfig := plannerServerConfiguration(install.mode, install.auth, handler)
	serverConfig.Cleanup = func(context.Context) error { return cleanup() }
	serverConfig.LocalOwnerSocket = install.ownerSocket
	if err := apiserver.Run(serverConfig); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

type installation struct {
	mode        string
	auth        authn.Config
	ownerSocket string
	options     runtimeOptions
}

// The supervisor supplies one private listener and a separate data directory
// per OS account. A private app has no host Portfolio, account bindings, peer
// services or owner socket. api-core verifies the proof before serving traffic.
func plannerInstallation(getenv func(string) string) (installation, error) {
	if getenv(apiserver.DesktopAppTokenFile) != "" {
		return installation{mode: personalLocalMode, options: runtimeOptions{Placement: true, PrivateDesktop: true}}, nil
	}
	mode, auth, err := plannerAccessConfiguration(getenv)
	if err != nil {
		return installation{}, fmt.Errorf("authentication: %w", err)
	}
	reader, err := plannerPortfolioReader(getenv)
	if err != nil {
		return installation{}, fmt.Errorf("Portfolio reader: %w", err)
	}
	// Only the installation owner's workspace reads Portfolio.
	portfolio := plannerPortfolio{Reader: reader, OwnerKey: workspaceaccess.InstallationOwnerKey(auth.OwnerBindings)}
	out := installation{mode: mode, auth: auth, options: runtimeOptions{Portfolio: portfolio, Placement: true}}
	if localhttp.Supported {
		out.ownerSocket = localhttp.ScenarioNamespace(workspaceaccess.Resource)
	}
	return out, nil
}

const (
	personalLocalMode  = "personal_local"
	localMultiUserMode = "local_multi_user"
	remoteVrooliMode   = "remote_vrooli"
)

// plannerServerConfiguration selects the workspace for each request. In the
// default mode the interface needs no sign-in: an unidentified caller opens
// the installation owner's workspace (workspaceaccess.OwnerUIAvailability),
// while verified sign-ins keep their own. Multi-user mode is the explicit
// opt-in to restrictive access, where every caller must identify itself.
func plannerServerConfiguration(mode string, authConfig authn.Config, handler http.Handler) apiserver.Config {
	out := apiserver.Config{Authentication: &authConfig}
	switch mode {
	case personalLocalMode:
		out.BindAddress = "127.0.0.1"
		out.Handler = workspaceaccess.PersonalWorkspace(authConfig.OwnerBindings, handler)
	case localMultiUserMode:
		out.Handler = workspaceaccess.LocalWorkspace(authConfig.OwnerBindings, handler)
	default:
		// The shared viewer resolves its recipient from the caller as it
		// arrived; the machine-activity webhook carries its own secret.
		exempt := []string{sharingH.ViewPath, sourceintakeH.ActivityEventsPath}
		out.Handler = workspaceaccess.LocalWorkspace(authConfig.OwnerBindings,
			workspaceaccess.OwnerUIAvailability(authConfig.OwnerBindings, exempt, handler))
	}
	// Apps' time requests carry their own service token in every mode.
	out.Handler = appCallsBypass(handler, out.Handler, timeRequestVerifier(os.Getenv))
	// The composed API boundary stamps the baseline policy once, outside
	// workspace gates and app-call bypasses, so every response carries it.
	out.Handler = apihttp.SecurityHeaders(out.Handler)
	return out
}

// plannerPortfolio is this installation's Portfolio: its read-only CLI (nil
// when this host has none) and the workspace it belongs to.
type plannerPortfolio struct {
	Reader   portfoliosync.Reader
	OwnerKey string
}

// plannerPortfolioReader is Portfolio's CLI for this installation: the
// configured argv when set, else the current account's local install only for
// the canonical live variant. A named variant must not silently read the host
// account's real Portfolio; deployments may still provide explicit argv.
func plannerPortfolioReader(getenv func(string) string) (portfoliosync.Reader, error) {
	accountHome := ""
	if account, err := user.Current(); err == nil {
		accountHome = account.HomeDir
	}
	return plannerPortfolioReaderFor(getenv, accountHome)
}

func plannerPortfolioReaderFor(getenv func(string) string, accountHome string) (portfoliosync.Reader, error) {
	configured := getenv("PERSONAL_PLANNER_PORTFOLIO_READER")
	if strings.TrimSpace(configured) != "" {
		reader, err := portfolioReadH.ReaderFromEnvironment(configured)
		if err != nil {
			return nil, err
		}
		exec, _ := reader.(portfolioReadH.ExecReader)
		return exec, nil
	}
	if cliutil.InstanceSlug(workspaceaccess.Resource, getenv(cliutil.EnvInstanceVariant)) != workspaceaccess.Resource {
		return nil, nil
	}
	return plannerPortfolioReaderAtHome(getenv("HOME"), accountHome)
}

// plannerPortfolioReaderAtHome discovers only the current account's local
// Portfolio install. Explicit argv remains the deployment seam for other
// hosts or service identities.
func plannerPortfolioReaderAtHome(home, accountHome string) (portfoliosync.Reader, error) {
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
		config, err := authn.FromEnvironment(ownerBindingEnvironment(getenv))
		return mode, config, err
	case "", remoteVrooliMode:
		if mode == "" {
			mode = remoteVrooliMode
		}
		// An installation that declares no identity provider still trusts requests
		// from this computer: its own UI and routed CLI open the owner's workspace
		// without a sign-in. Explicit remote callers still verify through the
		// installation's one owner sign-in or managed binding; an anonymous caller
		// from elsewhere receives no workspace. local_multi_user is the explicit
		// opt-in to restrictive access for every caller below.
		if strings.TrimSpace(getenv("VROOLI_AUTH_PROVIDERS")) == "" {
			config, err := plannerAuthentication(getenv)
			if err != nil {
				return "", authn.Config{}, err
			}
			return mode, config.WithOwnerSignIn(workspaceaccess.Resource), nil
		}
		config, err := plannerAuthentication(getenv)
		return mode, config, err
	case localMultiUserMode:
		config, err := plannerAuthentication(getenv)
		return mode, config, err
	default:
		return "", authn.Config{}, fmt.Errorf("unsupported Planner authentication mode %q", mode)
	}
}

func plannerRuntime(ctx context.Context, root string, primaryFileRoots storage.Paths, logger *log.Logger, sessionModules ...module.Module) (http.Handler, func() error, error) {
	return plannerRuntimeWithOptions(ctx, root, primaryFileRoots, logger, runtimeOptions{}, sessionModules...)
}

// runtimeOptions are the installation facts and background work a runtime
// starts with. An embedded runtime (plannerRuntime) has neither.
type runtimeOptions struct {
	Portfolio      plannerPortfolio
	PrivateDesktop bool
	// Placement starts the background placer; PlacementTick paces it
	// (0: autoplace's default).
	Placement     bool
	PlacementTick time.Duration
}

func plannerRuntimeWithOptions(ctx context.Context, root string, primaryFileRoots storage.Paths, logger *log.Logger, options runtimeOptions, sessionModules ...module.Module) (http.Handler, func() error, error) {
	portfolio := options.Portfolio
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
		if err := database.EnsureSchemas(ctx, testDB, schemas...); err != nil {
			return err
		}
		return livechanges.Install(ctx, testDB)
	})
	clock := schedule.System()
	host := os.Getenv
	if options.PrivateDesktop {
		host = func(string) string { return "" }
	}
	noticeSender := plannerNoticeSender(host("PERSONAL_PLANNER_NOTIFICATION_URL"), logger)
	var noticeSetup func() review.DeliverySetup
	if noticeSender != nil {
		noticeSetup = plannerNoticeSetup(credentialauthority.Default)
	}
	reminderSources := plannerReminderSources(noticeSetup)
	reminds := timeRequestReminds(noticeSetup)
	googleCalendar := integrationsH.LoadGoogleCalendar(host)
	portfolioSync := portfoliosync.New(portfolio.Reader, clock, portfoliosync.OwnedBy(portfolio.OwnerKey))
	// Portfolio's lines become this workspace's goals. Project on each
	// observation so a fresh goal appears as soon as Portfolio is read, not only
	// on the placer's slow sweep. A failure is never the sync's.
	portfolioSync.OnObserved(func(ctx context.Context, db database.SQLTxExecutor, view portfolioread.ScheduleView, now time.Time) {
		owner, err := workspace.ReadOwnerSubject(ctx, db)
		if err != nil || owner == "" {
			return
		}
		if err := goals.SyncPortfolio(ctx, db, owner, now.Unix(), requests.PortfolioGoalLines(view.Plan().Milestones)); err != nil {
			logger.Printf("portfolio goals projection: %v", err)
		}
	})
	var portfolioReader portfolioReadH.Reader
	if reader := portfolioSync.Reader(); reader != nil {
		portfolioReader = reader
	}
	deps := server.Deps{Clock: clock, Logger: logger}
	var transfers *portability.TransferJobs
	var previews *calendar.SchedulePreviewJobs
	mountDomains := func(workspaceDB *database.RoutedDB) http.Handler {
		return server.New(deps,
			livechanges.Module(workspaceDB),
			focusH.Module(workspaceDB, clock, logger), calendarH.Module(workspaceDB, clock, logger, previews, portfolioSync),
			commitmentsH.Module(workspaceDB, clock, logger), forecastsH.Module(workspaceDB, clock, logger),
			goalsH.Module(workspaceDB, clock, logger), integrationsH.Module(workspaceDB, clock, logger, googleCalendar),
			reviewH.Module(workspaceDB, clock, logger, reminderSources), workH.Module(workspaceDB, clock, logger), inboxH.Module(workspaceDB, clock, logger, portfolioSync, reminds),
			requestsH.Module(workspaceDB, clock, logger, reminds),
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
	stopReminders := startPlannerReminders(ctx, private, clock, noticeSender, reminderSources, logger)
	stopPortfolioSync := startPortfolioSync(ctx, private, portfolioSync, portfolio.OwnerKey, logger)
	stopCalendarRefresh := startCalendarRefresh(ctx, private, clock, logger, googleCalendar)
	activityEvents, stopMachineActivity := startMachineActivity(ctx, private, clock, logger, host, resolveEventsWebhookSecret(host))
	stopPlacement := func() {}
	if options.Placement {
		stopPlacement = startFlexiblePlacement(ctx, private, clock, reminds, logger, options.PlacementTick)
	}
	workspaces := routeTimeRequestApps(private, private, portfolio.OwnerKey, clock, reminds, logger)

	// The routing control plane is host-local. It accepts SQL storage leases
	// from Test Genie directly, never through a browser or the UI proxy.
	rootMux := devrouting.LocalMux{ServeMux: http.NewServeMux()}
	fileRoots := filerouting.New(primaryFileRoots)
	routing := devrouting.NewService(db, fileRoots)
	devrouting.RegisterWithFileRootsService(rootMux, db, fileRoots, routing)
	public := server.New(deps, append([]module.Module{healthH.Module(db, "personal-planner-api", "1.0.0"), sharingH.ViewerModule(private, clock, logger)}, sessionModules...)...).Handler()
	app := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health", "/api/v1/health", accessH.StatusPath, sharingH.ViewPath:
			public.ServeHTTP(w, r)
		default:
			if r.URL.Path == sourceintakeH.ActivityEventsPath && activityEvents != nil {
				activityEvents.ServeHTTP(w, r)
				return
			}
			workspaces.ServeHTTP(w, r)
		}
	})
	rootMux.ServeMux.Handle("/", workspaceaccess.BrowserBoundary(routing.PinnedTestModeMiddleware(workspaceaccess.TestWorkspace(db, app))))
	return devrouting.LocalTestMode(rootMux), func() error {
		stopPlacement()
		stopMachineActivity()
		stopCalendarRefresh()
		stopReminders()
		stopPortfolioSync()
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
