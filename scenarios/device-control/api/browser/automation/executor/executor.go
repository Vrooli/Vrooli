package executor

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	basapi "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/api"
	credentialusev1 "github.com/vrooli/vrooli/packages/proto/gen/go/browser-automation-studio/v1/credential_use"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/contracts"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/engine"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/events"
	executionwriter "github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/execution-writer"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/config"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
	sessionprofilepersistence "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

// Request wires together the dependencies required to run a compiled plan.
type Request struct {
	Journey               *contracts.JourneyReview          `json:"-"`
	ManagedSession        *sessionpermission.ManagedSession `json:"-"`
	Plan                  contracts.ExecutionPlan
	EngineName            string
	EngineFactory         engine.Factory
	Recorder              executionwriter.ExecutionWriter
	EventSink             events.Sink
	HeartbeatInterval     time.Duration
	ReuseMode             engine.SessionReuseMode
	SessionProfileVersion string
	WorkflowResolver      WorkflowResolver // Required for subflow resolution.
	MaxSubflowDepth       int              // Optional; defaults to 5.
	SubflowStack          []uuid.UUID      // Internal: call stack to avoid recursion.
	EngineCaps            *contracts.EngineCapabilities
	rootRecordingPlan     *contracts.ExecutionPlan // Child evidence belongs to the root execution.

	// CredentialPolicy switches execution into the authority-bound browser
	// mode. The policy contains no secret value and causes every action to pass
	// the credential-use guard before reaching the normal engine.
	CredentialPolicy *credentialusev1.BrowserSessionPolicy

	// ResumeAfterStep identifies the last completed step. Nil starts a fresh run;
	// a pointer to zero resumes after step zero.
	ResumeAfterStep    *int
	ResumedFromID      *uuid.UUID // ID of the original execution being resumed.
	DisableCheckpoints bool       `json:"-"` // A one-shot lease cannot be restored from disk.

	// Namespace-aware variable support (Phase 2).
	// These fields map to ExecutionParameters proto fields.
	ProjectRoot     string         // Absolute path to project root for workflowPath resolution.
	InitialStore    map[string]any // Initial @store/ values - pre-seeded runtime state.
	EphemeralInputs bool           `json:"-"` // No checkpoints, raw diagnostics or page content.
	InitialParams   map[string]any // Initial @params/ values - workflow input contract.
	Env             map[string]any // Environment values - project/user configuration.
	StartURL        string         // Initial URL to navigate to before non-navigate steps.

	// ArtifactConfig controls what artifacts are collected during execution.
	// When nil, defaults to "full" profile (all artifacts collected).
	// See: config/artifact_profiles.go for available profiles and settings.
	ArtifactConfig *config.ArtifactCollectionSettings

	// BrowserProfile carries requested signal and interaction settings; it does
	// not establish site-specific detection or access outcomes.
	// When nil, the driver uses default settings (no special behaviors applied).
	BrowserProfile *sessionprofilepersistence.BrowserProfile

	// StorageState is the session profile's storage state (cookies, localStorage).
	// When set, injects the profile's authenticated state into the browser context
	// before workflow execution begins. This enables running workflows in an
	// authenticated state without requiring login steps.
	StorageState json.RawMessage

	// RestoreTabs indicates whether to restore tabs from session profile.
	// When true and OpenTabs are provided, navigates to saved tab URLs
	// before workflow execution begins.
	RestoreTabs bool

	// OpenTabs contains the saved tab states to restore.
	// Only used when RestoreTabs is true.
	OpenTabs []sessionprofilepersistence.TabState

	// SaveStorageStateCallback is called after successful execution to capture
	// and save the browser's final storage state. The callback receives the
	// storage state JSON and should return an error if saving fails.
	// Used for --save-session functionality.
	SaveStorageStateCallback func(storageState json.RawMessage) error

	// NavigationWaitUntil is the default wait condition for navigate actions.
	// When set, overrides the workflow default but can be further overridden by
	// per-action NavigateParams.wait_until settings.
	// Values: "load", "domcontentloaded", "networkidle", "commit"
	NavigationWaitUntil string

	// ContinueOnError is the default continue-on-error behavior for all steps.
	// When true, workflow continues to next step even if current step fails.
	// Can be overridden by per-node NodeExecutionSettings.continue_on_error.
	ContinueOnError *bool
}

// Executor orchestrates plan execution using an engine, recorder, and event sink.
type Executor interface {
	Execute(ctx context.Context, req Request) error
}

// CapabilityError reports incompatibility between requested plan requirements
// and available engine capabilities.
type CapabilityError struct {
	Engine    string
	Missing   []string
	Warnings  []string
	Reasons   map[string][]string
	Execution uuid.UUID
	Workflow  uuid.UUID
}

func (e *CapabilityError) Error() string {
	return fmt.Sprintf("engine %s cannot satisfy requirements: missing=%v warnings=%v", e.Engine, e.Missing, e.Warnings)
}

// WorkflowResolver fetches workflow definitions for subflow execution.
type WorkflowResolver interface {
	GetWorkflow(ctx context.Context, workflowID uuid.UUID) (*basapi.WorkflowSummary, error)
	GetWorkflowVersion(ctx context.Context, workflowID uuid.UUID, version int) (*basapi.WorkflowSummary, error)
	GetWorkflowByProjectPath(ctx context.Context, callingWorkflowID uuid.UUID, workflowPath string, projectRoot string) (*basapi.WorkflowSummary, error)
}
