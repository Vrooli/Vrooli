// Package browserdbtest creates private, file-backed pools for restart tests.
package browserdbtest

import (
	"context"
	"database/sql"

	"github.com/sirupsen/logrus"
	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/storage"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
)

func Open(path string, log *logrus.Logger) (*database.DB, error) {
	dsn, err := storage.SQLiteDSNAt(path, storage.SQLiteTuning{TimeFormat: "sqlite"})
	if err != nil {
		return nil, err
	}
	pool, err := coredb.Open(context.Background(), coredb.Config{Driver: coredb.DriverSQLite, DSN: dsn, Scenario: "device-control", MaxOpenConns: 1, MaxIdleConns: 1})
	if err != nil {
		return nil, err
	}
	if err = database.Initialize(pool.Primary()); err != nil {
		pool.Close()
		return nil, err
	}
	pool.SetTestPoolInitializer(func(_ context.Context, lease *sql.DB) error { return database.Initialize(lease) })
	return database.Bind(pool, log), nil
}
