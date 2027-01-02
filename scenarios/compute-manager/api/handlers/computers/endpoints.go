package computers

import (
	"compute-manager/internal/module"

	computersconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers/computers_v1connect"
)

// Endpoints describes ComputersService.
var Endpoints = []module.EndpointDescriptor{
	{ID: "computers_list", Path: computersconnect.ComputersServiceListComputersProcedure, Method: "POST", Summary: "List every computer, owned, rented and found", Category: "computers"},
	{ID: "computers_get", Path: computersconnect.ComputersServiceGetComputerProcedure, Method: "POST", Summary: "Read one computer and the last hour of its readings", Category: "computers"},
	{ID: "computers_update", Path: computersconnect.ComputersServiceUpdateComputerProcedure, Method: "POST", Summary: "Rename a computer or choose what may run and be suggested there", Category: "computers"},
	{ID: "computers_set_up", Path: computersconnect.ComputersServiceSetUpComputerProcedure, Method: "POST", Summary: "Install what a computer needs for tasks or System Monitor", Category: "computers"},
	{ID: "computers_remove", Path: computersconnect.ComputersServiceRemoveComputerProcedure, Method: "POST", Summary: "Forget a computer you own once nothing is on it", Category: "computers"},
}
