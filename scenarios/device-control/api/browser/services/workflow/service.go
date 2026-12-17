package workflow

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/sirupsen/logrus"
	autoengine "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	autoevents "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/events"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	autoexec "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/executor"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/ai"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/readiness"
	sessionprofile "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/storage"
	wsHub "github.com/vrooli/vrooli/scenarios/device-control/api/browser/websocket"
)

const (
	workflowJSONStartMarker = "<WORKFLOW_JSON>"
	workflowJSONEndMarker   = "</WORKFLOW_JSON>"
	projectSyncCooldown     = 30 * time.Second
)

var (
	ErrWorkflowVersionConflict        = errors.New("workflow version conflict")
	ErrWorkflowVersionNotFound        = errors.New("workflow version not found")
	ErrWorkflowRestoreProjectMismatch = errors.New("workflow does not belong to a project")
	ErrWorkflowNameConflict           = errors.New("workflow name already exists in this project")
	ErrWorkflowCaseExpectationMissing = errors.New("case workflows must include at least one assertion node or an expected outcome")
)

// WorkflowService handles workflow business logic
type WorkflowService struct {
	repo                       database.Repository
	log                        *logrus.Logger
	aiClient                   ai.AIClient
	executor                   autoexec.Executor
	engineFactory              autoengine.Factory
	artifactRecorder           executionwriter.ExecutionWriter
	eventSinkFactory           func() autoevents.Sink
	recordings                 storage.RootProvider
	projectRoot                func(context.Context) (string, error)
	sessionProfileService      *sessionprofile.Service
	syncLocks                  sync.Map
	filePathCache              sync.Map
	executionCancels           sync.Map
	projectSyncTimes           sync.Map
	executionLifecycleMu       sync.Mutex
	executionClosing           bool
	executionAdmissions        int
	executionAdmissionsDrained chan struct{}
	executionSlotsInUse        int
	reservations               map[uuid.UUID]*executionReservation
	maxConcurrentExecutions    int

	// readinessResolver settles a run's opening navigation on the target
	// scenario's declared surfaces instead of on navigation timing alone. It is
	// optional: nil keeps every run on generic navigation.
	readinessResolver readiness.Resolver
}

type executionControl struct {
	cancel context.CancelFunc
	done   <-chan struct{}
}

// SetReadinessResolver installs the declared-readiness resolver. Wiring is
// separate from construction so a run works with or without Experience Manager,
// which is the same posture the capture handler takes.
func (s *WorkflowService) SetReadinessResolver(resolver readiness.Resolver) {
	s.readinessResolver = resolver
}

// AIWorkflowError represents a structured error returned by the AI generator when
// it cannot produce a valid workflow definition for the given prompt.
type AIWorkflowError struct {
	Reason string
}

// Error implements the error interface.
func (e *AIWorkflowError) Error() string {
	return e.Reason
}

// WorkflowServiceOptions configures the workflow service's execution owners.
type WorkflowServiceOptions struct {
	MaxConcurrentExecutions int
	Executor                autoexec.Executor
	EngineFactory           autoengine.Factory
	ArtifactRecorder        executionwriter.ExecutionWriter
	// AIClient must be explicitly injected by the application. A nil client
	// keeps generation disabled instead of falling back to a provider-specific
	// path outside AI Gateway.
	AIClient ai.AIClient
	// RecordingsRoot is the same request-aware root used by the execution writer.
	RecordingsRoot storage.RootProvider
	// ProjectRoot resolves the base directory for project-backed workflow files.
	// It is request-aware so routed validation can lease an isolated filesystem.
	ProjectRoot func(context.Context) (string, error)
	// SessionProfileService provides access to session profiles for authenticated execution.
	// When set, workflows can use session_profile_id to inject storage state (cookies, localStorage).
	SessionProfileService *sessionprofile.Service
}

// NewWorkflowServiceWithDeps creates a workflow service with explicit dependencies.
func NewWorkflowServiceWithDeps(repo database.Repository, wsHub wsHub.HubInterface, log *logrus.Logger, opts WorkflowServiceOptions) *WorkflowService {
	limits := config.Load().Events

	return &WorkflowService{
		repo:             repo,
		log:              log,
		aiClient:         opts.AIClient,
		executor:         opts.Executor,
		engineFactory:    opts.EngineFactory,
		artifactRecorder: opts.ArtifactRecorder,
		eventSinkFactory: func() autoevents.Sink {
			return autoevents.NewWSHubSink(wsHub, log, limits)
		},
		recordings:              opts.RecordingsRoot,
		projectRoot:             opts.ProjectRoot,
		sessionProfileService:   opts.SessionProfileService,
		maxConcurrentExecutions: opts.MaxConcurrentExecutions,
	}

}

// newEventSink constructs an event sink for automation lifecycle notifications.
// The sink creation is intentionally deferred so orchestration code remains
// agnostic to websocket implementation details.
func (s *WorkflowService) newEventSink() autoevents.Sink {
	if s == nil {
		return nil
	}
	if s.eventSinkFactory != nil {
		return s.eventSinkFactory()
	}
	return autoevents.NewWSHubSink(nil, s.log, config.Load().Events)
}
