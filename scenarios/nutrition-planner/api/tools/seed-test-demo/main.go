package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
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
	if err := validateTestDatabasePath(databasePath); err != nil {
		return err
	}
	tuning := storage.SQLiteTuning{TxLock: "immediate"}
	dsn, err := storage.SQLiteDSNAt(databasePath, tuning)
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
	created, err := starter.EnsureDemoDataset(ctx, db, schedule.System(), starter.DefaultWorkspaceID, "My Nooch workspace")
	if err != nil {
		return fmt.Errorf("install isolated Nooch test fixture: %w", err)
	}
	if created {
		slog.Info("Created isolated Nooch test fixture", "plan_days", 7, "includes", []string{"grocery needs", "stock", "example intake"})
	} else {
		slog.Info("Isolated Nooch test fixture already exists; retained the saved plan and history")
	}
	slog.Info("Fixture is available only to the isolated Test Genie browser database")
	return nil
}

func validateTestDatabasePath(databasePath string) error {
	if os.Getenv("TEST_GENIE_SEEDS") != "1" {
		return fmt.Errorf("this fixture seeder is restricted to isolated Test Genie runs")
	}
	if databasePath == "" || !filepath.IsAbs(databasePath) {
		return fmt.Errorf("--db-path must be an absolute path inside the Test Genie storage root")
	}
	root := os.Getenv("VROOLI_STORAGE_ROOT")
	leasedPath := os.Getenv("PLAYBOOKS_SQLITE_PATH")
	if root == "" || leasedPath == "" {
		return fmt.Errorf("Test Genie storage root and SQLite lease are required")
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve Test Genie storage root: %w", err)
	}
	resolvedDB, err := filepath.Abs(databasePath)
	if err != nil {
		return fmt.Errorf("resolve fixture database path: %w", err)
	}
	resolvedLease, err := filepath.Abs(leasedPath)
	if err != nil {
		return fmt.Errorf("resolve Test Genie SQLite lease: %w", err)
	}
	resolvedDB = filepath.Clean(resolvedDB)
	resolvedLease = filepath.Clean(resolvedLease)
	if resolvedDB != resolvedLease {
		return fmt.Errorf("fixture database path must match the active Test Genie SQLite lease")
	}
	relative, err := filepath.Rel(resolvedRoot, resolvedDB)
	if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) || filepath.IsAbs(relative) {
		return fmt.Errorf("fixture database path must be inside the Test Genie storage root")
	}
	return nil
}
