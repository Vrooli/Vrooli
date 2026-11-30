package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/devrouting"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/preflight"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/server"
	"github.com/vrooli/vrooli/packages/proto/gen/go/math-research/v1/research/research_v1connect"
	_ "modernc.org/sqlite"

	"math-research/internal/research"
	"math-research/internal/transport"
	"math-research/internal/verify"
)

const scenarioName = "math-research"

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "math-research"}) {
		return
	}
	if err := run(context.Background()); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, Scenario: scenarioName, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		return fmt.Errorf("open research database: %w", err)
	}
	defer db.Close()
	initialize := func(ctx context.Context, pool *sql.DB) error {
		return database.EnsureSchemas(ctx, pool, database.SchemaProviderFunc(research.Schema))
	}
	if err := initialize(ctx, db.Primary()); err != nil {
		return fmt.Errorf("initialize research database: %w", err)
	}
	db.SetTestPoolInitializer(initialize)

	service := research.NewService(research.NewSQLiteRepository(db), verify.New(""), schedule.System())
	mux := http.NewServeMux()
	mux.Handle(research_v1connect.NewMathResearchServiceHandler(transport.Handler{Service: service}, connect.WithReadMaxBytes(16<<20)))
	mux.HandleFunc("/health", healthHandler(db.Primary()))
	devrouting.Register(mux, db)

	if err := server.Run(server.Config{
		BindAddress:  "127.0.0.1",
		Handler:      apihttp.TestModeMiddleware(mux),
		WriteTimeout: 140 * time.Second,
	}); err != nil {
		return fmt.Errorf("serve Math Research: %w", err)
	}
	return nil
}

func healthHandler(db *sql.DB) http.HandlerFunc {
	check := health.New(scenarioName).Version("0.1.0").Check(health.DB(db), health.Critical).Handler()
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		check(w, r)
	}
}
