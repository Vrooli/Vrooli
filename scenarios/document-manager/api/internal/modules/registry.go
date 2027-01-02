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
	"document-manager/internal/contentaccess"
	"document-manager/internal/module"

	capsH "document-manager/handlers/capabilities"
	contentH "document-manager/handlers/contentaccess"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	corpusH "document-manager/handlers/corpus"
	enrichmentH "document-manager/handlers/enrichment"
	healthH "document-manager/handlers/health"
	intakeH "document-manager/handlers/intake"
	retrievalH "document-manager/handlers/retrieval"
	localdb "document-manager/internal/database"

	contentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/contentaccess"
	corpusv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/corpus"
	enrichmentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/enrichment"
	intakev1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/intake"
	retrievalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/document-manager/v1/retrieval"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, intakeH.Endpoints...)
	out = append(out, contentH.Endpoints...)
	out = append(out, corpusH.Endpoints...)
	out = append(out, enrichmentH.Endpoints...)
	out = append(out, retrievalH.Endpoints...)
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
		{Module: "contentaccess", File: contentv1.File_document_manager_v1_contentaccess_contentaccess_proto},
		{Module: "intake", File: intakev1.File_document_manager_v1_intake_intake_proto},
		{Module: "corpus", File: corpusv1.File_document_manager_v1_corpus_corpus_proto},
		{Module: "enrichment", File: enrichmentv1.File_document_manager_v1_enrichment_enrichment_proto},
		{Module: "retrieval", File: retrievalv1.File_document_manager_v1_retrieval_retrieval_proto},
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
		apidb.SchemaProviderFunc(intakeH.Schema),
		apidb.SchemaProviderFunc(contentaccess.Schema),
		apidb.SchemaProviderFunc(corpusH.Schema),
		apidb.SchemaProviderFunc(enrichmentH.Schema),
		apidb.SchemaProviderFunc(retrievalH.Schema),
	}
}
