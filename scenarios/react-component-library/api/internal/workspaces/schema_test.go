package workspaces

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	apidb "github.com/vrooli/api-core/database"
	db "github.com/vrooli/api-core/databasetest"

	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
)

// TestSchemaIsEnsureSchemasCompatible exercises the exact boot seam main.go
// uses: api-core applies the declared schema twice and reconciles declared
// columns. A schema that only works through a raw Exec would hide a boot
// failure until production.
func TestSchemaIsEnsureSchemasCompatible(t *testing.T) {
	sqlDB := db.NewSQLite(t)
	ctx := context.Background()
	provider := apidb.SchemaProviderFunc(Schema)

	require.NoError(t, apidb.EnsureSchemas(ctx, sqlDB, provider))
	require.NoError(t, apidb.EnsureSchemas(ctx, sqlDB, provider), "re-applying the schema is a no-op")

	for table, columns := range map[string][]string{
		"workspaces":                                  {"id", "name", "summary", "provenance", "tags_json", "binding_scenario", "binding_page", "theme_json", "options_json", "origin_workspace_id", "revision", "created_at", "updated_at"},
		"workspace_pages":                             {"id", "workspace_id", "name", "route", "page_type_id", "sort_order", "spec_json", "source_identity_json"},
		"workspace_displays":                          {"id", "page_id", "device", "width", "height", "sort_order"},
		"workspace_states":                            {"id", "display_id", "name", "args_json", "scenario_data_json", "status", "capture_id", "sort_order"},
		"workspace_state_capture_evidence":            {"workspace_id", "state_id", "request_token", "source_revision", "capture_id", "evidence_json", "captured_at"},
		"workspace_capture_receipts":                  {"id", "workspace_id", "state_id", "source_revision", "capture_id", "attempt_id", "request_token", "evidence_json", "captured_at"},
		"workspace_visual_comparisons":                {"id", "workspace_id", "state_id", "baseline_receipt_id", "current_receipt_id", "result_json", "heatmap_ref", "created_at"},
		"workspace_state_source_baselines":            {"id", "workspace_id", "state_id", "asset_id", "sha256", "source_locator", "created_at"},
		"workspace_state_source_baseline_acceptances": {"baseline_id", "workspace_id", "state_id", "accepted_by", "accepted_at", "acceptance_method"},
		"workspace_source_visual_comparisons":         {"id", "workspace_id", "state_id", "source_baseline_id", "current_receipt_id", "result_json", "heatmap_ref", "created_at"},
		"workspace_state_capture_attempts":            {"workspace_id", "state_id", "source_revision", "attempt_id", "request_token", "state", "error", "created_at", "updated_at"},
		"workspace_revisions":                         {"id", "workspace_id", "revision", "snapshot_json", "actor", "created_at"},
		"workspace_assets":                            {"id", "workspace_id", "name", "mime", "bytes", "width", "height", "fidelity", "sha256", "rights_status", "rights_json", "rights_revision", "data", "created_at"},
		"device_studio_shot_archives":                 {"id", "owner", "format", "source_project_id", "source_shot_id", "source_revision", "package_sha256", "bundle_sha256", "payload_sha256", "packet_sha256", "media_count", "byte_count", "bundle", "created_at"},
		"workspace_asset_rights_revisions":            {"asset_id", "revision", "sha256", "rights_json", "recorded_by", "recorded_at"},
		"workspace_migrations": {
			"source", "source_id", "workspace_id",
			"migrated_at",
		},
	} {
		live, err := tableColumns(ctx, sqlDB, table)
		require.NoError(t, err)
		for _, column := range columns {
			require.Truef(t, live[column], "%s must declare %s", table, column)
		}
	}
}

