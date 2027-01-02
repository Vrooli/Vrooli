// Package modules is the single registration point for the scenario's
// API modules' static metadata. Both api/main.go and
// api/cmd/gen-endpoints/main.go import this package to enumerate
// domains uniformly.
//
// The runtime Module(...) constructors stay inline in main.go's
// server.New(...) call — they need live deps (db handle, clock, logger)
// and abstracting them is needless ceremony. This package only handles
// the static side: the Endpoints slice each handler exports for
// codegen, and the Schema() function each handler re-exports for
// EnsureSchemas.
//
// Adding a domain: add two lines below — one in AllEndpoints, one in
// AllSchemas. The runtime constructor lands in main.go's server.New
// call as a third line. Three central lines per new domain, no other
// central registry mutations.
package modules

import (
	"context"
	"database/sql"
	"fmt"

	artworkH "nutrition-planner/handlers/artwork"
	cookingH "nutrition-planner/handlers/cooking"
	costH "nutrition-planner/handlers/cost"
	inventoryH "nutrition-planner/handlers/inventory"
	artworkDomain "nutrition-planner/internal/artwork"
	cookingDomain "nutrition-planner/internal/cooking"
	inventoryDomain "nutrition-planner/internal/inventory"
	"nutrition-planner/internal/module"
	internalPlanning "nutrition-planner/internal/planning"
	"nutrition-planner/internal/starter"
	supplementDomain "nutrition-planner/internal/supplement"
	internalWorkspace "nutrition-planner/internal/workspace"

	capsH "nutrition-planner/handlers/capabilities"
	captureH "nutrition-planner/handlers/capture"
	catalogH "nutrition-planner/handlers/catalog"
	diagnosticsH "nutrition-planner/handlers/diagnostics"
	eligibilityH "nutrition-planner/handlers/eligibility"
	fastingH "nutrition-planner/handlers/fasting"
	jobsH "nutrition-planner/handlers/jobs"
	nutritionH "nutrition-planner/handlers/nutrition"
	planningH "nutrition-planner/handlers/planning"
	portabilityH "nutrition-planner/handlers/portability"
	profileH "nutrition-planner/handlers/profile"
	recipeH "nutrition-planner/handlers/recipe"
	routineH "nutrition-planner/handlers/routine"
	supplementH "nutrition-planner/handlers/supplement"
	timingH "nutrition-planner/handlers/timing"
	workspaceH "nutrition-planner/handlers/workspace"
	entitlementsDomain "nutrition-planner/internal/entitlements"
	"nutrition-planner/internal/liveupdates"

	apidb "github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/livechange"
	"google.golang.org/protobuf/reflect/protoreflect"

	healthH "nutrition-planner/handlers/health"
	localdb "nutrition-planner/internal/database"

	artworkv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/artwork"
	capturev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/capture"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/catalog"
	cookingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cooking"
	costv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/cost"
	eligibilityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/eligibility"
	fastingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/fasting"
	inventoryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/inventory"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/jobs"
	nutritionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/nutrition"
	planningv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/planning"
	portabilityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/portability"
	profilev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/profile"
	recipev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/recipe"
	routinev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/routine"
	supplementv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/supplement"
	timingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/timing"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/nutrition-planner/v1/workspace"
)

// NativeSchemaVersion is the version exposed by SQLite PRAGMA user_version.
// Advance it only when the shared startup schema and data migrations succeed.
const NativeSchemaVersion = 5

// InitializeDatabase is the single native bootstrap path used by API startup
// and populated-predecessor tests. The version receipt is committed only
// after every schema, data migration and declared-column reconciliation succeeds.
func InitializeDatabase(ctx context.Context, db apidb.SQLTxExecutor) error {
	if err := apidb.ApplySchemas(ctx, db, AllSchemas()...); err != nil {
		return fmt.Errorf("apply native schemas: %w", err)
	}
	if err := internalWorkspace.MigrateLegacyOwners(ctx, db); err != nil {
		return fmt.Errorf("migrate legacy workspace owners: %w", err)
	}
	if err := internalPlanning.MigrateLegacyPlans(ctx, db); err != nil {
		return fmt.Errorf("migrate legacy plans: %w", err)
	}
	if err := apidb.ReconcileDeclaredColumns(ctx, db, AllSchemas()...); err != nil {
		return fmt.Errorf("reconcile native schemas: %w", err)
	}
	if err := starter.ReconcileMealSlots(ctx, db); err != nil {
		return fmt.Errorf("reconcile starter recipe slots: %w", err)
	}
	if err := starter.ReconcileNutrientEvidence(ctx, db); err != nil {
		return fmt.Errorf("reconcile starter nutrient evidence: %w", err)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin native schema version update: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", NativeSchemaVersion)); err != nil {
		return fmt.Errorf("record native schema version: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit native schema version: %w", err)
	}
	return installLiveChanges(ctx, db)
}

