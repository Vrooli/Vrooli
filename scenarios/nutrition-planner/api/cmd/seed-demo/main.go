package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/storage"
	_ "modernc.org/sqlite"

	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/starter"
)

func main() {
	databasePath := flag.String("db-path", "", "absolute SQLite path for an isolated test fixture")
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := run(ctx, *databasePath); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context, databasePath string) error {
	const scenario = "nutrition-planner"
	tuning := storage.SQLiteTuning{TxLock: "immediate"}
	var dsn string
	var err error
	if databasePath == "" {
		dsn, err = storage.SQLiteDSN(storage.SQLiteConfig{Scenario: scenario, Tuning: tuning})
	} else {
		if !filepath.IsAbs(databasePath) {
			return fmt.Errorf("--db-path must be absolute")
		}
		dsn, err = storage.SQLiteDSNAt(databasePath, tuning)
	}
	if err != nil {
		return err
	}
	db, err := database.Open(ctx, database.Config{
		Driver: database.DriverSQLite, Scenario: scenario, DSN: dsn, MaxOpenConns: 1, MaxIdleConns: 1,
	})
	if err != nil {
		return err
	}
	defer db.Close()
	if err := modules.InitializeDatabase(ctx, db); err != nil {
		return err
	}
	created, err := starter.EnsureDemo(ctx, db, schedule.System())
	if err != nil {
		return fmt.Errorf("install Nooch demo: %w", err)
	}
	if created {
		slog.Info("Created Nooch demo", "plan_days", 7, "includes", []string{"grocery needs", "stock", "example intake"})
	} else {
		slog.Info("Nooch demo already exists; retained the saved plan and history")
	}
	slog.Info("Choose the demo workspace in Settings or open its Today page", "workspace_name", starter.DemoWorkspaceName, "workspace_id", starter.DemoWorkspaceID, "path", "/today")
	return nil
}
