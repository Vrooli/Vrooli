// This file exposes focused service capabilities for operation handlers.
package orchestration

import (
	"context"
	"time"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/sandbox"
	"agent-manager/internal/domain"
	"agent-manager/internal/durability"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/health"
	"agent-manager/internal/invocationreadmodel"
	"agent-manager/internal/orchestration/spawn"
	"agent-manager/internal/runreport"
	"agent-manager/internal/runsignal"
	"agent-manager/internal/toolfriction"

	agentconfig "agent-manager/internal/config"

	"github.com/google/uuid"
)

// RunService owns run creation, lifecycle, recovery, and user-visible run
// state. Its 28 methods stay below the per-domain contract limit.
type RunService interface {
	CreateRun(context.Context, CreateRunRequest) (*domain.Run, error)
	AttachRun(context.Context, AttachRunRequest) (*AttachRunResult, error)
	DetachRun(context.Context, uuid.UUID, string) (*domain.Run, error)
	CreateInvestigationRun(context.Context, CreateInvestigationRequest) (*domain.Run, error)
	CreateInvestigationApplyRun(context.Context, CreateInvestigationApplyRequest) (*domain.Run, error)
	ResumeFromFailedRun(context.Context, ResumeFromFailedRunRequest) (*domain.Run, error)
	GetRun(context.Context, uuid.UUID) (*domain.Run, error)
	GetRunByImportProvenance(context.Context, string, string) (*domain.Run, error)
	FindImportProvenance(context.Context, string, string) ([]uuid.UUID, error)
	GetRunByTag(context.Context, string) (*domain.Run, error)
	ListRuns(context.Context, RunListOptions) ([]*domain.Run, error)
	ListRunsWithTotal(context.Context, RunListOptions) ([]*domain.Run, int, error)
	CountRuns(context.Context, RunListOptions) (int, error)
	DeleteRun(context.Context, uuid.UUID) error
	StopRun(context.Context, uuid.UUID) error
	StopRunByTag(context.Context, string) error
	StopAllRuns(context.Context, StopAllOptions) (*StopAllResult, error)
	QuiesceScenario(context.Context, QuiesceOptions) (*QuiesceResult, error)
	ContinueRun(context.Context, ContinueRunRequest) (*domain.Run, error)
	ParkRunFromAgent(context.Context, ParkRunFromAgentRequest) (*ParkRunResult, error)
	GetAwaitResult(context.Context, uuid.UUID) (*AwaitResult, error)
	WakeRun(context.Context, WakeRunInput) (*domain.Run, error)
	ParkedRunsOnHandle(context.Context, string, string) ([]*domain.Run, error)
	RecoverRun(context.Context, uuid.UUID, ...TranscriptReplayRange) (*RecoverResult, error)
	DeleteRunMessage(context.Context, uuid.UUID, uuid.UUID) (*domain.RunEvent, error)
	ResumeRun(context.Context, uuid.UUID) (*domain.Run, error)
	GetRunProgress(context.Context, uuid.UUID) (*domain.RunProgress, error)
	ListStaleRuns(context.Context, time.Duration) ([]*domain.Run, error)
	GetRunDiff(context.Context, uuid.UUID) (*sandbox.DiffResult, error)
	ImportTranscript(context.Context, ImportTranscriptRequest) (*domain.Run, error)
}

// RunArtifactService verifies caller-supplied artifact references
// against content stored for an exact, readable run.
type RunArtifactService interface {
	VerifyRunArtifacts(context.Context, uuid.UUID, []ArtifactVerificationRef) ([]ArtifactVerificationResult, error)
	StoreRunArtifact(context.Context, uuid.UUID, StoreRunArtifactInput) (*StoredRunArtifact, error)
}

// DurabilityEvidenceReader supplies observed pushback and rework from the
// swarm ledger. The seam is optional so agent-manager remains useful when the
// consumer is temporarily unavailable; missing evidence is reported as
// unlinked rather than silently promoted to verified.
type DurabilityEvidenceReader interface {
	ReadDurabilityEvidence(context.Context, *domain.Run) ([]durability.Evidence, error)
}

type DurabilityService interface {
	Durability(context.Context, uuid.UUID) (durability.Verdict, error)
}

// RunLabelMaintenanceService is optional so existing read-only test doubles
// and integrations do not gain a broad mutation surface. Production
// orchestrators implement it with the repository's label-only updater.
type RunLabelMaintenanceService interface {
	BackfillImportedRunLabels(context.Context) (*LabelBackfillResult, error)
}

type RunSubjectMaintenanceService interface {
	BackfillRunSubjects(context.Context) (*SubjectBackfillResult, error)
}

type RunWorkloadAssignmentService interface {
	AssignRunWorkload(context.Context, uuid.UUID, domain.WorkloadRef) (*domain.Run, error)
}

