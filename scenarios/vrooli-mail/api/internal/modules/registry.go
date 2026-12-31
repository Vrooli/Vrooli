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
	"vrooli-mail/internal/module"

	accountsH "vrooli-mail/handlers/accounts"
	capsH "vrooli-mail/handlers/capabilities"
	draftsH "vrooli-mail/handlers/drafts"
	messagesH "vrooli-mail/handlers/messages"
	phoneH "vrooli-mail/handlers/phone"
	proposalsH "vrooli-mail/handlers/proposals"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	healthH "vrooli-mail/handlers/health"
	notesH "vrooli-mail/handlers/notes" // EXAMPLE-DOMAIN:notes
	"vrooli-mail/internal/accounts"
	"vrooli-mail/internal/communication"
	localdb "vrooli-mail/internal/database"
	"vrooli-mail/internal/drafts"
	"vrooli-mail/internal/mailbox"
	"vrooli-mail/internal/phone"
	"vrooli-mail/internal/settings"

	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/accounts"
	draftsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/drafts"
	messagesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/messages"
	notesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/notes" // EXAMPLE-DOMAIN:notes
	phonev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/phone"
	proposalsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-mail/v1/proposals"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, accountsH.Endpoints...)
	out = append(out, draftsH.Endpoints...)
	out = append(out, messagesH.Endpoints...)
	out = append(out, phoneH.Endpoints...)
	out = append(out, proposalsH.Endpoints...)
	out = append(out, notesH.Endpoints...) // EXAMPLE-DOMAIN:notes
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
		{Module: "accounts", File: accountsv1.File_vrooli_mail_v1_accounts_accounts_proto},
		{Module: "drafts", File: draftsv1.File_vrooli_mail_v1_drafts_drafts_proto},
		{Module: "messages", File: messagesv1.File_vrooli_mail_v1_messages_messages_proto},
		{Module: "phone", File: phonev1.File_vrooli_mail_v1_phone_phone_proto},
		{Module: "proposals", File: proposalsv1.File_vrooli_mail_v1_proposals_proposals_proto},
		{Module: "notes", File: notesv1.File_vrooli_mail_v1_notes_notes_proto}, // EXAMPLE-DOMAIN:notes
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
		apidb.SchemaProviderFunc(accounts.Schema),
		apidb.SchemaProviderFunc(communication.Schema),
		apidb.SchemaProviderFunc(drafts.Schema),
		apidb.SchemaProviderFunc(mailbox.Schema),
		apidb.SchemaProviderFunc(phone.Schema),
		apidb.SchemaProviderFunc(settings.Schema),
		apidb.SchemaProviderFunc(notesH.Schema), // EXAMPLE-DOMAIN:notes
	}
}
