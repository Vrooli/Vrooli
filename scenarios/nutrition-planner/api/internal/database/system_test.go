package database_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	db "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/schedule"

	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	apidb "github.com/vrooli/api-core/database"

	localdb "nutrition-planner/internal/database"
	"nutrition-planner/internal/modules"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	starterDomain "nutrition-planner/internal/starter"
	"nutrition-planner/internal/workspace"
)

// TestSystemSchema_IsEmpty is a deliberate tripwire. The system file
// ships empty by intent — if a future agent adds a CREATE TABLE here
// instead of creating a domain package, this test fails and forces a
// "yes, this is a genuinely cross-cutting concern" decision. Update the
// test (or the comment) when the first real entry lands.
//
// Lives here (not under a per-domain test) because the system home is
// owned by this package; the tripwire belongs with its subject.
func TestSystemSchema_IsEmpty(t *testing.T) {
	got := strings.TrimSpace(stripComments(localdb.SystemSchema()))
	if got != "" {
		t.Fatalf("system.sql is meant to be empty by default; got:\n%s\n\n"+
			"If this is an intentional cross-cutting addition, update this test.",
			got)
	}
}

// TestEnsureSchemas_AppliesSystem proves the canonical bootstrap path
// works against a real sqlite handle with the system provider only.
// Per-domain providers (notes, etc.) own their own apply-and-query
// coverage in their own *_test.go files (see internal/notes/sqlite_test.go).
//
// This test deliberately does NOT import any per-domain package. Domain
// deletion must leave this package's tests passing — coupling to notes
// here would break the deletability invariant Pass-3 establishes.
func TestEnsureSchemas_AppliesSystem(t *testing.T) {
	d := db.NewSQLite(t)
	ctx := context.Background()
	require.NoError(t, apidb.EnsureSchemas(ctx, d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
	))
	// Idempotency: a second apply against the same handle must succeed.
	require.NoError(t, apidb.EnsureSchemas(ctx, d,
		apidb.SchemaProviderFunc(localdb.SystemSchema),
	))
}

