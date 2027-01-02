package workspace

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/vrooli/api-core/database"
)

type preRetention struct{ schema }

func (preRetention) Migrations() fs.FS {
	prev := fstest.MapFS{}
	dir := schema{}.Migrations()
	files, _ := fs.ReadDir(dir, ".")
	for _, f := range files {
		if f.Name()[:14] > "20261231000200" {
			continue
		}
		b, _ := fs.ReadFile(dir, f.Name())
		prev[f.Name()] = &fstest.MapFile{Data: b}
	}
	return prev
}

// [REQ:SEO-STORAGE]
// This runs only inside explicitly configured disposable schemas. The runtime
// login cannot write retention evidence, even for a project it created.
func TestRetentionAuthorityAndBackupReplay(t *testing.T) {
	adminDSN, clientDSN := os.Getenv("SEO_TEST_ADMIN_DSN"), os.Getenv("SEO_TEST_CLIENT_DSN")
	if adminDSN == "" || clientDSN == "" {
		t.Skip("set disposable PostgreSQL DSNs")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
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
	query := func(db *sql.DB, q string, args ...any) string {
		t.Helper()
		var s string
		check(db.QueryRowContext(ctx, q, args...).Scan(&s))
		return s
	}
	run := func(db *sql.DB, q string, args ...any) {
		t.Helper()
		_, err := db.ExecContext(ctx, q, args...)
		check(err)
	}
	admin := open(adminDSN)
	setup := func(prefix string) (*sql.DB, string) {
		name := fmt.Sprintf("seo_%s_%d", prefix, time.Now().UnixNano())
		run(admin, "CREATE SCHEMA "+name)
		t.Cleanup(func() {
			if _, err := admin.Exec("DROP SCHEMA " + name + " CASCADE"); err != nil {
				t.Error(err)
			}
		})
		return open(adminDSN + " search_path=" + name), name
	}
	live, name := setup("origin")
	client := open(clientDSN + " search_path=" + name)
	runtime := query(client, `SELECT quote_ident(current_user) FROM pg_roles WHERE rolname=current_user AND NOT rolsuper AND NOT rolbypassrls`)
	// Provision the previous released migration set before testing the upgrade.
	run(live, `CREATE TABLE schema_migrations_seo_workspace (id bigserial PRIMARY KEY,version_id bigint NOT NULL,is_applied boolean NOT NULL,tstamp timestamp NOT NULL DEFAULT now());
 INSERT INTO schema_migrations_seo_workspace(version_id,is_applied) VALUES(0,true)`)
	_, err := database.ApplyMigrations(ctx, live, "postgres", preRetention{}, "sha256:fce9a7a9110dedf16db876da7642945fd4f03cb65a21da1144a7ba60947abd79", 0)
	check(err)
	run(live, "GRANT USAGE ON SCHEMA "+name+" TO "+runtime)
	run(live, "GRANT SELECT,INSERT,UPDATE ON seo_workspaces,seo_projects,seo_properties,seo_batches TO "+runtime)
	run(live, "GRANT SELECT,INSERT ON seo_records,seo_activity,seo_batch_events TO "+runtime)
	run(live, "GRANT SELECT,INSERT ON seo_reviews TO "+runtime)
	run(live, "GRANT USAGE ON ALL SEQUENCES IN SCHEMA "+name+" TO "+runtime)
	p, err := Create(ctx, client, "alice", Project{Name: "Private reference", URL: "https://same.example/"})
	check(err)
	q, err := Create(ctx, client, "bob", Project{Name: "Sibling", URL: p.URL})
	check(err)
	_, err = PutSettings(ctx, client, "alice", json.RawMessage(`{"preferred":"`+p.ID+`"}`), 0)
	check(err)
	tx, _, err := Begin(ctx, client, "alice", p.ID)
	check(err)
	defer tx.Rollback()
	_, err = Put(ctx, tx, p, Record{Kind: "note", Key: "private", Data: json.RawMessage(`{"private":"remove me"}`)})
	check(err)
	var metadata int
	check(tx.QueryRowContext(ctx, "SELECT count(*) FROM seo_projects").Scan(&metadata))
	if metadata != 1 {
		t.Fatal("scoped project metadata leaked")
	}
	check(tx.Commit())
	check(Migrate(ctx, live))
	check(Migrate(ctx, live))
	if err := CheckInstallation(ctx, client); err == nil {
		t.Fatal("missing migration read permission went undetected")
	}
	run(live, "GRANT SELECT ON schema_migrations_seo_workspace,schema_migration_lineage_seo_workspace TO "+runtime)
	check(CheckInstallation(ctx, client))
	run(live, "GRANT UPDATE ON seo_reviews TO "+runtime)
	if !errors.Is(CheckInstallation(ctx, client), ErrUnsafeRole) {
		t.Fatal("editable approval accepted")
	}
	run(live, "REVOKE UPDATE ON seo_reviews FROM "+runtime)
	check(CheckInstallation(ctx, client))
	sibling, err := Create(ctx, client, "alice", Project{Name: "Second goal", URL: p.URL})
	check(err)
	tx, _, err = Begin(ctx, client, "alice", p.ID)
	check(err)
	defer tx.Rollback()
	check(tx.QueryRowContext(ctx, "SELECT count(*) FROM seo_projects").Scan(&metadata))
	if metadata != 1 {
		t.Fatal("bound transaction exposed another project in its own workspace")
	}
	check(tx.Rollback())
	if !errors.Is(VerifyRuntime(ctx, live), ErrUnsafeRole) {
		t.Fatal("migration owner admitted as runtime")
	}
	run(live, "GRANT DELETE ON seo_projects TO "+runtime)
	if !errors.Is(VerifyRuntime(ctx, client), ErrUnsafeRole) {
		t.Fatal("overprivileged runtime accepted")
	}
	tx, _, err = Begin(ctx, client, "alice", p.ID)
	check(err)
	defer tx.Rollback()
	result, e := tx.ExecContext(ctx, "DELETE FROM seo_projects WHERE id=$1", p.ID)
	if e == nil {
		if n, _ := result.RowsAffected(); n != 0 {
			t.Fatal("runtime physically deleted project")
		}
	}
	check(tx.Rollback())
	run(live, "REVOKE DELETE ON seo_projects FROM "+runtime)
	install := query(live, "SELECT id FROM seo_installation")
	// Reconstruct the pre-deletion backup into an isolated recovery database
	// namespace. An unrelated installation receives a distinct ID.
	recovery, _ := setup("restore")
	other, _ := setup("independent")
	check(Migrate(ctx, recovery))
	check(Migrate(ctx, other))
	run(recovery, "UPDATE seo_installation SET id=$1", install)
	run(live, `INSERT INTO seo_reviews VALUES ($1,$2,'alice',gen_random_uuid(),1,now(),'{"note":"private"}')`, p.WorkspaceID, p.ID)
	run(live, `INSERT INTO seo_batches(workspace_id,project_id,actor,id,review_id,request_key,request_digest,state,receipt)
 SELECT workspace_id,project_id,actor,gen_random_uuid(),id,'key','digest','completed','{"progress":100}' FROM seo_reviews`)
	run(live, `INSERT INTO seo_batch_events SELECT workspace_id,project_id,actor,id,1,'completed','task','private',now() FROM seo_batches`)
	for _, table := range []string{"seo_workspaces", "seo_projects", "seo_properties", "seo_records", "seo_reviews", "seo_batches", "seo_batch_events"} {
		run(recovery, "INSERT INTO "+table+" SELECT * FROM "+name+"."+table)
	}
	otherID := query(other, "SELECT id FROM seo_installation")
	if otherID == install {
		t.Fatal("independent installations share an id")
	}
	const purge = `SELECT seo_purge_expired($1,$2,$3,$4,$5,clock_timestamp()+interval '30 days',ARRAY['personal-planner'],$6)`
	call := func(pool *sql.DB, installation, actor string, revision int64, replay bool) (bool, error) {
		var done bool
		err := pool.QueryRowContext(ctx, purge, installation, p.WorkspaceID, p.ID, revision, actor, replay).Scan(&done)
		return done, err
	}
	deny := func(pool *sql.DB, installation, actor string, revision int64, replay bool) {
		t.Helper()
		if _, e := call(pool, installation, actor, revision, replay); e == nil {
			t.Fatal("invalid purge succeeded")
		}
	}
	deny(live, install, "alice", 2, false)
	revoke := func(ctx context.Context, tx *sql.Tx, p Project) error {
		_, err := Put(ctx, tx, p, Record{Kind: "settings", Key: "policy", Data: json.RawMessage(`{"grant":"off"}`)})
		return err
	}
	deleted, err := Change(ctx, client, "alice", p.ID, "delete", Changes{Revision: p.Revision}, revoke)
	check(err)
	a, err := GetSettings(ctx, client, "alice")
	check(err)
	if strings.Contains(string(a.Data), p.ID) {
		t.Fatal("deleted preference survived")
	}
	deny(live, install, "alice", deleted.Revision, false)
	run(live, `UPDATE seo_projects SET deleted_at=clock_timestamp()-interval '169 hours' WHERE id=$1`, p.ID)
	if _, err = Change(ctx, client, "alice", p.ID, "restore", Changes{Revision: deleted.Revision}, nil); !errors.Is(err, ErrExpired) {
		t.Fatalf("expired restoration: %v", err)
	}
	ps, err := List(ctx, client, "alice")
	check(err)
	if len(ps) != 1 || ps[0].ID != sibling.ID {
		t.Fatal("expired personal data visible")
	}
	// Simulate a stale worker attempting to reuse an old project binding.
	tx, _, err = owner(ctx, client, "alice", false)
	check(err)
	defer tx.Rollback()
	check(bind(ctx, tx, p))
	if _, err = Get(ctx, tx, p, "note", "private"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("deleted payload visible to runtime role")
	}
	if _, err = Put(ctx, tx, p, Record{Kind: "note", Key: "late", Data: json.RawMessage(`{}`)}); err == nil {
		t.Fatal("late result accepted after deletion")
	}
	check(tx.Rollback())
	run(live, "UPDATE seo_batches SET state='reconciling'")
	deny(live, install, "alice", 2, false)
	if query(live, "SELECT count(*) FROM seo_erasure_receipts") != "0" {
		t.Fatal("failed erasure left a receipt")
	}
	run(live, "UPDATE seo_batches SET state='completed'")
	deny(client, install, "alice", 2, false)
	deny(live, otherID, "alice", 2, false)
	deny(live, install, "bob", 2, false)
	deny(live, install, "alice", 3, false)
	deny(recovery, install, "alice", 2, true)
	done, err := call(live, install, "alice", 2, false)
	check(err)
	if !done {
		t.Fatal("expected purge")
	}
	done, err = call(live, install, "alice", 2, false)
	check(err)
	if done {
		t.Fatal("duplicate erasure")
	}
	if query(live, `SELECT pending_owners[1] FROM seo_erasure_receipts WHERE backup_expiry IS NOT NULL`) != "personal-planner" {
		t.Fatal("external followup missing")
	}
	if _, e := other.ExecContext(ctx, `INSERT INTO seo_erasure_receipts SELECT * FROM `+name+`.seo_erasure_receipts`); e == nil {
		t.Fatal("cross-installation restore accepted")
	}
	run(recovery, `INSERT INTO seo_erasure_receipts SELECT * FROM `+name+`.seo_erasure_receipts`)
	run(recovery, "UPDATE seo_projects SET revision=3 WHERE id=$1", p.ID)
	deny(recovery, install, "alice", 2, true)
	run(recovery, "UPDATE seo_projects SET revision=1 WHERE id=$1", p.ID)
	done, err = call(recovery, install, "alice", 2, true)
	check(err)
	if !done {
		t.Fatal("restored projection survived")
	}
	for _, pool := range []*sql.DB{live, recovery} {
		for _, table := range []string{"seo_projects", "seo_records", "seo_properties", "seo_activity", "seo_reviews", "seo_batches", "seo_batch_events"} {
			column := "project_id"
			if table == "seo_projects" {
				column = "id"
			}
			if query(pool, "SELECT count(*) FROM "+table+" WHERE "+column+"=$1", p.ID) != "0" {
				t.Fatal("payload survived in " + table)
			}
		}
		if query(pool, "SELECT name FROM seo_projects WHERE id=$1", sibling.ID) != "Second goal" {
			t.Fatal("same owner, other project affected")
		}
		if query(pool, "SELECT name FROM seo_projects WHERE id=$1", q.ID) != "Sibling" {
			t.Fatal("other owner affected")
		}
	}
}
