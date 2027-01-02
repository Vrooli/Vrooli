package deployment

import (
	"decentralized-deploy/internal/module"
	deploymentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/decentralized-deploy/v1/deployment/deployment_v1connect"
)

var ConnectEndpoints = []module.EndpointDescriptor{
	{
		ID: "deployment_rpc_deploy", Path: deploymentconnect.DeploymentServiceDeployProcedure, Method: "POST",
		Summary: "Deploy the scenario reference bundle to the configured local storage and naming adapters.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "name": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt"}},
	},
	{
		ID: "deployment_rpc_get", Path: deploymentconnect.DeploymentServiceGetProcedure, Method: "POST",
		Summary: "Read a persisted deployment lifecycle receipt.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt"}},
	},
	{
		ID: "deployment_rpc_update", Path: deploymentconnect.DeploymentServiceUpdateProcedure, Method: "POST",
		Summary: "Stage an immutable Kubo CAR and compare-and-swap the existing task-owned name target.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string", "update_id": "string", "expected_content_id": "string", "entry_path": "string", "artifact_car": "bytes"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt"}},
	},
	{
		ID: "deployment_rpc_export", Path: deploymentconnect.DeploymentServiceExportProcedure, Method: "POST",
		Summary: "Export the current task-owned Kubo CAR and disposable IPNS authority as a portable local package.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"portable": "PortableDeployment"}},
	},
	{
		ID: "deployment_rpc_restore", Path: deploymentconnect.DeploymentServiceRestoreProcedure, Method: "POST",
		Summary: "Restore a portable Kubo release and task-owned IPNS authority into this operator's local repository.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"portable": "PortableDeployment"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt"}},
	},
	{
		ID: "deployment_rpc_resolve", Path: deploymentconnect.DeploymentServiceResolveProcedure, Method: "POST",
		Summary: "Resolve a deployment's content URI and return the exact stored bytes.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt", "content": "bytes"}},
	},
	{
		ID: "deployment_rpc_renew", Path: deploymentconnect.DeploymentServiceRenewProcedure, Method: "POST",
		Summary: "Renew the configured storage and naming adapter records.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt"}},
	},
	{
		ID: "deployment_rpc_teardown", Path: deploymentconnect.DeploymentServiceTeardownProcedure, Method: "POST",
		Summary: "Remove deployment names and owned storage state.", Category: "deployment",
		Request:  &module.Schema{Type: "object", Properties: map[string]string{"id": "string"}},
		Response: &module.Schema{Type: "object", Properties: map[string]string{"deployment": "DeploymentReceipt"}},
	},
}