func TestAssetRightsSchemaUpgradePreservesLegacyBytesAndFailsClosed(t *testing.T) {
	ctx := context.Background()
	sqlDB := db.NewSQLite(t)
	_, err := sqlDB.ExecContext(ctx, `CREATE TABLE workspace_assets (
		id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, name TEXT NOT NULL, mime TEXT NOT NULL,
		bytes INTEGER NOT NULL DEFAULT 0, width INTEGER NOT NULL DEFAULT 0, height INTEGER NOT NULL DEFAULT 0,
		fidelity TEXT NOT NULL DEFAULT 'reference', data BLOB NOT NULL, created_at TEXT NOT NULL
	)`)
	require.NoError(t, err)
	legacyBytes := []byte("legacy-reference")
	_, err = sqlDB.ExecContext(ctx, `INSERT INTO workspace_assets
		(id, workspace_id, name, mime, bytes, width, height, fidelity, data, created_at)
		VALUES ('asset-legacy', 'ws-legacy', 'reference.png', 'image/png', ?, 0, 0, 'reference', ?, '2026-11-20T00:00:00Z')`, len(legacyBytes), legacyBytes)
	require.NoError(t, err)

	require.NoError(t, apidb.EnsureSchemas(ctx, sqlDB, apidb.SchemaProviderFunc(Schema)))
	var got []byte
	var hash, status, rightsJSON string
	var revision int
	require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT data, sha256, rights_status, rights_json, rights_revision FROM workspace_assets WHERE id = 'asset-legacy'`).Scan(&got, &hash, &status, &rightsJSON, &revision))
	require.Equal(t, legacyBytes, got)
	require.Empty(t, hash)
	require.Equal(t, "unspecified", status)
	require.Equal(t, "{}", rightsJSON)
	require.Zero(t, revision)
}

func TestWorkspacePageSourceIdentitySchemaUpgradePreservesLegacyRows(t *testing.T) {
	ctx := context.Background()
	sqlDB := db.NewSQLite(t)
	_, err := sqlDB.ExecContext(ctx, `CREATE TABLE workspaces (
		id TEXT PRIMARY KEY, name TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '', provenance TEXT NOT NULL DEFAULT 'authored',
		tags_json TEXT NOT NULL DEFAULT '[]', binding_scenario TEXT NOT NULL DEFAULT '', binding_page TEXT NOT NULL DEFAULT '',
		theme_json TEXT NOT NULL DEFAULT '{}', options_json TEXT NOT NULL DEFAULT '{}', origin_workspace_id TEXT NOT NULL DEFAULT '',
		revision INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL
	)`)
	require.NoError(t, err)
	_, err = sqlDB.ExecContext(ctx, `INSERT INTO workspaces (id, name, created_at, updated_at)
		VALUES ('ws_legacy', 'Legacy', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	require.NoError(t, err)
	_, err = sqlDB.ExecContext(ctx, `CREATE TABLE workspace_pages (
		id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, name TEXT NOT NULL,
		route TEXT NOT NULL DEFAULT '', page_type_id TEXT NOT NULL DEFAULT '',
		sort_order INTEGER NOT NULL DEFAULT 0, spec_json TEXT NOT NULL DEFAULT '{}'
	)`)
	require.NoError(t, err)
	_, err = sqlDB.ExecContext(ctx, `INSERT INTO workspace_pages
		(id, workspace_id, name, route, page_type_id, sort_order, spec_json)
		VALUES ('pg_legacy', 'ws_legacy', 'Legacy page', '/', '', 0, '{"root":{}}')`)
	require.NoError(t, err)

	require.NoError(t, apidb.EnsureSchemas(ctx, sqlDB, apidb.SchemaProviderFunc(Schema)))
	var name, specJSON, sourceIdentityJSON string
	require.NoError(t, sqlDB.QueryRowContext(ctx, `SELECT name, spec_json, source_identity_json FROM workspace_pages WHERE id='pg_legacy'`).Scan(&name, &specJSON, &sourceIdentityJSON))
	require.Equal(t, "Legacy page", name)
	require.JSONEq(t, `{"root":{}}`, specJSON)
	require.Empty(t, sourceIdentityJSON, "legacy rows have no declared source identity")
	columns, err := tableColumns(ctx, sqlDB, "workspace_pages")
	require.NoError(t, err)
	require.Contains(t, columns, "source_identity_json")
}

func TestSchemaEnforcesCascadeAndRevisionUniqueness(t *testing.T) {
	sqlDB := db.NewSQLite(t)
	ctx := context.Background()
	require.NoError(t, apidb.EnsureSchemas(ctx, sqlDB, apidb.SchemaProviderFunc(Schema)))

	repo := NewSQLiteRepository(sqlDB)
	created, err := repo.Create(ctx, &workspacev1.CreateWorkspaceRequest{Name: "Cascade"})
	require.NoError(t, err)

	// A second snapshot at the same revision is not history.
	_, err = sqlDB.ExecContext(ctx, `INSERT INTO workspace_revisions
		(id, workspace_id, revision, snapshot_json, actor, created_at)
		VALUES ('rv_duplicate', ?, 1, '{}', '', '2026-11-19T12:00:00.000Z')`, created.Id)
	require.Error(t, err)

	require.NoError(t, repo.Delete(ctx, created.Id))
	var pages int
	require.NoError(t, sqlDB.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM workspace_pages WHERE workspace_id = ?`, created.Id).Scan(&pages))
	require.Zero(t, pages)
}
