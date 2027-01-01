package workspace

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"io/fs"

	"github.com/vrooli/api-core/database"
)

//go:embed migrations/*.sql
var migrations embed.FS

type schema struct{}

func (schema) DomainID() string                      { return "seo_workspace" }
func (schema) MigrationMode() database.MigrationMode { return database.MigrationModeVersioned }
func (schema) Migrations() fs.FS                     { dir, _ := fs.Sub(migrations, "migrations"); return dir }

// Migrate installs the new workspace domain alongside the compatibility schema.
// An existing but untracked workspace table is never stamped as a baseline.
func Migrate(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `DO $baseline$
 BEGIN
 PERFORM pg_advisory_xact_lock(hashtext('seo_workspace_baseline'));
 IF to_regclass('schema_migrations_seo_workspace') IS NULL THEN
   IF to_regclass('seo_workspaces') IS NOT NULL OR to_regclass('seo_projects') IS NOT NULL THEN
     RAISE EXCEPTION 'untracked SEO workspace schema';
   END IF;
   CREATE TABLE schema_migrations_seo_workspace (id bigserial PRIMARY KEY,version_id bigint NOT NULL,is_applied boolean NOT NULL,tstamp timestamp NOT NULL DEFAULT now());
   INSERT INTO schema_migrations_seo_workspace(version_id,is_applied) VALUES(0,true);
 END IF;
 END $baseline$`)
	if err != nil {
		return err
	}
	state, err := database.ObserveMigrations(ctx, db, schema{})
	if err != nil {
		return err
	}
	if state.Pending {
		// Existing private installations must have the project + execution
		// lineage. Fresh databases and an interrupted initial install are valid.
		switch state.CurrentVersion {
		case 0, 20261231000100, 20261231000200:
		default:
			return errors.New("unexpected workspace migration predecessor")
		}
		if _, err = database.ApplyMigrations(ctx, db, "postgres", schema{}, migrationDigest, state.CurrentVersion); err != nil {
			return err
		}
	}
	return verifySchema(ctx, db)
}

// CheckInstallation is read-only. The application login never owns migrations.
func CheckInstallation(ctx context.Context, db *sql.DB) error {
	if err := VerifyRuntime(ctx, db); err != nil {
		return err
	}
	state, err := database.ObserveMigrations(ctx, db, schema{})
	if err != nil {
		return err
	}
	if state.Pending {
		return errors.New("workspace migration required before startup")
	}
	return verifySchema(ctx, db)
}

func verifySchema(ctx context.Context, db *sql.DB) error {
	var valid bool
	err := db.QueryRowContext(ctx, `SELECT count(*)=10 AND bool_and(c.relrowsecurity AND c.relforcerowsecurity
 AND (SELECT count(*)=1 AND bool_and(polcmd='*') FROM pg_policy WHERE polrelid=c.oid AND polpermissive)
 AND EXISTS (SELECT FROM pg_constraint WHERE conrelid=c.oid AND contype='p' AND convalidated)
 AND (c.relname IN ('seo_projects','seo_workspaces','seo_installation','seo_erasure_receipts') OR EXISTS (
 SELECT FROM pg_constraint WHERE conrelid=c.oid AND contype='f' AND convalidated AND (confrelid='seo_projects'::regclass AND cardinality(conkey)=2
  OR c.relname='seo_batches' AND confrelid='seo_reviews'::regclass AND cardinality(conkey)=4
  OR c.relname='seo_batch_events' AND confrelid='seo_batches'::regclass AND cardinality(conkey)=4) AND confdeltype='c')))
 AND to_regclass('seo_primary_property') IS NOT NULL
 AND EXISTS(SELECT FROM pg_policy WHERE polrelid='seo_projects'::regclass AND polname='seo_erasure_required' AND NOT polpermissive)
 AND EXISTS(SELECT FROM pg_policy WHERE polrelid='seo_projects'::regclass AND polname='seo_bound_project' AND NOT polpermissive)
 AND EXISTS(SELECT FROM pg_policy WHERE polrelid='seo_records'::regclass AND polname='seo_active_payload' AND NOT polpermissive)
 AND to_regprocedure('seo_purge_expired(uuid,uuid,uuid,bigint,text,timestamptz,text[],boolean)') IS NOT NULL
 FROM pg_class c WHERE c.oid IN ('seo_workspaces'::regclass,'seo_projects'::regclass,'seo_properties'::regclass,'seo_records'::regclass,'seo_activity'::regclass,
 'seo_reviews'::regclass,'seo_batches'::regclass,'seo_batch_events'::regclass,
 'seo_installation'::regclass,'seo_erasure_receipts'::regclass)`).Scan(&valid)
	if err != nil {
		return err
	}
	if !valid {
		return errors.New("SEO workspace keys or row policies are missing")
	}
	return nil
}

const migrationDigest = "sha256:71e39658145771bae89626010eaa2ca41e1fc53a0a3711c8bf425150d9e526ce"
