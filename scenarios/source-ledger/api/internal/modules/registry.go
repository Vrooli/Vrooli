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
	"source-ledger/internal/access"
	"source-ledger/internal/classification"
	"source-ledger/internal/facets"
	"source-ledger/internal/forest"
	"source-ledger/internal/journal"
	"source-ledger/internal/module"
	"source-ledger/internal/publications"
	"source-ledger/internal/recall"
	vectorstore "source-ledger/internal/vector"

	capsH "source-ledger/handlers/capabilities"
	facetsH "source-ledger/handlers/facets"
	filesH "source-ledger/handlers/files"
	forestH "source-ledger/handlers/forest"
	journalH "source-ledger/handlers/journal"
	publicationsH "source-ledger/handlers/publications"
	recallH "source-ledger/handlers/recall"
	rulesH "source-ledger/handlers/rules"
	scopesH "source-ledger/handlers/scopes"
	vectorH "source-ledger/handlers/vectorgenerations"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	healthH "source-ledger/handlers/health"
	localdb "source-ledger/internal/database"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, facetsH.Endpoints...)
	out = append(out, filesH.Endpoints...)
	out = append(out, forestH.Endpoints...)
	out = append(out, recallH.Endpoints...)
	out = append(out, journalH.Endpoints...)
	out = append(out, publicationsH.Endpoints...)
	out = append(out, rulesH.Endpoints...)
	out = append(out, scopesH.Endpoints...)
	out = append(out, vectorH.Endpoints...)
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
		{Module: "facets", File: facetsH.ProtoFile},
		{Module: "files", File: filesH.ProtoFile},
		{Module: "forest", File: forestH.ProtoFile},
		{Module: "recall", File: recallH.ProtoFile},
		{Module: "journal", File: journalH.ProtoFile},
		{Module: "publications", File: publicationsH.ProtoFile},
		{Module: "rules", File: rulesH.ProtoFile},
		{Module: "scopes", File: scopesH.ProtoFile},
		{Module: "vector-generations", File: vectorH.ProtoFile},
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
		apidb.SchemaProviderFunc(journal.Schema),
		apidb.SchemaProviderFunc(access.Schema),
		apidb.SchemaProviderFunc(classification.Schema),
		apidb.SchemaProviderFunc(facets.Schema),
		apidb.SchemaProviderFunc(forest.Schema),
		apidb.SchemaProviderFunc(publications.Schema),
		apidb.SchemaProviderFunc(recall.Schema),
		apidb.SchemaProviderFunc(vectorstore.Schema),
	}
}
