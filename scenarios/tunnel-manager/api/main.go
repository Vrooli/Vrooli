package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	internalconfig "tunnel-manager/internal/config"
	internalexposure "tunnel-manager/internal/exposure"
	"tunnel-manager/internal/modules"
	internalprobes "tunnel-manager/internal/probes"
	internalrecovery "tunnel-manager/internal/recovery"
	internalroutes "tunnel-manager/internal/routes"
	"tunnel-manager/internal/server"

	"github.com/vrooli/api-core/schedule"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	accessH "tunnel-manager/handlers/access"
	auditH "tunnel-manager/handlers/audit"
	configH "tunnel-manager/handlers/config"
	exposureH "tunnel-manager/handlers/exposure"
	healthH "tunnel-manager/handlers/health"
	probesH "tunnel-manager/handlers/probes"
	recoveryH "tunnel-manager/handlers/recovery"
	routesH "tunnel-manager/handlers/routes"
	tunnelH "tunnel-manager/handlers/tunnel"
)

// answerTimeout leaves room for a repair, which looks again after each step.
const answerTimeout = 3 * time.Minute

type lifecycleScheduler interface {
	Run(context.Context)
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "tunnel-manager"}) {
		return
	}

	db, err := database.Open(context.Background(), database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "tunnel-manager",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("Database connection failed: %v", err)
	}

	if err := database.EnsureSchemas(context.Background(), db.Primary(), modules.AllSchemas()...); err != nil {
		log.Fatalf("schema initialization failed: %v", err)
	}

	clk := schedule.System()
	logger := log.Default()
	routesSvc := internalroutes.NewService(internalroutes.NewSQLiteRepository(db, clk))
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatalf("resolve local cloudflared home: %v", err)
	}
	// Mutable connector state must never seed leased config roots with
	// private cloudflared credentials. State roots always start empty.
	roots := filerouting.New(storage.Paths{StateDir: filepath.Join(home, ".cloudflared")})
	configSvc := configH.NewProductionService(db, clk, routesSvc, roots)
	// The access domain guards the tunnel, so it is there before anything can
	// publish an address.
	accessDomain, err := accessH.NewProduction(db, clk, routesSvc, configSvc, logger)
	if err != nil {
		log.Fatalf("access check initialization failed: %v", err)
	}
	bootstrapStop := startDerivedCredentialBootstrap(configSvc, logger)
	exposureSvc := exposureH.NewProductionService(db, clk, routesSvc, configSvc)
	probesSvc := probesH.NewProductionService(routesSvc, db, clk)
	recoverySvc := recoveryH.NewProductionService(db, clk)

	schedulerStops := []func(context.Context){startScheduler(accessDomain.Watcher)}
	if exposureSchedulerEnabledFromEnv() {
		scheduler, err := internalexposure.NewScheduler(internalexposure.SchedulerConfig{
			Service:  exposureSvc,
			Interval: exposureSchedulerIntervalFromEnv(),
			Logger:   logger,
		})
		if err != nil {
			log.Fatalf("exposure scheduler initialization failed: %v", err)
		}
		schedulerStops = append(schedulerStops, startScheduler(scheduler))
	}

	if probeSchedulerEnabledFromEnv() {
		scheduler, err := internalprobes.NewScheduler(internalprobes.SchedulerConfig{
			Service:  probesSvc,
			Interval: probeSchedulerIntervalFromEnv(),
			Logger:   logger,
		})
		if err != nil {
			log.Fatalf("probe scheduler initialization failed: %v", err)
		}
		schedulerStops = append(schedulerStops, startScheduler(scheduler))
	}

	if recoverySchedulerEnabledFromEnv() {
		scheduler, err := internalrecovery.NewScheduler(internalrecovery.SchedulerConfig{
			Service:  recoverySvc,
			Interval: recoverySchedulerIntervalFromEnv(),
			Logger:   logger,
		})
		if err != nil {
			log.Fatalf("recovery scheduler initialization failed: %v", err)
		}
		schedulerStops = append(schedulerStops, startScheduler(scheduler))
	}

	srv := server.New(
		server.Deps{Clock: clk, Logger: logger},
		healthH.Module(db, accessDomain.Healthy, "tunnel-manager-api", "1.0.0"),
		routesH.Module(db, clk, logger),
		accessDomain.Module(logger),
		auditH.ModuleWithRoutes(routesSvc, logger),
		configH.ModuleWithService(configSvc, logger),
		exposureH.ModuleWithService(exposureSvc, logger),
		probesH.ModuleWithService(probesSvc, logger),
		recoveryH.ModuleWithService(recoverySvc, logger),
		tunnelH.Module(db, clk, logger),
	)

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.RegisterWithFileRoots(rootMux, db, roots)

	rootMux.Handle("/", srv.Handler())

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)
	authConfig, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err != nil {
		log.Fatalf("authentication configuration failed: %v", err)
	}
	// Through the tunnel the Cloudflare sign-in says who the person is; what
	// can open an address is for people only.
	authConfig = authConfig.WithOwnerSignIn("tunnel-manager")

	if err := apiserver.Run(apiserver.Config{
		Handler:        handler,
		WriteTimeout:   answerTimeout,
		Authentication: &authConfig,
		Cleanup: func(ctx context.Context) error {
			bootstrapStop(ctx)
			for i := len(schedulerStops) - 1; i >= 0; i-- {
				schedulerStops[i](ctx)
			}
			return errors.Join(ctx.Err(), db.Close())
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func startDerivedCredentialBootstrap(service internalconfig.Service, logger *log.Logger) func(context.Context) {
	bootstrapper, ok := service.(internalconfig.DerivedCredentialBootstrapper)
	if !ok {
		return func(context.Context) {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runDerivedCredentialBootstrap(ctx, bootstrapper, logger, time.Minute)
	}()
	return func(stopCtx context.Context) {
		cancel()
		select {
		case <-done:
		case <-stopCtx.Done():
		}
	}
}

func runDerivedCredentialBootstrap(ctx context.Context, bootstrapper internalconfig.DerivedCredentialBootstrapper, logger *log.Logger, retryInterval time.Duration) {
	for {
		attemptCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		_, err := bootstrapper.BootstrapConfiguredCloudflare(attemptCtx)
		cancel()
		if err == nil || ctx.Err() != nil {
			return
		}
		logger.Printf("derived credential bootstrap deferred: %v", err)
		timer := time.NewTimer(retryInterval)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func exposureSchedulerEnabledFromEnv() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_EXPOSURE_SCHEDULER_DISABLED")))
	return raw != "1" && raw != "true" && raw != "yes"
}

func exposureSchedulerIntervalFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_EXPOSURE_RECONCILE_INTERVAL"))
	if raw == "" {
		return internalexposure.DefaultReconcileInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("invalid exposure reconcile interval; using default", "value", raw, "default", internalexposure.DefaultReconcileInterval.String())
		return internalexposure.DefaultReconcileInterval
	}
	return d
}

func probeSchedulerEnabledFromEnv() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_PROBE_SCHEDULER_DISABLED")))
	return raw != "1" && raw != "true" && raw != "yes"
}

func probeSchedulerIntervalFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_PROBE_INTERVAL"))
	if raw == "" {
		return internalprobes.DefaultProbeInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("invalid probe interval; using default", "value", raw, "default", internalprobes.DefaultProbeInterval.String())
		return internalprobes.DefaultProbeInterval
	}
	return d
}

func recoverySchedulerEnabledFromEnv() bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_RECOVERY_SCHEDULER_DISABLED")))
	return raw != "1" && raw != "true" && raw != "yes"
}

func recoverySchedulerIntervalFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("TUNNEL_MANAGER_RECOVERY_EVALUATE_INTERVAL"))
	if raw == "" {
		return internalrecovery.DefaultEvaluationInterval
	}
	d, err := time.ParseDuration(raw)
	if err != nil || d <= 0 {
		slog.Warn("invalid recovery evaluation interval; using default", "value", raw, "default", internalrecovery.DefaultEvaluationInterval.String())
		return internalrecovery.DefaultEvaluationInterval
	}
	return d
}

func startScheduler(s lifecycleScheduler) func(context.Context) {
	schedulerCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(schedulerCtx)
	}()
	return func(ctx context.Context) {
		cancel()
		waitForScheduler(ctx, done)
	}
}

func waitForScheduler(ctx context.Context, done <-chan struct{}) {
	select {
	case <-done:
	case <-ctx.Done():
	}
}