// stripComments removes SQL line comments so the empty-by-default check
// passes when the file contains only header documentation.
func stripComments(s string) string {
	var b strings.Builder
	for _, line := range strings.Split(s, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "--") {
			continue
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

// [REQ:SYS-005]
func TestInitializeDatabaseUpgradesPopulatedPredecessorAndReopensIdempotently(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "predecessor.sqlite")
	open := func() *sql.DB {
		db, err := sql.Open("sqlite", path)
		require.NoError(t, err)
		db.SetMaxOpenConns(1)
		return db
	}
	db := open()
	_, err := db.Exec(`
CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT NOT NULL, owner_subject TEXT NOT NULL, revision INTEGER NOT NULL DEFAULT 1, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE workspace_idempotency (owner_subject TEXT NOT NULL, idempotency_key TEXT NOT NULL, request_hash TEXT NOT NULL, workspace_id TEXT NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY(owner_subject,idempotency_key));
CREATE TABLE recipes (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, current_revision INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE recipe_revisions (recipe_id TEXT NOT NULL, revision INTEGER NOT NULL, workspace_id TEXT NOT NULL, name TEXT NOT NULL, notes TEXT NOT NULL DEFAULT '', source_url TEXT NOT NULL DEFAULT '', source_type TEXT NOT NULL DEFAULT '', original_text TEXT NOT NULL DEFAULT '', status TEXT NOT NULL, methods_json TEXT NOT NULL DEFAULT '[]', groups_json TEXT NOT NULL DEFAULT '[]', required_appliances_json TEXT NOT NULL DEFAULT '[]', allergen_evidence_json TEXT NOT NULL DEFAULT '{}', canonical_yield TEXT NOT NULL DEFAULT '', serving_unit TEXT NOT NULL DEFAULT 'serving', ingredients_json TEXT NOT NULL DEFAULT '[]', created_at TEXT NOT NULL, PRIMARY KEY(recipe_id,revision));
CREATE TABLE plans (workspace_id TEXT PRIMARY KEY, revision INTEGER NOT NULL, plan_json TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE shopping_checks (workspace_id TEXT NOT NULL, line_key TEXT NOT NULL, checked INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL, PRIMARY KEY(workspace_id,line_key));
CREATE TABLE inventory_batches (workspace_id TEXT NOT NULL, batch_id TEXT NOT NULL, recipe_id TEXT NOT NULL DEFAULT '', recipe_revision INTEGER NOT NULL DEFAULT 0, yield_amount TEXT NOT NULL, available_amount TEXT NOT NULL, unit TEXT NOT NULL, PRIMARY KEY(workspace_id,batch_id));
CREATE TABLE inventory_events (workspace_id TEXT NOT NULL, event_id TEXT NOT NULL, kind TEXT NOT NULL, item_id TEXT NOT NULL DEFAULT '', batch_id TEXT NOT NULL DEFAULT '', amount TEXT NOT NULL, unit TEXT NOT NULL, recipe_id TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, PRIMARY KEY(workspace_id,event_id));
CREATE TABLE supplement_schedules (id TEXT PRIMARY KEY, workspace_id TEXT NOT NULL, current_revision INTEGER NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE supplement_schedule_revisions (schedule_id TEXT NOT NULL, revision INTEGER NOT NULL, workspace_id TEXT NOT NULL, product_revision_id TEXT NOT NULL, dose TEXT NOT NULL, dose_unit TEXT NOT NULL, weekdays_json TEXT NOT NULL, start_date TEXT NOT NULL, end_date TEXT NOT NULL DEFAULT '', paused INTEGER NOT NULL, confirmed INTEGER NOT NULL, created_at TEXT NOT NULL, PRIMARY KEY(schedule_id,revision));
CREATE TABLE profiles (workspace_id TEXT PRIMARY KEY, revision INTEGER NOT NULL, preset TEXT NOT NULL, preset_version INTEGER NOT NULL, active_rules_json TEXT NOT NULL, excluded_groups_json TEXT NOT NULL, allergies_json TEXT NOT NULL, appliances_json TEXT NOT NULL, cost_weight TEXT NOT NULL, effort_weight TEXT NOT NULL, variety_weight TEXT NOT NULL, draft_json TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO workspaces VALUES ('w1','Home','subject-1',3,'2026-10-01T00:00:00Z','2026-10-02T00:00:00Z');
INSERT INTO workspaces VALUES ('nooch-demo','Nooch demo','demo-subject',1,'2026-10-01T00:00:00Z','2026-10-01T00:00:00Z');
INSERT INTO recipes VALUES ('r1','w1',2,'2026-10-01T00:00:00Z','2026-10-02T00:00:00Z');
INSERT INTO recipe_revisions(recipe_id,revision,workspace_id,name,status,created_at) VALUES ('r1',1,'w1','Soup old','active','2026-10-01T00:00:00Z'),('r1',2,'w1','Soup current','active','2026-10-02T00:00:00Z');
INSERT INTO recipes VALUES ('nooch-starter-w1-cinnamon-pear-oats','w1',1,'2026-10-01T00:00:00Z','2026-10-01T00:00:00Z');
INSERT INTO recipe_revisions(recipe_id,revision,workspace_id,name,source_type,status,created_at) VALUES ('nooch-starter-w1-cinnamon-pear-oats',1,'w1','My cinnamon oats','starter','active','2026-10-01T00:00:00Z');
INSERT INTO shopping_checks VALUES ('w1','ingredient:rice',1,'checked-at');
INSERT INTO inventory_batches VALUES ('w1','batch-1','r1',1,'unknown','unknown','serving');
INSERT INTO inventory_events VALUES ('w1','event-1','purchase','rice','','2.5','kg','','2026-10-01T00:00:00Z');
INSERT INTO supplement_schedules VALUES ('old-schedule','w1',1,'2026-10-01T00:00:00Z','2026-10-01T00:00:00Z');
INSERT INTO supplement_schedule_revisions VALUES ('old-schedule',1,'w1','catalog:old-label:1','0.5','serving','[1,3,5]','2026-10-01','',0,1,'2026-10-01T00:00:00Z');
INSERT INTO profiles VALUES ('w1',4,'everything',1,'[]','[]','[]','["oven"]','0.34','0.33','0.33','{"saved":true}','profile-updated');
`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO workspace_idempotency(owner_subject,idempotency_key,request_hash,workspace_id,created_at)
		VALUES('subject-1','bootstrap','same-request','w1','2026-10-01T00:00:00Z')`)
	require.NoError(t, err)
	legacyPlan := `{"occurrences":[{"date":"2026-10-03","slotName":"dinner","mode":"fixed","quantity":"unknown","recipeId":"r1","recipeRevision":1,"recipeName":"Soup old","reason":"historical","locked":true}],"unresolved":[{"date":"2026-10-04","code":"missing_amount","message":"amount remains unknown"}],"inputReferences":["recipe:r1:1","recipe:r1:2","catalog:future:value"],"runId":"legacy-run","seed":41}`
	_, err = db.Exec(`INSERT INTO plans VALUES(?,?,?,?)`, "w1", 7, legacyPlan, "legacy-updated")
	require.NoError(t, err)
	require.NoError(t, modules.InitializeDatabase(ctx, db))
	require.NoError(t, modules.InitializeDatabase(ctx, db))
	require.NoError(t, starterDomain.EnsureDefault(ctx, db, schedule.System()))
	require.NoError(t, db.Close())

	db = open()
	defer db.Close()
	var schemaVersion int64
	require.NoError(t, db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&schemaVersion))
	require.EqualValues(t, modules.NativeSchemaVersion, schemaVersion)
	workspaces := workspace.NewSQLiteRepository(db, schedule.System())
	gotWorkspace, err := workspaces.Get(ctx, "w1", workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Equal(t, workspace.LocalOwnerSubject, gotWorkspace.OwnerSubject)
	var demoOwner string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT owner_subject FROM workspaces WHERE id='nooch-demo'`).Scan(&demoOwner))
	require.Equal(t, "demo-subject", demoOwner, "demo ownership stays separate during local owner migration")
	local, err := workspace.NewLocalService(ctx, workspaces)
	require.NoError(t, err)
	visible, err := local.List(ctx, workspace.LocalOwnerSubject)
	require.NoError(t, err)
	require.Len(t, visible, 1)
	require.Equal(t, "w1", visible[0].ID)
	_, err = workspaces.Get(ctx, "nooch-daily", workspace.LocalOwnerSubject)
	require.Error(t, err, "startup must not create a fresh empty dataset when predecessor data exists")
	var migratedIdempotencyOwner string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT owner_subject FROM workspace_idempotency WHERE idempotency_key='bootstrap'`).Scan(&migratedIdempotencyOwner))
	require.Equal(t, workspace.LocalOwnerSubject, migratedIdempotencyOwner)
	recipes := recipe.NewSQLiteRepository(db, schedule.System())
	oldRecipe, err := recipes.GetRevision(ctx, "r1", "w1", 1)
	require.NoError(t, err)
	require.Equal(t, "Soup old", oldRecipe.Name)
	require.Empty(t, oldRecipe.MealSlots)
	starter, err := recipes.GetRevision(ctx, "nooch-starter-w1-cinnamon-pear-oats", "w1", 1)
	require.NoError(t, err)
	require.Equal(t, "My cinnamon oats", starter.Name)
	require.Equal(t, []string{"breakfast"}, starter.MealSlots)
	var revisionCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM recipe_revisions WHERE recipe_id='r1'`).Scan(&revisionCount))
	require.Equal(t, 2, revisionCount)
	var supplementPin, supplementDose, supplementTimes string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT product_revision_id,dose,local_times_json FROM supplement_schedule_revisions WHERE schedule_id='old-schedule' AND revision=1`).Scan(&supplementPin, &supplementDose, &supplementTimes))
	require.Equal(t, "catalog:old-label:1", supplementPin)
	require.Equal(t, "0.5", supplementDose)
	require.Equal(t, "[]", supplementTimes)
	var checked int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT checked FROM shopping_checks WHERE workspace_id='w1' AND line_key='ingredient:rice'`).Scan(&checked))
	require.Equal(t, 1, checked)
	var available string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT available_amount FROM inventory_batches WHERE workspace_id='w1' AND batch_id='batch-1'`).Scan(&available))
	require.Equal(t, "unknown", available)
	var amount, mode, expression, storage, bestBefore, lot string
	var useSoon int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT amount,amount_mode,expression,storage,best_before_date,use_soon,lot_id FROM inventory_events WHERE workspace_id='w1' AND event_id='event-1'`).Scan(&amount, &mode, &expression, &storage, &bestBefore, &useSoon, &lot))
	require.Equal(t, "2.5", amount)
	require.Equal(t, "exact", mode)
	require.Empty(t, expression)
	require.Empty(t, storage)
	require.Empty(t, bestBefore)
	require.Zero(t, useSoon)
	require.Empty(t, lot)
	var profileRevision int64
	var appliances, cookware, tools, devices, profileDraft, temporaryPriorities string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT revision,appliances_json,cookware_json,tools_json,kitchen_devices_json,draft_json,temporary_priorities_json FROM profiles WHERE workspace_id='w1'`).Scan(&profileRevision, &appliances, &cookware, &tools, &devices, &profileDraft, &temporaryPriorities))
	require.EqualValues(t, 4, profileRevision)
	require.Equal(t, `["oven"]`, appliances)
	require.Equal(t, "null", cookware)
	require.Equal(t, "null", tools)
	require.Equal(t, "null", devices)
	require.Equal(t, "null", temporaryPriorities)
	require.Equal(t, `{"saved":true}`, profileDraft)
	var archived string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT plan_json FROM plans WHERE workspace_id='w1'`).Scan(&archived))
	require.Equal(t, legacyPlan, archived)
	repo := planning.NewSQLiteRepository(db, schedule.System())
	revision, raw, err := repo.Get(ctx, "w1")
	require.NoError(t, err)
	require.EqualValues(t, 7, revision)
	var migrated planning.Draft
	require.NoError(t, json.Unmarshal([]byte(raw), &migrated))
	require.Equal(t, "unknown", migrated.Occurrences[0].Quantity)
	require.EqualValues(t, 1, migrated.Occurrences[0].RecipeRevision)
	require.Equal(t, "catalog:future:value", migrated.InputReferences[2])
	require.Equal(t, "missing_amount", migrated.Unresolved[0].Code)
	var migrationCount int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM plan_migrations WHERE name='legacy-plan-json-to-occurrences-v1'`).Scan(&migrationCount))
	require.Equal(t, 1, migrationCount)
}

func TestInitializeDatabaseRejectsAmbiguousLegacyIdempotencyWithoutReassigningOwners(t *testing.T) {
	db := db.NewSQLite(t)
	ctx := context.Background()
	_, err := db.Exec(workspace.Schema())
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO workspaces(id,name,owner_subject,revision,created_at,updated_at) VALUES
		('legacy-a','A','principal-a',1,'2026-10-01','2026-10-01'),
		('legacy-b','B','principal-b',1,'2026-10-02','2026-10-02'),
		('nooch-demo','Demo','principal-demo',1,'2026-10-03','2026-10-03');
		INSERT INTO workspace_idempotency(owner_subject,idempotency_key,request_hash,workspace_id,created_at) VALUES
		('principal-a','shared-key','hash-a','legacy-a','2026-10-01'),
		('principal-b','shared-key','hash-b','legacy-b','2026-10-02');`)
	require.NoError(t, err)

	err = modules.InitializeDatabase(ctx, db)
	require.ErrorContains(t, err, `idempotency key "shared-key"`)
	require.ErrorContains(t, err, "resolve the duplicate workspace_idempotency entries")
	for _, item := range []struct{ id, owner string }{
		{"legacy-a", "principal-a"}, {"legacy-b", "principal-b"}, {"nooch-demo", "principal-demo"},
	} {
		var got string
		require.NoError(t, db.QueryRow(`SELECT owner_subject FROM workspaces WHERE id=?`, item.id).Scan(&got))
		require.Equal(t, item.owner, got)
	}
	var idempotencyRows int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM workspace_idempotency WHERE owner_subject IN ('principal-a','principal-b')`).Scan(&idempotencyRows))
	require.Equal(t, 2, idempotencyRows)
	var receipts int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM workspace_migrations WHERE name='non-demo-workspaces-to-local-owner-v1'`).Scan(&receipts))
	require.Zero(t, receipts)
	var version int64
	require.NoError(t, db.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Zero(t, version)
}

