package accounts

import (
	"compute-manager/internal/module"

	accountsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/accounts/accounts_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "accounts_list", Path: accountsconnect.AccountsServiceListAccountsProcedure, Method: "POST", Summary: "List providers, what is allowed there and the state of each key", Category: "accounts"},
	{ID: "accounts_connect", Path: accountsconnect.AccountsServiceConnectProcedure, Method: "POST", Summary: "Allow looking or renting at a provider and say where its key is entered", Category: "accounts"},
	{ID: "accounts_check", Path: accountsconnect.AccountsServiceCheckAccountProcedure, Method: "POST", Summary: "Test a provider key with read-only calls and list what is in the account", Category: "accounts"},
	{ID: "accounts_review_disconnect", Path: accountsconnect.AccountsServiceReviewDisconnectProcedure, Method: "POST", Summary: "Say what keeps charging out of sight after a disconnect", Category: "accounts"},
	{ID: "accounts_disconnect", Path: accountsconnect.AccountsServiceDisconnectProcedure, Method: "POST", Summary: "Stop using a provider and keep its past costs", Category: "accounts"},
	{ID: "accounts_get_limit", Path: accountsconnect.AccountsServiceGetLimitProcedure, Method: "POST", Summary: "Read the monthly limit and what is spent and promised", Category: "accounts"},
	{ID: "accounts_set_limit", Path: accountsconnect.AccountsServiceSetLimitProcedure, Method: "POST", Summary: "Choose the monthly limit", Category: "accounts"},
	{ID: "accounts_list_agent_allowances", Path: accountsconnect.AccountsServiceListAgentAllowancesProcedure, Method: "POST", Summary: "List what agents may spend in a week", Category: "accounts"},
	{ID: "accounts_set_agent_allowance", Path: accountsconnect.AccountsServiceSetAgentAllowanceProcedure, Method: "POST", Summary: "Choose what one agent may spend in a week", Category: "accounts"},
	{ID: "accounts_set_region", Path: accountsconnect.AccountsServiceSetRegionProcedure, Method: "POST", Summary: "Not served yet: nothing rents by a chosen place", Category: "accounts"},
}
