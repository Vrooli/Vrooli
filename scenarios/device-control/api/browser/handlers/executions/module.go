// Package executions owns browser execution queries, lifecycle, scoped
// artifacts, retention and seed cleanup in Device Control.
package executions

import (
	"context"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	"github.com/vrooli/api-core/connectx"
	apiconnect "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api/apiconnect"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/agentaccess"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/retention"
	workflowservice "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/workflow"
)

// Executor is the narrow seam onto workflow.ExecutionService for the
// transport-layer operations exposed by ExecutionsService.
type Executor interface {
	workflowservice.ExecutionService
}

// SeedScheduler abstracts deferred seed-cleanup scheduling so it can be
// substituted in tests.
type SeedScheduler interface {
	Schedule(executionID string, seedScenario string, cleanupToken string) error
}

// RetentionSweeper runs execution-artifact retention sweeps. It is the seam onto
// services/retention so the handler stays transport-only and tests can inject a
// fake.
type RetentionSweeper interface {
	Sweep(ctx context.Context, opts retention.Options) (*retention.Report, error)
}

// Deps wires the executions handler.
type Deps struct {
	Requests database.ExecutionRequestReader
	// ProjectScopes and WorkflowIndex are mandatory for delegated requests.
	ProjectScopes agentaccess.ProjectScopeAuthorizer
	WorkflowIndex interface {
		GetWorkflow(context.Context, uuid.UUID) (*database.WorkflowIndex, error)
	}
	// Executor delivers all execution-state read operations and lifecycle
	// controls. Must be non-nil.
	Executor Executor
	// SeedScheduler receives ScheduleExecutionSeedCleanup requests. When
	// nil the RPC returns connect.CodeFailedPrecondition.
	SeedScheduler SeedScheduler
	// Retention runs execution-artifact retention sweeps. When nil the
	// retention RPCs return connect.CodeFailedPrecondition.
	Retention RetentionSweeper
	// Logger is required.
	Logger *logrus.Logger
}

// Module builds the ExecutionsService Connect handler.
func Module(d Deps) connectx.ServiceMount {
	if d.Logger == nil {
		panic("executions.Module requires Deps.Logger")
	}
	if d.Executor == nil {
		panic("executions.Module requires Deps.Executor")
	}
	path, handler := apiconnect.NewExecutionsServiceHandler(&service{deps: d})
	return connectx.ServiceMount{Path: path, Handler: handler}
}

// ensure service satisfies the connect handler interface at compile-time.
var _ apiconnect.ExecutionsServiceHandler = (*service)(nil)