func TestInitializeDatabaseMalformedLegacyPlanLeavesMigrationStateRetryable(t *testing.T) {
	db := db.NewSQLite(t)
	_, err := db.Exec(`CREATE TABLE plans(workspace_id TEXT PRIMARY KEY, revision INTEGER NOT NULL, plan_json TEXT NOT NULL, updated_at TEXT NOT NULL);
INSERT INTO plans VALUES ('a',1,'{"runId":"good","occurrences":[{"date":"2026-10-03","recipeId":"r1"}]}','now'),('z',1,'not-json','now');`)
	require.NoError(t, err)
	err = modules.InitializeDatabase(context.Background(), db)
	require.Error(t, err)
	var version int64
	require.NoError(t, db.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.Zero(t, version)
	for _, table := range []string{"plan_state", "plan_occurrences", "plan_migrations"} {
		var count int
		require.NoError(t, db.QueryRow(`SELECT count(*) FROM `+table).Scan(&count))
		require.Zero(t, count, table)
	}
	var sources int
	require.NoError(t, db.QueryRow(`SELECT count(*) FROM plans`).Scan(&sources))
	require.Equal(t, 2, sources)
	_, err = db.Exec(`UPDATE plans SET plan_json='{"runId":"fixed","occurrences":[]}' WHERE workspace_id='z'`)
	require.NoError(t, err)
	require.NoError(t, modules.InitializeDatabase(context.Background(), db))
	require.NoError(t, db.QueryRow(`PRAGMA user_version`).Scan(&version))
	require.EqualValues(t, modules.NativeSchemaVersion, version)
}
