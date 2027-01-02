package costs

import (
	"compute-manager/internal/module"

	costsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs/costs_v1connect"
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "costs_get_month", Path: costsconnect.CostsServiceGetMonthProcedure, Method: "POST", Summary: "Read what a month cost by day and by computer, what it will come to and how to pay less", Category: "costs"},
	{ID: "costs_set_agents_wait", Path: costsconnect.CostsServiceSetAgentsWaitProcedure, Method: "POST", Summary: "Not served yet: nothing makes agents' tasks wait", Category: "costs"},
}
