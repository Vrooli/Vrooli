package main

import (
	"context"
	"database/sql"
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
	if preflight.Run(preflight.Config{ScenarioName: scenarioName}) {
		return
	}
	ctx := context.Background()
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, Scenario: scenarioName, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("open research database: %v", err)
	}
	defer db.Close()
	initialize := func(ctx context.Context, pool *sql.DB) error {
		return database.EnsureSchemas(ctx, pool, database.SchemaProviderFunc(research.Schema))
	}
	if err := initialize(ctx, db.Primary()); err != nil {
		log.Fatalf("initialize research database: %v", err)
	}
	db.SetTestPoolInitializer(initialize)

	service := research.NewService(research.NewSQLiteRepository(db), verify.New(""), schedule.System())
	mux := http.NewServeMux()
	mux.Handle(research_v1connect.NewMathResearchServiceHandler(transport.Handler{Service: service}, connect.WithReadMaxBytes(16<<20)))
	mux.HandleFunc("GET /health", health.New(scenarioName).Version("0.1.0").Check(health.DB(db.Primary()), health.Critical).Handler())
	devrouting.Register(mux, db)

	if err := server.Run(server.Config{
		BindAddress:  "127.0.0.1",
		Handler:      apihttp.TestModeMiddleware(mux),
		WriteTimeout: 140 * time.Second,
	}); err != nil {
		log.Fatalf("serve Math Research: %v", err)
	}
}
