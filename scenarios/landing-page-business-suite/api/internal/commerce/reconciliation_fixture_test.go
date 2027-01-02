package commerce

import (
	"context"
	"database/sql"
	"testing"

	_ "github.com/lib/pq"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
)

// Each test owns its database. Reopening only the connection pool preserves
// the durable state across simulated worker restarts.
func reconciliationFixture(t *testing.T, database string) func() *sql.DB {
	t.Helper()
	container, err := postgres.Run(t.Context(), "postgres:16-alpine", postgres.WithDatabase(database),
		postgres.WithUsername("lpbs"), postgres.WithPassword("test-only"), postgres.BasicWaitStrategies())
	if err != nil {
		t.Fatalf("start isolated PostgreSQL fixture: %v", err)
	}
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })
	dsn, err := container.ConnectionString(t.Context(), "sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	return func() *sql.DB {
		t.Helper()
		db, err := sql.Open("postgres", dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		if err := db.PingContext(t.Context()); err != nil {
			t.Fatalf("connect to isolated PostgreSQL fixture: %v", err)
		}
		return db
	}
}
