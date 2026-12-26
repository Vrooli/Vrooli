package main

import (
	"context"
	"log"
	"os"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/preflight"
	apiserver "github.com/vrooli/api-core/server"
	_ "modernc.org/sqlite"

	"video-studio/internal/library"
	"video-studio/internal/server"
	"video-studio/internal/store"
)

func main() {
	if preflight.Run(preflight.Config{ScenarioName: "video-studio"}) {
		return
	}
	ctx := context.Background()
	db, err := database.Connect(ctx, database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "video-studio",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
		// Resolve the library database from the scenario's canonical storage class.
		// The legacy lifecycle SCENARIO_DATA_DIR pointed at the source tree and
		// split the SQLite metadata from the managed media, which already resolves
		// through api-core/storage under the declared data store.
		EnvGetter: func(key string) string {
			if key == "SCENARIO_DATA_DIR" {
				return ""
			}
			return os.Getenv(key)
		},
	})
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	st := store.New(db)
	if err := st.Init(ctx); err != nil {
		log.Fatalf("database schema initialization failed: %v", err)
	}
	resolver, err := library.NewResolver(library.SelfScenario)
	if err != nil {
		log.Fatalf("storage resolver failed: %v", err)
	}
	if _, err := resolver.DataDir(); err != nil {
		log.Fatalf("storage data directory failed: %v", err)
	}
	srv := server.New(st, resolver)
	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	srv.StartReviews(workerCtx)
	if err := apiserver.Run(apiserver.Config{
		Handler: srv.Handler(),
		Cleanup: func(context.Context) error { return db.Close() },
	}); err != nil {
		log.Fatalf("server error: %v", err)
	}
}
