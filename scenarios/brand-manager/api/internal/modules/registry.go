// Package modules is the single registration point for the scenario's
// API modules' static metadata. Both api/main.go and
// api/cmd/gen-endpoints/main.go import this package to enumerate
// domains uniformly.
//
// The runtime Module(...) constructors stay inline in main.go's
// server.New(...) call — they need live deps (db handle, clock, logger)
// and abstracting them is needless ceremony. This package only handles
// the static side. Register handler endpoints and proto files here and
// storage providers in the schema subpackage shared with archive restore.
package modules

import (
	"brand-manager/internal/module"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	applyH "brand-manager/handlers/apply"
	assetsH "brand-manager/handlers/assets"
	assignmentsH "brand-manager/handlers/assignments"
	brandsH "brand-manager/handlers/brands"
	candidatesH "brand-manager/handlers/candidates"
	designH "brand-manager/handlers/design"
	discoveryH "brand-manager/handlers/discovery"
	generationH "brand-manager/handlers/generation"
	healthH "brand-manager/handlers/health"
	stylesH "brand-manager/handlers/styles"
	"brand-manager/internal/modules/schema"

	applyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/apply"
	assetsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assets"
	assignmentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/assignments"
	brandsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/brands"
	candidatesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/candidates"
	designv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/design"
	discoveryv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/discovery"
	generationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/generation"
	stylesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/brand-manager/v1/styles"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, applyH.Endpoints...)
	out = append(out, assetsH.Endpoints...)
	out = append(out, assignmentsH.Endpoints...)
	out = append(out, brandsH.Endpoints...)
	out = append(out, candidatesH.Endpoints...)
	out = append(out, designH.Endpoints...)
	out = append(out, discoveryH.Endpoints...)
	out = append(out, generationH.Endpoints...)
	out = append(out, stylesH.Endpoints...)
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
		{Module: "apply", File: applyv1.File_brand_manager_v1_apply_apply_proto},
		{Module: "assets", File: assetsv1.File_brand_manager_v1_assets_assets_proto},
		{Module: "assignments", File: assignmentsv1.File_brand_manager_v1_assignments_assignments_proto},
		{Module: "brands", File: brandsv1.File_brand_manager_v1_brands_brands_proto},
		{Module: "candidates", File: candidatesv1.File_brand_manager_v1_candidates_candidates_proto},
		{Module: "design", File: designv1.File_brand_manager_v1_design_design_proto},
		{Module: "discovery", File: discoveryv1.File_brand_manager_v1_discovery_discovery_proto},
		{Module: "generation", File: generationv1.File_brand_manager_v1_generation_generation_proto},
		{Module: "styles", File: stylesv1.File_brand_manager_v1_styles_styles_proto},
	}
}

// AllSchemas returns the same library schema used to rehearse a restore.
// Health owns no tables.
func AllSchemas() []apidb.SchemaProvider { return schema.Library() }