// installLiveChanges attaches the shared change triggers to the real SQLite
// pool behind a bootstrap handle. RoutedDB pools are unwrapped to their
// primary connection; leased test pools run this same bootstrap through their
// own initializer or an explicit InitializeDatabase call.
func installLiveChanges(ctx context.Context, db apidb.SQLTxExecutor) error {
	var pool *sql.DB
	switch handle := db.(type) {
	case *sql.DB:
		pool = handle
	case interface{ Primary() *sql.DB }:
		pool = handle.Primary()
	default:
		return fmt.Errorf("install live changes: unsupported database handle %T", db)
	}
	if pool == nil {
		return fmt.Errorf("install live changes: database pool is unavailable")
	}
	if err := liveupdates.Install(ctx, pool); err != nil {
		return fmt.Errorf("install live changes: %w", err)
	}
	return nil
}

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, diagnosticsH.Endpoints...)
	out = append(out, artworkH.Endpoints...)
	out = append(out, workspaceH.Endpoints...)
	out = append(out, recipeH.Endpoints...)
	out = append(out, catalogH.Endpoints...)
	out = append(out, captureH.Endpoints...)
	out = append(out, costH.Endpoints...)
	out = append(out, cookingH.Endpoints...)
	out = append(out, inventoryH.Endpoints...)
	out = append(out, nutritionH.Endpoints...)
	out = append(out, supplementH.Endpoints...)
	out = append(out, routineH.Endpoints...)
	out = append(out, portabilityH.Endpoints...)
	out = append(out, profileH.Endpoints...)
	out = append(out, eligibilityH.Endpoints...)
	out = append(out, jobsH.Endpoints...)
	out = append(out, livechange.Endpoints()...)
	out = append(out, planningH.Endpoints...)
	out = append(out, fastingH.Endpoints...)
	out = append(out, timingH.Endpoints...)
	return out
}

// ProtoFileEntry pairs a domain module's name with the proto
// FileDescriptor whose RPCs that module exposes via Connect-RPC. The
// global parity test in registry_test.go walks every entry and asserts
// each rpc method in the FileDescriptor has exactly one matching
// EndpointDescriptor in AllEndpoints().
//
// Adding a Connect-RPC domain: append one line below. The global parity
// test then covers it automatically — there is no per-domain parity
// test to write.
//
// REST-exception-only domains (none in the template today) are simply
// not listed here; the global test never inspects them, and the
// gen-endpoints validateTransport pass enforces their RESTException
// tags at codegen time.
type ProtoFileEntry struct {
	Module string
	File   protoreflect.FileDescriptor
}

// AllProtoFiles returns the proto FileDescriptor backing each
// Connect-mounted domain module, in registration order.
func AllProtoFiles() []ProtoFileEntry {
	return []ProtoFileEntry{
		{Module: "artwork", File: artworkv1.File_nutrition_planner_v1_artwork_artwork_proto},
		{Module: "workspace", File: workspacev1.File_nutrition_planner_v1_workspace_workspace_proto},
		{Module: "recipe", File: recipev1.File_nutrition_planner_v1_recipe_recipe_proto},
		{Module: "catalog", File: catalogv1.File_nutrition_planner_v1_catalog_catalog_proto},
		{Module: "capture", File: capturev1.File_nutrition_planner_v1_capture_capture_proto},
		{Module: "cost", File: costv1.File_nutrition_planner_v1_cost_cost_proto},
		{Module: "cooking", File: cookingv1.File_nutrition_planner_v1_cooking_cooking_proto},
		{Module: "inventory", File: inventoryv1.File_nutrition_planner_v1_inventory_inventory_proto},
		{Module: "nutrition", File: nutritionv1.File_nutrition_planner_v1_nutrition_nutrition_proto},
		{Module: "supplement", File: supplementv1.File_nutrition_planner_v1_supplement_supplement_proto},
		{Module: "routine", File: routinev1.File_nutrition_planner_v1_routine_routine_proto},
		{Module: "portability", File: portabilityv1.File_nutrition_planner_v1_portability_portability_proto},
		{Module: "profile", File: profilev1.File_nutrition_planner_v1_profile_profile_proto},
		{Module: "eligibility", File: eligibilityv1.File_nutrition_planner_v1_eligibility_eligibility_proto},
		{Module: "jobs", File: jobsv1.File_nutrition_planner_v1_jobs_jobs_proto},
		{Module: "planning", File: planningv1.File_nutrition_planner_v1_planning_planning_proto},
		{Module: "fasting", File: fastingv1.File_nutrition_planner_v1_fasting_fasting_proto},
		{Module: "timing", File: timingv1.File_nutrition_planner_v1_timing_timing_proto},
	}
}

// AllSchemas returns every domain's schema provider plus the system
// schema (always first; cross-cutting infrastructure runs before any
// domain table). Consumed by main.go's database.EnsureSchemas call.
//
// Order matters: system → health → … (domains alphabetical).
// Postgres scenarios that put `CREATE EXTENSION ...` in system.sql rely
// on system running before any domain that references the extension.
func AllSchemas() []apidb.SchemaProvider {
	return []apidb.SchemaProvider{
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(healthH.Schema),
		apidb.SchemaProviderFunc(workspaceH.Schema),
		apidb.SchemaProviderFunc(recipeH.Schema),
		apidb.SchemaProviderFunc(artworkDomain.Schema),
		apidb.SchemaProviderFunc(catalogH.Schema),
		apidb.SchemaProviderFunc(captureH.Schema),
		apidb.SchemaProviderFunc(costH.Schema),
		apidb.SchemaProviderFunc(cookingDomain.Schema),
		apidb.SchemaProviderFunc(inventoryDomain.Schema),
		apidb.SchemaProviderFunc(nutritionH.Schema),
		apidb.SchemaProviderFunc(supplementDomain.Schema),
		apidb.SchemaProviderFunc(routineH.Schema),
		apidb.SchemaProviderFunc(profileH.Schema),
		apidb.SchemaProviderFunc(planningH.Schema),
		apidb.SchemaProviderFunc(portabilityH.Schema),
		apidb.SchemaProviderFunc(jobsH.Schema),
		apidb.SchemaProviderFunc(entitlementsDomain.Schema),
		apidb.SchemaProviderFunc(fastingH.Schema),
		apidb.SchemaProviderFunc(timingH.Schema),
	}
}
