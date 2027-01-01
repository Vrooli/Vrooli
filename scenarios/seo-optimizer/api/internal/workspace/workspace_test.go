package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	_ "github.com/lib/pq"
	"github.com/vrooli/api-core/database"
	"seo-optimizer-api/internal/seo"
)

// [REQ:SEO-STORAGE]
func TestReviewedMigration(t *testing.T) {
	id, err := database.DescribeMigrations(schema{})
	if err != nil {
		t.Fatal(err)
	}
	if id.SetDigest != migrationDigest {
		t.Fatalf("workspace migrations changed, review before applying %s", id.SetDigest)
	}
}

func TestProjectInput(t *testing.T) {
	for _, s := range []string{"//a.test", "https://foo:bar@a.test", "file:///etc/passwd", "https://", "https://bad host"} {
		p := Project{Name: "Site", URL: s}
		if p.validate() == nil {
			t.Errorf("accepted %q", s)
		}
	}
	for _, s := range []string{"", "https://a.test/a?b=1#contact"} {
		p := Project{Name: " Site ", URL: s}
		if p.validate() != nil || p.Name != "Site" || p.URL != s {
			t.Errorf("lost original address %q", s)
		}
	}
}

// This test creates an isolated schema in an explicitly supplied disposable DB.
// A separate login exercises RLS with neither ownership nor bypass privileges.
func TestPostgresWorkspace(t *testing.T) {
	adminDSN, clientDSN := os.Getenv("SEO_TEST_ADMIN_DSN"), os.Getenv("SEO_TEST_CLIENT_DSN")
	if adminDSN == "" || clientDSN == "" {
		t.Skip("set SEO_TEST_ADMIN_DSN and SEO_TEST_CLIENT_DSN for a disposable Postgres database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func(dsn string) *sql.DB {
		db, err := sql.Open("postgres", dsn)
		check(err)
		t.Cleanup(func() { db.Close() })
		return db
	}
	admin := open(adminDSN)
	name := "seo_test_" + time.Now().UTC().Format("20060102150405000000")
	_, err := admin.ExecContext(ctx, "CREATE SCHEMA "+name)
	check(err)
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + name + " CASCADE"); err != nil {
			t.Error(err)
		}
	})
	db := open(adminDSN + " search_path=" + name)
	client := open(clientDSN + " search_path=" + name)
	var role string
	check(client.QueryRowContext(ctx, "SELECT quote_ident(current_user) FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolbypassrls").Scan(&role))
	check(database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(seo.Schema)))
	check(Migrate(ctx, db))
	check(database.EnsureSchemas(ctx, db, database.SchemaProviderFunc(seo.Schema)))
	check(Migrate(ctx, db))
	_, err = db.ExecContext(ctx, "GRANT USAGE ON SCHEMA "+name+" TO "+role+"; GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA "+name+" TO "+role+"; GRANT USAGE ON ALL SEQUENCES IN SCHEMA "+name+" TO "+role)
	check(err)
	makeProject := func(actor string) Project {
		p, err := Create(ctx, client, actor, Project{Name: "Example", URL: "https://example.test/a", Goal: "Book a call"})
		check(err)
		if p.Revision != 1 || len(p.Properties) != 1 || p.URL != p.Properties[0].URL {
			t.Fatal(p)
		}
		return p
	}
	p, q, other := makeProject("alice"), makeProject("alice"), makeProject("bob")
	if p.WorkspaceID == other.WorkspaceID || p.ID == q.ID || p.WorkspaceID != q.WorkspaceID {
		t.Fatal("incorrect scope")
	}
	if _, _, err = Begin(ctx, client, "bob", p.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("cross-tenant read: %v", err)
	}
	projects, err := List(ctx, client, "alice")
	check(err)
	if len(projects) != 2 {
		t.Fatal(projects)
	}
	_, err = PutSettings(ctx, client, "alice", json.RawMessage(`{"name":"Alice"}`), 0)
	check(err)
	if _, err = PutSettings(ctx, client, "alice", json.RawMessage(`{}`), 0); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if _, err = GetSettings(ctx, client, "bob"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	a, err := GetSettings(ctx, client, "alice")
	check(err)
	if a.Revision != 1 {
		t.Fatal(a)
	}
	record := Record{Kind: "note", Key: "task", Data: json.RawMessage(`{"source":"private"}`)}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			tx, site, e := Begin(ctx, client, "alice", p.ID)
			if e == nil {
				defer tx.Rollback()
				_, e = Put(ctx, tx, site, record)
				if e == nil {
					e = tx.Commit()
				}
			}
			results <- e
		})
	}
	wg.Wait()
	close(results)
	wins := 0
	for e := range results {
		if e == nil {
			wins++
		} else if !errors.Is(e, ErrConflict) {
			t.Fatal(e)
		}
	}
	if wins != 1 {
		t.Fatalf("%d writes won", wins)
	}
	tx, _, err := Begin(ctx, client, "alice", q.ID)
	check(err)
	defer tx.Rollback()
	var n int
	check(tx.QueryRowContext(ctx, "SELECT count(*) FROM seo_records").Scan(&n))
	if n != 0 {
		t.Fatal("RLS leaked sibling records")
	}
	check(tx.Commit())
	tx, p, err = Begin(ctx, client, "alice", p.ID)
	check(err)
	defer tx.Rollback()
	records, err := ListRecords(ctx, tx, p)
	check(err)
	if len(records) != 1 || records[0].Revision != 1 {
		t.Fatal(records)
	}
	_, err = Remove(ctx, tx, p, records[0])
	check(err)
	records, err = ListRecords(ctx, tx, p)
	check(err)
	if len(records) != 0 {
		t.Fatal(records)
	}
	rec, err := Put(ctx, tx, p, record)
	check(err)
	if rec.Revision != 3 {
		t.Fatalf("revision reused: %d", rec.Revision)
	}
	hist, err := History(ctx, tx, p)
	check(err)
	if len(hist) != 3 {
		t.Fatal(hist)
	}
	ev, err := Events(ctx, tx, p, true)
	check(err)
	if len(ev) != 5 {
		t.Fatal(ev)
	}
	check(tx.Commit())
	newName, newURL := "Name", "https://example.test/b"
	before := p.ScopeChangedAt
	p, err = Change(ctx, client, "alice", p.ID, "update", Changes{Revision: 1, Name: &newName}, nil)
	check(err)
	if !p.ScopeChangedAt.Equal(before) {
		t.Fatal("rename changed evidence scope")
	}
	p, err = Change(ctx, client, "alice", p.ID, "update", Changes{Revision: 2, URL: &newURL}, nil)
	check(err)
	if !p.ScopeChangedAt.After(before) || len(p.Properties) != 2 || p.URL != newURL {
		t.Fatal(p)
	}
	revoke := func(ctx context.Context, tx *sql.Tx, p Project) error {
		_, err := Put(ctx, tx, p, Record{Kind: "settings", Key: "policy", Data: json.RawMessage(`{"grant":"off"}`)})
		return err
	}
	p, err = Change(ctx, client, "alice", p.ID, "delete", Changes{Revision: 3}, revoke)
	check(err)
	if _, _, err = Begin(ctx, client, "alice", p.ID); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("deleted project visible: %v", err)
	}
	p, err = Change(ctx, client, "alice", p.ID, "restore", Changes{Revision: 4}, nil)
	check(err)
	if p.Revision != 5 || p.DeletedAt != nil {
		t.Fatal(p)
	}
	_, err = db.ExecContext(ctx, "DROP POLICY seo_scoped ON seo_records")
	check(err)
	if Migrate(ctx, db) == nil {
		t.Fatal("missing row policy went undetected")
	}
}
