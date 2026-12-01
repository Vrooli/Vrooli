package main

import (
	"context"
	"flag"
	"fmt"
	"log"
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
	if err := modules.InitializeDatabase(ctx, db.Primary()); err != nil {
		return err
	}
	created, err := starter.EnsureDemo(ctx, db.Primary(), schedule.System())
	if err != nil {
		return fmt.Errorf("install Nooch demo: %w", err)
	}
	if created {
		fmt.Println("Created Nooch demo with a seven-day plan, grocery needs, stock, and example intake.")
	} else {
		fmt.Println("Nooch demo already exists. Retained the saved plan and history.")
	}
	fmt.Printf("Choose %s in Settings, or open /today?workspace=%s.\n", starter.DemoWorkspaceName, starter.DemoWorkspaceID)
	return nil
}
