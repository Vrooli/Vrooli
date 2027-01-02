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
// Register endpoints, schemas and file descriptors here. Runtime
// constructors belong in the server.New call in main.go.
package modules

import (
	"tech-tree-designer/internal/module"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	assessmentV1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/assessment"
	atlasV1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/atlas"
	graphV1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/graph"
	ontologyV1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/ontology"
	planningV1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/planning"
	reviewV1 "github.com/vrooli/vrooli/packages/proto/gen/go/tech-tree-designer/v1/review"

	assessmentH "tech-tree-designer/handlers/assessment"
	atlasH "tech-tree-designer/handlers/atlas"
	graphH "tech-tree-designer/handlers/graph"
	healthH "tech-tree-designer/handlers/health"
	ontologyH "tech-tree-designer/handlers/ontology"
	planningH "tech-tree-designer/handlers/planning"
	reviewH "tech-tree-designer/handlers/review"
	localdb "tech-tree-designer/internal/database"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, assessmentH.Endpoints...)
	out = append(out, atlasH.Endpoints...)
	out = append(out, graphH.Endpoints...)
	out = append(out, ontologyH.Endpoints...)
	out = append(out, planningH.Endpoints...)
	out = append(out, reviewH.Endpoints...)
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
		{Module: "assessment", File: assessmentV1.File_tech_tree_designer_v1_assessment_assessment_proto},
		{Module: "atlas", File: atlasV1.File_tech_tree_designer_v1_atlas_atlas_proto},
		{Module: "graph", File: graphV1.File_tech_tree_designer_v1_graph_graph_proto},
		{Module: "ontology", File: ontologyV1.File_tech_tree_designer_v1_ontology_ontology_proto},
		{Module: "planning", File: planningV1.File_tech_tree_designer_v1_planning_planning_proto},
		{Module: "review", File: reviewV1.File_tech_tree_designer_v1_review_review_proto},
	}
}

// AllSchemas returns every domain's schema provider plus the system
// schema (always first; cross-cutting infrastructure runs before any
// domain table). Consumed by main.go's database.EnsureSchemas call.
//
// Order matters: system → health → notes → … (domains alphabetical).
// Postgres scenarios that put `CREATE EXTENSION ...` in system.sql rely
// on system running before any domain that references the extension.
func AllSchemas() []apidb.SchemaProvider {
	return []apidb.SchemaProvider{
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(healthH.Schema),
		apidb.SchemaProviderFunc(atlasH.Schema),
		apidb.SchemaProviderFunc(graphH.Schema),
		apidb.SchemaProviderFunc(ontologyH.Schema),
		apidb.SchemaProviderFunc(planningH.Schema),
		apidb.SchemaProviderFunc(reviewH.Schema),
	}
}
