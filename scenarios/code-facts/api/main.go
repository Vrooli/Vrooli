package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"code-facts/internal/catalog"
	"code-facts/internal/modules"
	"code-facts/internal/registration"

	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/module"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/retention/sqlitemaintenance"
	apiserver "github.com/vrooli/api-core/server"
	_ "modernc.org/sqlite"

	factsH "code-facts/handlers/facts"
	healthH "code-facts/handlers/health"
	validationH "code-facts/handlers/validation"
)

func cacheMaxBytesFromEnv() (int64, error) {
	raw := strings.TrimSpace(os.Getenv("CODE_FACTS_CACHE_MAX_BYTES"))
	if raw == "" {
		return factsH.DefaultCacheMaxBytes(), nil
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("parse CODE_FACTS_CACHE_MAX_BYTES: %w", err)
	}
	if value < 0 {
		return 0, fmt.Errorf("CODE_FACTS_CACHE_MAX_BYTES must be >= 0")
	}
	return value, nil
}

func main() {
	// Preflight checks must run first so the binary can re-exec itself
	// after a stale-source rebuild before any listeners are opened.
	if preflight.Run(preflight.Config{ScenarioName: "code-facts"}) {
		return
	}
	logger := log.New(os.Stderr, "", log.LstdFlags)

	db, err := database.Open(context.Background(), database.Config{
		Driver:   database.DriverSQLite,
		Scenario: "code-facts",
		// WAL-backed indexed reads must not queue behind one long FTS request or
		// maintenance batch; writes remain transactionally serialized by SQLite.
		MaxOpenConns: 8,
		MaxIdleConns: 4,
	})
	if err != nil {
		logger.Fatalf("Database connection failed: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := prepareDatabase(ctx, db.Primary()); err != nil {
		logger.Fatalf("schema initialization failed: %v", err)
	}
	cacheMaxBytes, err := cacheMaxBytesFromEnv()
	if err != nil {
		logger.Fatalf("cache configuration failed: %v", err)
	}
	searchTokens := registration.NewTokenStore()
	admission := factsH.NewAdmission()
	cacheSweepsDone := make(chan struct{})
	go func() {
		defer close(cacheSweepsDone)
		runCacheSweeps(ctx, db.Primary(), cacheMaxBytes, logger)
	}()

	apiModules := []module.Module{
		healthH.Module(db, "code-facts-api", "1.0.0", func(ctx context.Context) (map[string]any, error) {
			return factsH.OperationalMetrics(ctx, db.Primary(), cacheMaxBytes, admission)
		}),
		validationH.Module(),
		factsH.Module(db.Primary(), logger, cacheMaxBytes, admission, os.Getenv("CODE_FACTS_INDEX_CONTROL_TOKEN"), searchTokens.Matches),
	}
	apiHandler := apiserver.RecoveryMiddleware(logger)(apihttp.NewModuleRouter(apiModules, apihttp.SecurityHeaders))

	// Top-level mux that mounts the API handler plus, when in development
	// mode, the dev-only RoutingService used by test-genie to install a
	// runtime test DB pool without restarting this scenario.
	rootMux := http.NewServeMux()
	devrouting.Register(rootMux, db)

	rootMux.Handle("/", apiHandler)
	go func() {
		// The lifecycle registry publishes this scenario only after health turns
		// green. Delay endpoint-probed self-registration until that publication
		// window; registering immediately creates a deterministic startup race.
		timer := time.NewTimer(20 * time.Second)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			registration.Register(ctx, searchDescriptorPath(), logger, searchTokens)
		}
	}()

	// apihttp.TestModeMiddleware reads X-Vrooli-Test-Mode: 1 and marks the
	// request context so *database.RoutedDB routes the call to the
	// installed test pool. Self-disables in production mode.
	handler := apihttp.TestModeMiddleware(rootMux)

	if err := apiserver.Run(apiserver.Config{
		Handler: handler,
		// Symbol-resolved Describe reports legitimately exceed the 30s default
		// write budget on a cold generation; the server must not cut the
		// response off mid-scan and make the client see an empty reply.
		// Match the control-plane hygiene client’s ten-minute validation budget.
		WriteTimeout: 10 * time.Minute,
		Cleanup: func(ctx context.Context) error {
			cancel()
			<-cacheSweepsDone
			return db.Close()
		},
	}); err != nil {
		logger.Fatalf("Server error: %v", err)
	}
}

func prepareDatabase(ctx context.Context, db *sql.DB) error {
	if err := sqlitemaintenance.Initialize(ctx, db); err != nil {
		return err
	}
	if err := factsH.MigrateSchema(ctx, db); err != nil {
		return fmt.Errorf("migrate facts schema: %w", err)
	}
	if err := catalog.Migrate(ctx, db); err != nil {
		return fmt.Errorf("migrate catalog schema: %w", err)
	}
	return database.EnsureSchemas(ctx, db, modules.AllSchemas()...)
}

func runCacheSweeps(ctx context.Context, db *sql.DB, maxBytes int64, logger *log.Logger) {
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		sweep, err := factsH.SweepCache(ctx, db, maxBytes)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			logger.Printf("code-facts cache sweep failed: %v", err)
		} else if sweep.StaleRows+sweep.ExpiredRows+sweep.EvictedRows > 0 || sweep.DiskBytesReclaimed > 0 || sweep.MaintenanceDeferred != "" {
			logger.Printf("code-facts cache sweep: stale_rows=%d expired_rows=%d evicted_rows=%d evicted_payload_bytes=%d remaining_payload_bytes=%d max_bytes=%d disk_bytes_reclaimed=%d maintenance_deferred=%q",
				sweep.StaleRows, sweep.ExpiredRows, sweep.EvictedRows, sweep.ReclaimedByte, sweep.RemainingByte,
				maxBytes, sweep.DiskBytesReclaimed, sweep.MaintenanceDeferred)
		}
		timer.Reset(retention.DefaultInterval)
	}
}

func searchDescriptorPath() string {
	if path := strings.TrimSpace(os.Getenv("CODE_FACTS_SEARCH_FILE")); path != "" {
		return path
	}
	for _, path := range []string{filepath.Join("..", ".vrooli", "search.json"), filepath.Join(".vrooli", "search.json")} {
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return filepath.Join("..", ".vrooli", "search.json")
}