type ApprovalService interface {
	ApproveRun(context.Context, ApproveRequest) (*ApproveResult, error)
	RejectRun(context.Context, uuid.UUID, string, string) error
	RejectRunWithExpectedPatch(context.Context, uuid.UUID, string, string, string) error
	PartialApprove(context.Context, PartialApproveRequest) (*ApproveResult, error)
	SyncRunFromSandbox(context.Context, SandboxSyncRequest) (*domain.Run, error)
}

type EventService interface {
	GetRunEvents(context.Context, uuid.UUID, event.GetOptions) ([]*domain.RunEvent, error)
	GetRunEventSummary(context.Context, uuid.UUID, event.GetOptions) (*event.Summary, error)
	StreamRunEvents(context.Context, uuid.UUID, event.StreamOptions) (<-chan *domain.RunEvent, error)
}

type PolicyService interface {
	GetModelHealthSnapshot(context.Context) (health.Snapshot, error)
	ExplainProfilePolicy(context.Context, uuid.UUID) (*domain.ExecutionPolicySnapshot, error)
	ExplainRunPolicy(context.Context, uuid.UUID) (*domain.ExecutionPolicySnapshot, error)
}

type StatusService interface {
	GetHealth(context.Context) (*HealthStatus, error)
	GetRunnerStatus(context.Context) ([]*RunnerStatus, error)
	ProbeRunner(context.Context, domain.RunnerType) (*ProbeResult, error)
	SpawnStats() spawn.Stats
}

type ExecutionOption struct {
	RunnerType                      string                 `json:"runnerType"`
	Available                       bool                   `json:"available"`
	Message                         string                 `json:"message,omitempty"`
	NativeObjective                 bool                   `json:"nativeObjective"`
	SandboxModesWithNativeObjective []string               `json:"sandboxModesWithNativeObjective,omitempty"`
	DefaultModel                    string                 `json:"defaultModel,omitempty"`
	DefaultModelSource              string                 `json:"defaultModelSource,omitempty"`
	Models                          []ExecutionModelOption `json:"models,omitempty"`
	EffortLevels                    []string               `json:"effortLevels,omitempty"`
}

type ExecutionModelOption struct {
	ID             string `json:"id"`
	CanonicalModel string `json:"canonicalModel,omitempty"`
	Source         string `json:"source,omitempty"`
	IsDefault      bool   `json:"isDefault"`
}

type ExecutionOptionsService interface {
	ListExecutionOptions(context.Context, string) ([]ExecutionOption, error)
}

type MaintenanceService interface {
	PurgeData(context.Context, PurgeRequest) (*PurgeResult, error)
}

type InvestigationSettingsService interface {
	GetInvestigationSettings(context.Context) (*domain.InvestigationSettings, error)
	UpdateInvestigationSettings(context.Context, *domain.InvestigationSettings) error
	ResetInvestigationSettings(context.Context) error
}

type OrchestrationSettingsService interface {
	GetOrchestrationSettings(context.Context) (*agentconfig.OrchestrationSettings, error)
	UpdateOrchestrationSettings(context.Context, *agentconfig.OrchestrationSettings) error
	ResetOrchestrationSettings(context.Context) error
}

// TemporaryOperationApprovalBypassService atomically changes one operator
// approval expiry without replacing unrelated orchestration settings.
type TemporaryOperationApprovalBypassService interface {
	SetTemporaryOperationApprovalBypass(context.Context, string, time.Duration) (*agentconfig.OrchestrationSettings, error)
}

type PathValidationService interface {
	ValidatePath(context.Context, string, string) (*sandbox.PathValidationResult, error)
}

type IdentityService interface {
	VerifyIdentityToken(context.Context, string) (*IdentityVerifyResult, error)
}

type IdentityPairService interface {
	VerifyIdentityPair(context.Context, string, string) (*IdentityPairVerifyResult, error)
}

type BrowserEvidenceService interface {
	RecordBrowserEvidence(context.Context, uuid.UUID, eventlog.Payload) error
}

type DelegationService interface {
	MintDelegatedIdentity(context.Context, MintDelegatedIdentityRequest) (*MintDelegatedIdentityResponse, error)
}

type RunReportService interface {
	BuildRunReport(context.Context, uuid.UUID) (*runreport.RunReport, error)
}

type RuntimeFrictionService interface {
	RuntimeFrictionReport(context.Context, time.Time, time.Time) (toolfriction.RuntimeReport, error)
}

// RunAccountingService reads one run's metered usage for reservation settlement.
type RunAccountingService interface {
	RunAccounting(context.Context, uuid.UUID) (RunAccounting, error)
}

