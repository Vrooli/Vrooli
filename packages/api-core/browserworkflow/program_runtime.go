// Package browserworkflow defines the narrow Program Runtime to Device Control
// delegation contract. A binding grants routing only. Project authority always
// comes from Agent Manager and is checked against the requested object.
package browserworkflow

import (
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
)

const ProgramRuntime = "program-runtime"

var ProgramRuntimeRole = principalrole.NewRole(
	"scenario-authenticator:device-control", "device-control:browser-workflows",
	"device-control", "-browser-workflows", "browser workflows",
)

// Binding pins a program operation to one generated unary procedure. ReadOnly
// is the maximum authority a read-only invocation can relay.
type Binding struct {
	Procedure string
	ReadOnly  bool
}

var routes = map[string]Binding{
	"device-control/browser/workflows/list":          {apiconnect.WorkflowsServiceListWorkflowsProcedure, true},
	"device-control/browser/workflows/get":           {apiconnect.WorkflowsServiceGetWorkflowProcedure, true},
	"device-control/browser/workflows/create":        {apiconnect.WorkflowsServiceCreateWorkflowProcedure, false},
	"device-control/browser/workflows/update":        {apiconnect.WorkflowsServiceUpdateWorkflowProcedure, false},
	"device-control/browser/workflows/execute":       {apiconnect.WorkflowsServiceExecuteWorkflowProcedure, false},
	"device-control/browser/workflows/execute-adhoc": {apiconnect.WorkflowsServiceExecuteAdhocWorkflowProcedure, false},
	"device-control/browser/workflows/validate":      {apiconnect.WorkflowsServiceValidateWorkflowProcedure, true},
	"device-control/browser/executions/list":         {apiconnect.ExecutionsServiceListExecutionsProcedure, true},
	"device-control/browser/executions/get":          {apiconnect.ExecutionsServiceGetExecutionProcedure, true},
	"device-control/browser/executions/wait-for":     {apiconnect.ExecutionsServiceWaitForExecutionProcedure, true},
	"device-control/browser/executions/timeline":     {apiconnect.ExecutionsServiceGetExecutionTimelineProcedure, true},
	"device-control/browser/executions/screenshots":  {apiconnect.ExecutionsServiceGetExecutionScreenshotsProcedure, true},
	"device-control/browser/executions/stop":         {apiconnect.ExecutionsServiceStopExecutionProcedure, false},
}

func Lookup(id string) (Binding, bool) {
	entry, ok := routes[id]
	return entry, ok
}

func AllowsProcedure(procedure string) bool {
	for _, route := range routes {
		if route.Procedure == procedure {
			return true
		}
	}
	return false
}
