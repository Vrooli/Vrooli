package instance

import (
	"github.com/vrooli/api-core/module"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "instance_request", Path: instanceconnect.InstanceServiceRequestInstanceProcedure, Method: "POST", Summary: "Order a local virtual machine or a chosen bid. A person rents through RentalService", Category: "instance"},
	{ID: "instance_managed_acquire", Path: instanceconnect.InstanceServiceAcquireInstanceProcedure, Method: "POST", Summary: "Acquire approved deployment compute without Bridge enrollment", Category: "instance", Request: &module.Schema{Type: "object", Properties: map[string]string{"idempotency_key": "string (required; stable across retry)", "profile_id": "string (an approved profile)", "region": "string (a region the profile allows)", "lifetime_seconds": "int64 (optional; defaults to the profile's own)"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"instance": "Persisted exact Compute Manager instance", "spend_receipt": "Persisted quote and admission receipt bound to the instance"}}},
	{ID: "instance_managed_acquire_receipt", Path: instanceconnect.InstanceServiceGetAcquireReceiptProcedure, Method: "POST", Summary: "Read the persisted deployment acquisition receipt", Category: "instance"},
	{ID: "instance_managed_enroll", Path: instanceconnect.InstanceServiceEnrollInstanceProcedure, Method: "POST", Summary: "Idempotently enroll an acquired instance with Bridge", Category: "instance", Request: &module.Schema{Type: "object", Properties: map[string]string{"idempotency_key": "string (required; stable across retry)", "acquisition_idempotency_key": "string (required)", "instance_id": "string (required; exact persisted Compute Manager instance)"}}, Response: &module.Schema{Type: "object", Properties: map[string]string{"instance": "Persisted exact Compute Manager instance", "receipt": "Persisted Bridge enrollment state and read-back identity"}}},
	{ID: "instance_managed_enrollment_receipt", Path: instanceconnect.InstanceServiceGetEnrollmentReceiptProcedure, Method: "POST", Summary: "Read Bridge enrollment state by stable idempotency key", Category: "instance"},
	{ID: "instance_spend_receipt", Path: instanceconnect.InstanceServiceGetSpendReceiptProcedure, Method: "POST", Summary: "Read persisted spend quote and admission receipt", Category: "instance"},
	{ID: "instance_list", Path: instanceconnect.InstanceServiceListInstancesProcedure, Method: "POST", Summary: "List compute instances", Category: "instance"},
	{ID: "instance_get", Path: instanceconnect.InstanceServiceGetInstanceProcedure, Method: "POST", Summary: "Get a compute instance", Category: "instance"},
	{ID: "instance_destroy", Path: instanceconnect.InstanceServiceDestroyInstanceProcedure, Method: "POST", Summary: "Destroy a compute instance", Category: "instance"},
	{ID: "instance_destroy_receipt", Path: instanceconnect.InstanceServiceGetDestroyReceiptProcedure, Method: "POST", Summary: "Read the exact persisted Compute Manager release receipt", Category: "instance"},
	{ID: "instance_request_renewal", Path: instanceconnect.InstanceServiceRequestRenewalProcedure, Method: "POST", Summary: "Ask for a later end for a deployment, once per key, within the approved cap and the monthly limit", Category: "instance"},
	{ID: "instance_renewal_receipt", Path: instanceconnect.InstanceServiceGetRenewalReceiptProcedure, Method: "POST", Summary: "Read an exact persisted Compute Manager renewal receipt", Category: "instance"},
	{ID: "instance_snapshot", Path: instanceconnect.InstanceServiceSnapshotInstanceProcedure, Method: "POST", Summary: "Snapshot an instance for test recovery", Category: "instance"},
	{ID: "instance_reset", Path: instanceconnect.InstanceServiceResetInstanceProcedure, Method: "POST", Summary: "Reset an instance to a test snapshot", Category: "instance"},
}
