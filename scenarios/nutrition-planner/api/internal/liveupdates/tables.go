// Package liveupdates owns the Nutrition Planner side of the shared
// api-core/livechange contract: which committed tables represent domain state
// and how installation is attached to a real SQLite workspace pool.
package liveupdates

import (
	"context"
	"database/sql"

	"github.com/vrooli/api-core/livechange"
)

// includedTables is the domain write surface visible to connected clients.
// Every table that carries user-visible workspace state belongs here. The
// coverage test in tables_test.go fails when a schema table is neither
// included nor explicitly classified as bookkeeping in excludedTables.
var includedTables = []string{
	"artwork_job_prompt_configs",
	"artwork_jobs",
	"artwork_permission",
	"catalog_concepts",
	"catalog_revisions",
	"cooking_session_events",
	"cooking_sessions",
	"fast_schedule_revisions",
	"fast_schedules",
	"inventory_batch_preparations",
	"inventory_batches",
	"inventory_events",
	"inventory_preparation_costs",
	"inventory_prepared_intakes",
	"inventory_receipt_proposals",
	"jobs",
	"meal_capture_imports",
	"meal_discovery_settings",
	"meal_feedback",
	"meal_preference_settings",
	"meal_preference_signals",
	"meal_reminder_preferences",
	"meal_slot_pair_settings",
	"meal_slot_settings",
	"meal_timing_settings",
	"nutrition_activities",
	"nutrition_intake_events",
	"nutrition_meal_intakes",
	"nutrition_targets",
	"plan_leftover_links",
	"plan_occurrences",
	"plan_prior_demand",
	"plan_slot_revisions",
	"plan_state",
	"plan_swap_undo",
	"planner_time_requests",
	"portability_recipe_import_operations",
	"portability_restore_checkpoints",
	"portability_restore_operations",
	"price_observations",
	"profiles",
	"recipe_archives",
	"recipe_collection_metadata",
	"recipe_revisions",
	"recipes",
	"recurring_plan_drafts",
	"recurring_plan_settings",
	"routine_template_revisions",
	"routine_templates",
	"shopping_aisle_orders",
	"shopping_checks",
	"shopping_have_this",
	"shopping_line_aisles",
	"shopping_manual_items",
	"shopping_pickup_need_snapshots",
	"shopping_pickups",
	"shopping_purchase_line_details",
	"shopping_purchase_recoveries",
	"shopping_purchase_review_lines",
	"shopping_purchase_reviews",
	"supplement_intakes",
	"supplement_schedule_revisions",
	"supplement_schedules",
	"workspaces",
}

// excludedTables are write ledgers and access/attempt bookkeeping. Reading a
// workspace can initialize some of them, and background sync/delivery rewrites
// others even when no domain state changed. Treating them as changes would
// wake connected clients for work that has nothing new to show, creating
// feedback loops.
var excludedTables = []string{
	"entitlement_reservations",
	"meal_reminder_delivery",
	"meal_reminder_receipts",
	"plan_apply_receipts",
	"plan_migrations",
	"planner_link_state",
	"recipe_idempotency",
	"recurring_plan_attempts",
	"workspace_entitlements",
	"workspace_idempotency",
	"workspace_migrations",
}

// IncludedTables returns a copy of the tracked domain tables.
func IncludedTables() []string {
	return append([]string(nil), includedTables...)
}

// ExcludedTables returns a copy of the bookkeeping tables deliberately kept
// outside the live change surface.
func ExcludedTables() []string {
	return append([]string(nil), excludedTables...)
}

// Install attaches the shared livechange triggers to one real SQLite
// workspace pool. Callers run it after migrations on every pool that can
// write the workspace.
func Install(ctx context.Context, pool *sql.DB) error {
	return livechange.InstallSQLite(ctx, pool, IncludedTables())
}
