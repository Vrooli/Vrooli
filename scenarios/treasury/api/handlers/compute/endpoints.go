package compute

import (
	"treasury/internal/module"

	computeconnect "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/compute/compute_v1connect"
)

var errorList = []module.ErrorDesc{
	{Status: 401, Code: "unauthenticated", Description: "No proof of who is asking"},
	{Status: 403, Code: "permission_denied", Description: "Not the person who runs this installation"},
}

func endpoint(id, path, summary, request, response string) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Path: path, Method: "POST", Summary: summary, Category: "compute", Request: &module.Schema{Type: request}, Response: &module.Schema{Type: response}, Errors: errorList}
}

var Endpoints = []module.EndpointDescriptor{
	endpoint("treasury_compute_own_allowance", computeconnect.ComputeSpendServiceGetOwnAllowanceProcedure, "Read the asking agent's compute allowance", "GetOwnAllowanceRequest", "GetOwnAllowanceResponse"),
	endpoint("treasury_compute_propose_spend", computeconnect.ComputeSpendServiceProposeSpendProcedure, "Count an agent's compute spend or hold it for the person", "ProposeSpendRequest", "ProposeSpendResponse"),
	endpoint("treasury_compute_get_spend", computeconnect.ComputeSpendServiceGetSpendProcedure, "Read one of the agent's compute spends", "GetSpendRequest", "GetSpendResponse"),
	endpoint("treasury_compute_list_allowances", computeconnect.ComputeAllowanceAdminServiceListAllowancesProcedure, "List what agents may spend on computers", "ListAllowancesRequest", "ListAllowancesResponse"),
	endpoint("treasury_compute_set_allowance", computeconnect.ComputeAllowanceAdminServiceSetAllowanceProcedure, "Choose what one agent may spend on computers", "SetAllowanceRequest", "SetAllowanceResponse"),
	endpoint("treasury_compute_resolve_spend", computeconnect.ComputeAllowanceAdminServiceResolveSpendProcedure, "Answer an agent's ask to spend", "ResolveSpendRequest", "ResolveSpendResponse"),
}
