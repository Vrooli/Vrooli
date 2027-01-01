// Package testutil supplies disposable, role-separated databases for API tests.
package testutil

import (
	"database/sql"
	"fmt"
	_ "github.com/lib/pq"
	"os"
	"seo-optimizer-api/internal/workspace"
	"testing"
	"time"
)

// Workspace gives each test its own migrated schema. Return only the restricted
// client pool so a test cannot accidentally use the migration owner's rights.
func Workspace(t *testing.T) *sql.DB {
	t.Helper()
	admin, client := os.Getenv("SEO_TEST_ADMIN_DSN"), os.Getenv("SEO_TEST_CLIENT_DSN")
	if admin == "" || client == "" {
		t.Skip("set disposable SEO_TEST_ADMIN_DSN and SEO_TEST_CLIENT_DSN")
	}
	ctx := t.Context()
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	open := func(dsn string) *sql.DB {
		d, e := sql.Open("postgres", dsn)
		check(e)
		t.Cleanup(func() { d.Close() })
		return d
	}
	db := open(admin)
	schema := fmt.Sprintf("runs_%d", time.Now().UnixNano())
	_, e := db.Exec("CREATE SCHEMA " + schema)
	check(e)
	t.Cleanup(func() { _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); check(err) })
	app := open(client + " search_path=" + schema)
	var role string
	check(app.QueryRow("SELECT quote_ident(current_user) FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolbypassrls").Scan(&role))
	owner := open(admin + " search_path=" + schema)
	check(workspace.Migrate(ctx, owner))
	for _, grant := range []string{
		"USAGE ON SCHEMA " + schema,
		"SELECT ON schema_migrations_seo_workspace,schema_migration_lineage_seo_workspace",
		"SELECT, INSERT, UPDATE ON seo_workspaces,seo_projects,seo_properties,seo_batches",
		"SELECT, INSERT ON seo_records,seo_activity,seo_batch_events,seo_reviews",
		"USAGE ON ALL SEQUENCES IN SCHEMA " + schema,
	} {
		_, e = owner.Exec("GRANT " + grant + " TO " + role)
		check(e)
	}
	check(workspace.CheckInstallation(ctx, app))
	return app
}