// RunTreeService reads nested runs: blocking waits on one run or a parent's
// children, and the bounded descendant tree.
type RunTreeService interface {
	WaitRun(context.Context, uuid.UUID, time.Duration) (*RunWaitResult, error)
	WaitRunChildren(context.Context, uuid.UUID, *time.Time, time.Duration) (*ChildrenWaitResult, error)
	GetRunTree(context.Context, uuid.UUID) (*RunTree, error)
	GetRunTreeEffortWindow(context.Context, uuid.UUID, time.Time, time.Time) (*RunTree, error)
	GetRunTreeByWebConsoleThread(context.Context, string, string) (*RunTreeResolution, error)
}

type InvocationFactService interface {
	InvocationFacts(context.Context, uuid.UUID) ([]runsignal.InvocationFact, error)
	ReplayInvocationFacts(context.Context, uuid.UUID) (*ReplayResult, error)
	ReplayInvocationCorpus(context.Context, ReplayFilter, bool) (*ReplaySummary, error)
	DefineCohort(context.Context, string, string, string) (invocationreadmodel.CohortDefinition, error)
	ListCohorts(context.Context) ([]invocationreadmodel.CohortDefinition, error)
	ShowCohort(context.Context, string, int) (invocationreadmodel.CohortDefinition, invocationreadmodel.Cohort, error)
	DeleteCohort(context.Context, string) error
}

type FindingsService interface{}

type ProjectRootService interface {
	GetDefaultProjectRoot() string
}

// HandlerServices is wiring data, not a god-interface. Each field is a
// narrow capability boundary; handlers only gain the capabilities their route
// implementation explicitly uses.
type HandlerServices struct {
	ProfileService
	TaskService
	WorkflowService
	RunService
	RunArtifactService
	ApprovalService
	EventService
	PolicyService
	StatusService
	ExecutionOptionsService
	MaintenanceService
	InvestigationSettingsService
	OrchestrationSettingsService
	PathValidationService
	IdentityService
	IdentityPairService
	BrowserEvidenceService
	DelegationService
	RunReportService
	RuntimeFrictionService
	RunAccountingService
	RunTreeService
	InvocationFactService
	DurabilityService
	FindingsService
	ProjectRootService
}

// NewHandlerServices adapts the concrete coordinator at the composition root.
// The bundle is intentionally constructed only during wiring; application
// code receives individual capability interfaces instead of Orchestrator.
func NewHandlerServices(orchestrator *Orchestrator) HandlerServices {
	return HandlerServices{
		ProfileService:               orchestrator,
		TaskService:                  orchestrator,
		WorkflowService:              orchestrator,
		RunService:                   orchestrator,
		RunArtifactService:           orchestrator,
		ApprovalService:              orchestrator,
		EventService:                 orchestrator,
		PolicyService:                orchestrator,
		StatusService:                orchestrator,
		ExecutionOptionsService:      orchestrator,
		MaintenanceService:           orchestrator,
		InvestigationSettingsService: orchestrator,
		OrchestrationSettingsService: orchestrator,
		PathValidationService:        orchestrator,
		IdentityService:              orchestrator,
		IdentityPairService:          orchestrator,
		BrowserEvidenceService:       orchestrator,
		DelegationService:            orchestrator,
		RunReportService:             orchestrator,
		RuntimeFrictionService:       orchestrator,
		RunAccountingService:         orchestrator,
		RunTreeService:               orchestrator,
		InvocationFactService:        orchestrator,
		DurabilityService:            orchestrator,
		FindingsService:              orchestrator,
		ProjectRootService:           orchestrator,
	}
}

// EmptyHandlerServices is for handler tests that exercise middleware or a
// route with no orchestration dependency.
func EmptyHandlerServices() HandlerServices { return HandlerServices{} }

var (
	_ RunService                   = (*Orchestrator)(nil)
	_ ApprovalService              = (*Orchestrator)(nil)
	_ EventService                 = (*Orchestrator)(nil)
	_ PolicyService                = (*Orchestrator)(nil)
	_ StatusService                = (*Orchestrator)(nil)
	_ ExecutionOptionsService      = (*Orchestrator)(nil)
	_ MaintenanceService           = (*Orchestrator)(nil)
	_ InvestigationSettingsService = (*Orchestrator)(nil)
	_ OrchestrationSettingsService = (*Orchestrator)(nil)
	_ PathValidationService        = (*Orchestrator)(nil)
	_ IdentityService              = (*Orchestrator)(nil)
	_ RunReportService             = (*Orchestrator)(nil)
	_ RunTreeService               = (*Orchestrator)(nil)
	_ InvocationFactService        = (*Orchestrator)(nil)
	_ DurabilityService            = (*Orchestrator)(nil)
	_ FindingsService              = (*Orchestrator)(nil)
	_ ProjectRootService           = (*Orchestrator)(nil)
)
