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
	"treasury/internal/module"

	agentspendH "treasury/handlers/agentspend"
	bookH "treasury/handlers/book"
	budgetH "treasury/handlers/budget"
	capsH "treasury/handlers/capabilities"
	computeH "treasury/handlers/compute"
	evidenceH "treasury/handlers/evidence"
	fundingH "treasury/handlers/funding"
	instrumentH "treasury/handlers/instrument"
	ledgeradminH "treasury/handlers/ledgeradmin"
	mandateH "treasury/handlers/mandate"
	treasuryadminH "treasury/handlers/treasuryadmin"
	walletH "treasury/handlers/wallet"
	x402gateH "treasury/handlers/x402gate"
	x402receiptH "treasury/handlers/x402receipt"
	x402resourceH "treasury/handlers/x402resource"

	apidb "github.com/vrooli/api-core/database"
	authorizationv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/authorization"
	bookv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/book"
	budgetv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/budget"
	fundingv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/funding"
	instrumentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/instrument"
	ledgerv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/ledger"
	mandatev1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/mandate"
	walletv1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/wallet"
	"google.golang.org/protobuf/reflect/protoreflect"

	healthH "treasury/handlers/health"
	localdb "treasury/internal/database"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, agentspendH.Endpoints...)
	out = append(out, computeH.Endpoints...)
	out = append(out, budgetH.Endpoints...)
	out = append(out, bookH.Endpoints...)
	out = append(out, fundingH.Endpoints...)
	out = append(out, fundingH.AgentEndpoints...)
	out = append(out, instrumentH.Endpoints...)
	out = append(out, ledgeradminH.Endpoints...)
	out = append(out, mandateH.Endpoints...)
	out = append(out, walletH.Endpoints...)
	out = append(out, treasuryadminH.Endpoints...)
	out = append(out, x402gateH.Endpoints...)
	out = append(out, x402resourceH.Endpoints...)
	out = append(out, x402receiptH.Endpoints...)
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
		{Module: "agentspend", File: authorizationv1.File_treasury_v1_authorization_authorization_proto},
		{Module: "budget", File: budgetv1.File_treasury_v1_budget_budget_proto},
		{Module: "book", File: bookv1.File_treasury_v1_book_book_proto},
		{Module: "fundingadmin", File: fundingv1.File_treasury_v1_funding_wallet_ops_proto},
		{Module: "instrument", File: instrumentv1.File_treasury_v1_instrument_instrument_proto},
		{Module: "mandate", File: mandatev1.File_treasury_v1_mandate_mandate_proto},
		{Module: "wallet", File: walletv1.File_treasury_v1_wallet_wallet_proto},
		{Module: "ledgeradmin", File: ledgerv1.File_treasury_v1_ledger_ledger_proto},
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
		apidb.SchemaProviderFunc(bookH.Schema),
		apidb.SchemaProviderFunc(instrumentH.Schema),
		apidb.SchemaProviderFunc(budgetH.Schema),
		apidb.SchemaProviderFunc(mandateH.Schema),
		apidb.SchemaProviderFunc(walletH.Schema),
		apidb.SchemaProviderFunc(agentspendH.Schema),
		apidb.SchemaProviderFunc(treasuryadminH.Schema),
		apidb.SchemaProviderFunc(x402gateH.Schema),
		apidb.SchemaProviderFunc(evidenceH.Schema),
		apidb.SchemaProviderFunc(computeH.Schema),
	}
}
