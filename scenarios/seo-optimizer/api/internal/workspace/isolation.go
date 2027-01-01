package workspace

import (
	"context"
	"database/sql"
	"errors"
)

var ErrUnsafeRole = errors.New("workspace runtime must be a non-owner role without privileged memberships, schema creation, history mutation or maintenance rights")

// VerifyRuntime checks the connected database identity. Run separately from
// Migrate using the proposed application pool. This preflight never enables
// hosted operation or grants permissions.
func VerifyRuntime(ctx context.Context, db *sql.DB) error {
	var safe bool
	err := db.QueryRowContext(ctx, `
 SELECT NOT EXISTS (
    SELECT FROM pg_roles r WHERE pg_has_role(r.oid,'MEMBER') AND
      (r.rolsuper OR r.rolbypassrls OR r.rolcreaterole OR r.rolcreatedb OR r.rolreplication)
  ) AND NOT has_schema_privilege(current_schema(),'CREATE')
    AND NOT has_function_privilege('seo_purge_expired(uuid,uuid,uuid,bigint,text,timestamptz,text[],boolean)','EXECUTE')
    AND NOT has_table_privilege('seo_erasure_receipts','SELECT,INSERT,UPDATE,DELETE,TRUNCATE')
    AND NOT has_table_privilege('seo_installation','SELECT,INSERT,UPDATE,DELETE,TRUNCATE')
    AND NOT has_table_privilege('schema_migrations_seo_workspace','INSERT,UPDATE,DELETE,TRUNCATE')
    AND NOT has_table_privilege('schema_migration_lineage_seo_workspace','INSERT,UPDATE,DELETE,TRUNCATE')
    AND NOT has_table_privilege('seo_records','UPDATE,DELETE')
    AND NOT has_table_privilege('seo_activity','UPDATE,DELETE')
    AND NOT has_table_privilege('seo_reviews','UPDATE,DELETE')
    AND NOT has_table_privilege('seo_batch_events','UPDATE,DELETE')
    AND count(*)=10 AND bool_and(c.relrowsecurity AND c.relforcerowsecurity AND
      NOT pg_has_role(c.relowner,'MEMBER') AND NOT has_table_privilege(c.oid,'DELETE,TRUNCATE,TRIGGER') AND
      (c.relname IN ('seo_installation','seo_erasure_receipts') OR
        (has_table_privilege(c.oid,'SELECT') AND has_table_privilege(c.oid,'INSERT')
         AND (c.relname IN ('seo_reviews','seo_batch_events','seo_records','seo_activity') OR has_table_privilege(c.oid,'UPDATE')))))
 FROM pg_class c WHERE c.oid IN ('seo_workspaces'::regclass,'seo_projects'::regclass,
  'seo_properties'::regclass,'seo_reviews'::regclass,'seo_batches'::regclass,'seo_batch_events'::regclass,
  'seo_records'::regclass,'seo_activity'::regclass,'seo_erasure_receipts'::regclass,'seo_installation'::regclass)`).Scan(&safe)
	if err != nil {
		return err
	}
	if !safe {
		return ErrUnsafeRole
	}
	return nil
}
