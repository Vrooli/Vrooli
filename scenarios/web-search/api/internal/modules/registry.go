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
	"web-search/internal/module"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	findingsH "web-search/handlers/findings"
	healthH "web-search/handlers/health"
	livesearchH "web-search/handlers/livesearch"
	researchH "web-search/handlers/research"
	scholarlyH "web-search/handlers/scholarly"
	"web-search/internal/capture"
	localdb "web-search/internal/database"
	"web-search/internal/evaluation"
	"web-search/internal/evidence"

	findingsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/findings"
	livesearchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/livesearch"
	researchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/research"
	scholarlyv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-search/v1/scholarly"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, findingsH.Endpoints...)
	out = append(out, livesearchH.Endpoints...)
	out = append(out, researchH.Endpoints...)
	out = append(out, scholarlyH.Endpoints...)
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
		{Module: "findings", File: findingsv1.File_web_search_v1_findings_findings_proto},
		{Module: "livesearch", File: livesearchv1.File_web_search_v1_livesearch_livesearch_proto},
		{Module: "research", File: researchv1.File_web_search_v1_research_research_proto},
		{Module: "scholarly", File: scholarlyv1.File_web_search_v1_scholarly_scholarly_proto},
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
		apidb.SchemaProviderFunc(findingsH.Schema),
		apidb.SchemaProviderFunc(evidence.Schema),
		apidb.SchemaProviderFunc(capture.Schema),
		apidb.SchemaProviderFunc(evaluation.Schema),
	}
}
