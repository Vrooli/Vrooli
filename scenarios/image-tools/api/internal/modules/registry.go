// Package modules collects endpoint descriptions, protocol descriptors and
// schema providers for the running server and the endpoint generator. Runtime
// constructors stay in main so their dependencies have one explicit owner.
package modules

import (
	"image-tools/internal/access"
	"image-tools/internal/module"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	adaptersH "image-tools/handlers/adapters"
	aiH "image-tools/handlers/ai"
	analysisH "image-tools/handlers/analysis"
	evidenceH "image-tools/handlers/api/evidence"
	libraryH "image-tools/handlers/api/library"
	measuresH "image-tools/handlers/api/measures"
	recipesH "image-tools/handlers/api/recipes"
	straysH "image-tools/handlers/api/strays"
	catalogH "image-tools/handlers/catalog"
	diffH "image-tools/handlers/diff"
	healthH "image-tools/handlers/health"
	jobsH "image-tools/handlers/jobs"
	looksH "image-tools/handlers/looks"
	modelsH "image-tools/handlers/models"
	opsH "image-tools/handlers/ops"
	preparationH "image-tools/handlers/preparation"
	qualityH "image-tools/handlers/quality"
	safetyH "image-tools/handlers/safety"
	selectionH "image-tools/handlers/selection"
	stepsH "image-tools/handlers/steps"
	internalcleanup "image-tools/internal/cleanup"
	localdb "image-tools/internal/database"
	"image-tools/internal/entitlement"
	"image-tools/internal/evidence"
	internallibrary "image-tools/internal/library"
	internalmodelstorage "image-tools/internal/modelstorage"
	internalquarantine "image-tools/internal/quarantine"
	"image-tools/internal/steps"

	adaptersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/adapters"
	aiv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ai"
	analysisv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/analysis"
	catalogv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/catalog"
	diffv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/diff"
	jobsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/jobs"
	looksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/looks"
	modelsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/models"
	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	preparationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/preparation"
	qualityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/quality"
	safetyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/safety"
	selectionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/selection"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, access.Endpoints...)
	out = append(out, adaptersH.Endpoints...)
	out = append(out, catalogH.Endpoints...)
	out = append(out, aiH.Endpoints...)
	out = append(out, analysisH.Endpoints...)
	out = append(out, internalcleanup.Endpoints...)
	out = append(out, diffH.Endpoints...)
	out = append(out, jobsH.Endpoints...)
	out = append(out, libraryH.Endpoints...)
	out = append(out, looksH.Endpoints...)
	out = append(out, modelsH.Endpoints...)
	out = append(out, measuresH.Endpoints...)
	out = append(out, evidenceH.Endpoints...)
	out = append(out, opsH.Endpoints...)
	out = append(out, preparationH.Endpoints...)
	out = append(out, recipesH.Endpoints...)
	out = append(out, qualityH.Endpoints...)
	out = append(out, safetyH.Endpoints...)
	out = append(out, selectionH.Endpoints...)
	out = append(out, stepsH.Endpoints...)
	out = append(out, entitlement.Endpoints...)
	out = append(out, straysH.Endpoints...)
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
// HTTP-only domains are simply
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
		{Module: "adapters", File: adaptersv1.File_image_tools_v1_adapters_adapters_proto},
		{Module: "ai", File: aiv1.File_image_tools_v1_ai_ai_proto},
		{Module: "analysis", File: analysisv1.File_image_tools_v1_analysis_analysis_proto},
		{Module: "catalog", File: catalogv1.File_image_tools_v1_catalog_catalog_proto},
		{Module: "diff", File: diffv1.File_image_tools_v1_diff_diff_proto},
		{Module: "jobs", File: jobsv1.File_image_tools_v1_jobs_jobs_proto},
		{Module: "looks", File: looksv1.File_image_tools_v1_looks_looks_proto},
		{Module: "models", File: modelsv1.File_image_tools_v1_models_models_proto},
		{Module: "ops", File: opsv1.File_image_tools_v1_ops_ops_proto},
		{Module: "preparation", File: preparationv1.File_image_tools_v1_preparation_preparation_proto},
		{Module: "quality", File: qualityv1.File_image_tools_v1_quality_quality_proto},
		{Module: "safety", File: safetyv1.File_image_tools_v1_safety_safety_proto},
		{Module: "selection", File: selectionv1.File_image_tools_v1_selection_selection_proto},
	}
}

// AllSchemas returns every domain's schema provider plus the system
// schema (always first; cross-cutting infrastructure runs before any
// domain table). Consumed by main.go's database.EnsureSchemas call.
//
// Order matters: system → health → jobs → library → models → … (domains alphabetical).
// Postgres scenarios that put `CREATE EXTENSION ...` in system.sql rely
// on system running before any domain that references the extension.
func AllSchemas() []apidb.SchemaProvider {
	return []apidb.SchemaProvider{
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(healthH.Schema),
		apidb.SchemaProviderFunc(access.Schema),
		apidb.SchemaProviderFunc(adaptersH.Schema),
		apidb.SchemaProviderFunc(aiH.Schema),
		apidb.SchemaProviderFunc(analysisH.Schema),
		apidb.SchemaProviderFunc(jobsH.Schema),
		apidb.SchemaProviderFunc(internallibrary.Schema),
		apidb.SchemaProviderFunc(evidence.Schema),
		apidb.SchemaProviderFunc(modelsH.Schema),
		apidb.SchemaProviderFunc(internalmodelstorage.Schema),

		apidb.SchemaProviderFunc(internalquarantine.Schema),
		apidb.SchemaProviderFunc(opsH.Schema),
		apidb.SchemaProviderFunc(preparationH.Schema),
		apidb.SchemaProviderFunc(safetyH.Schema),
		apidb.SchemaProviderFunc(steps.Schema),
	}
}
