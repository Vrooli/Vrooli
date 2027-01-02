// Package modules lists what is fixed about every domain: the calls it serves
// and the tables it owns. The app and api/cmd/gen-endpoints both read it.
// internal/app puts the running parts together.
package modules

import (
	"compute-manager/internal/module"

	accountsH "compute-manager/handlers/accounts"
	activityH "compute-manager/handlers/activity"
	capsH "compute-manager/handlers/capabilities"
	computersH "compute-manager/handlers/computers"
	costsH "compute-manager/handlers/costs"
	instanceH "compute-manager/handlers/instance"
	meterH "compute-manager/handlers/meter"
	rentalH "compute-manager/handlers/rental"
	watchH "compute-manager/handlers/watch"
	"compute-manager/internal/accounts"
	"compute-manager/internal/activity"
	"compute-manager/internal/computers"
	"compute-manager/internal/costs"
	"compute-manager/internal/integration"
	"compute-manager/internal/limit"
	"compute-manager/internal/rates"
	"compute-manager/internal/reconcile"
	"compute-manager/internal/rental"
	"compute-manager/internal/watch"

	apidb "github.com/vrooli/api-core/database"
	"google.golang.org/protobuf/reflect/protoreflect"

	healthH "compute-manager/handlers/health"
	localdb "compute-manager/internal/database"
	"compute-manager/internal/store"
	accountsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts"
	activityv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/activity"
	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	meterv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/meter"
	rentalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/rental"
	watchv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/watch"
)

// AllEndpoints returns every domain's static endpoint descriptors in a
// stable order (system endpoints first, then domains alphabetically).
// The stable order is what makes the diff-exit-code CI check on
// .vrooli/endpoints.json meaningful.
func AllEndpoints() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0)
	out = append(out, healthH.Endpoints...)
	out = append(out, accountsH.Endpoints...)
	out = append(out, activityH.Endpoints...)
	out = append(out, capsH.Endpoints...)
	out = append(out, computersH.Endpoints...)
	out = append(out, costsH.Endpoints...)
	out = append(out, instanceH.Endpoints...)
	out = append(out, meterH.Endpoints...)
	out = append(out, rentalH.Endpoints...)
	out = append(out, watchH.Endpoints...)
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
// REST-exception-only domains are simply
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
		{Module: "accounts", File: accountsv1.File_compute_manager_v1_accounts_accounts_proto},
		{Module: "activity", File: activityv1.File_compute_manager_v1_activity_activity_proto},
		{Module: "computers", File: computersv1.File_compute_manager_v1_computers_computers_proto},
		{Module: "costs", File: costsv1.File_compute_manager_v1_costs_costs_proto},
		{Module: "instance", File: instancev1.File_compute_manager_v1_instance_instance_proto},
		{Module: "meter", File: meterv1.File_compute_manager_v1_meter_meter_proto},
		{Module: "rental", File: rentalv1.File_compute_manager_v1_rental_rental_proto},
		{Module: "watch", File: watchv1.File_compute_manager_v1_watch_watch_proto},
	}
}

// AllSchemas returns every domain's schema provider plus the system
// schema (always first; cross-cutting infrastructure runs before any
// domain table).
//
// Order matters: system → health → … (domains alphabetical).
// Postgres scenarios that put `CREATE EXTENSION ...` in system.sql rely
// on system running before any domain that references the extension.
func AllSchemas() []apidb.SchemaProvider {
	return []apidb.SchemaProvider{
		apidb.SchemaProviderFunc(localdb.SystemSchema),
		apidb.SchemaProviderFunc(healthH.Schema),
		apidb.SchemaProviderFunc(store.Schema),
		apidb.SchemaProviderFunc(limit.Schema),
		apidb.SchemaProviderFunc(rental.Schema),
		apidb.SchemaProviderFunc(accounts.Schema),
		apidb.SchemaProviderFunc(activity.Schema),
		apidb.SchemaProviderFunc(computers.Schema),
		apidb.SchemaProviderFunc(reconcile.Schema),
		apidb.SchemaProviderFunc(rates.Schema),
		apidb.SchemaProviderFunc(costs.Schema),
		apidb.SchemaProviderFunc(integration.FilesSchema),
		apidb.SchemaProviderFunc(watch.Schema),
	}
}
