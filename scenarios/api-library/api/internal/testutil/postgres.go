package testutil

import (
	"database/sql"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	// Register the driver used by explicitly configured PostgreSQL test fixtures.
	_ "github.com/lib/pq"
)

// OpenPostgresTestDB creates an isolated schema in the explicitly configured
// test database. It never falls back to scenario or operator PostgreSQL settings.
func OpenPostgresTestDB(t testing.TB, ddl string) *sql.DB {
	t.Helper()
	u := testDatabaseURL(t)
	name := "api_library_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	query := u.Query()
	query.Set("search_path", name)
	u.RawQuery = query.Encode()
	pool, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal("open test database")
	}
	pool.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = pool.Close() })
	prepareTestSchema(t, pool, name, ddl)
	return pool
}

func testDatabaseURL(t testing.TB) *url.URL {
	t.Helper()
	raw := strings.TrimSpace(os.Getenv("TEST_DATABASE_URL"))
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to run isolated PostgreSQL tests")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("invalid TEST_DATABASE_URL")
	}
	return u
}

func prepareTestSchema(t testing.TB, pool *sql.DB, name, ddl string) {
	t.Helper()
	quoted := `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
	if _, err := pool.Exec("CREATE SCHEMA " + quoted); err != nil {
		t.Fatalf("create isolated test schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := pool.Exec("DROP SCHEMA " + quoted + " CASCADE"); err != nil {
			t.Errorf("remove isolated test schema: %v", err)
		}
	})
	verifyTestSchema(t, pool, name)
	initializeTestSchema(t, pool, ddl)
}

func verifyTestSchema(t testing.TB, pool *sql.DB, name string) {
	t.Helper()
	var current string
	if err := pool.QueryRow("SELECT current_schema()").Scan(&current); err != nil || current != name {
		t.Fatal("test schema isolation failed")
	}
}

func initializeTestSchema(t testing.TB, pool *sql.DB, ddl string) {
	t.Helper()
	ddl = strings.ReplaceAll(ddl, `CREATE EXTENSION IF NOT EXISTS "uuid-ossp";`, "")
	ddl = strings.ReplaceAll(ddl, "uuid_generate_v4()", "gen_random_uuid()")
	if _, err := pool.Exec(ddl); err != nil {
		t.Fatalf("initialize isolated test schema: %v", err)
	}
}
