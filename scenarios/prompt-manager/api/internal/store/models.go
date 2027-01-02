package store

import (
	"errors"
	"fmt"
	"time"

	"github.com/vrooli/cli-core/teamattribution"

	"prompt-manager/internal/teamconfig"
	"prompt-manager/internal/teamcontract"
)

// Skill represents a skill entity from skill.json
type Skill struct {
	BaseEntity
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Description  string   `json:"description,omitempty"`
	Modes        []string `json:"modes,omitempty"`
	Tags         []string `json:"tags,omitempty"`
	Icon         string   `json:"icon,omitempty"`
	Status       string   `json:"status"`
	Entry        string   `json:"entry"`
	TargetToolID *string  `json:"targetToolId,omitempty"`
	DefaultScope string   `json:"defaultScope,omitempty"` // Default scope skill to include
	// TargetDimensions are optional maturity dimensions this skill helps address.
	// Finding-to-skill recommendations remain descriptor-owned by Test Genie.
	TargetDimensions []string       `json:"targetDimensions,omitempty"`
	Requires         *SkillRequires `json:"requires,omitempty"`
	Origin           *SkillOrigin   `json:"origin,omitempty"`
	// ExternalTools are tools a third-party skill needs that Vrooli neither
	// provides nor manages. They stay apart from Requires, which describes
	// Vrooli-owned commands and is regenerated from skill bodies.
	ExternalTools []ExternalTool `json:"externalTools,omitempty"`
	// ProgrammaticHome is a record-of-fact pointer (format "engine:identifier",
	// e.g. "test-genie:architecture") set when this skill's detection has
	// graduated into a programmatic engine. Nil while detection is still agentic.
	// Meaningful for steer skills; the quality-auditor derives its audit rotation
	// from steer skills where this is nil. NOT part of the generic health score.
	ProgrammaticHome *string `json:"programmaticHome,omitempty"`
	Timestamps

	// Runtime fields (not persisted in skill.json)
	Pack      string `json:"-"` // Which pack this skill belongs to
	SourceDir string `json:"-"` // Direct scenario-owned source directory, when set
}

// SkillOrigin records immutable provenance and independent review state for a
// vendored skill. Imported skills remain inactive until explicitly passed.
type SkillOrigin struct {
	Kind            string      `json:"kind"`
	SourceURL       string      `json:"sourceUrl"`
	Commit          string      `json:"commit"`
	License         string      `json:"license"`
	Checksum        string      `json:"checksum"`
	TreeChecksum    string      `json:"treeChecksum,omitempty"`
	ImportedBy      string      `json:"importedBy"`
	ImportedAt      string      `json:"importedAt"`
	UpstreamVersion string      `json:"upstreamVersion,omitempty"`
	Review          SkillReview `json:"review"`
}

// ExternalTool declares a dependency outside Vrooli's managed toolchain.
type ExternalTool struct {
	Name    string `json:"name"`
	URL     string `json:"url,omitempty"`
	Purpose string `json:"purpose,omitempty"`
}

type SkillReview struct {
	Verdict    string `json:"verdict"`
	Reviewer   string `json:"reviewer,omitempty"`
	ReviewedAt string `json:"reviewedAt,omitempty"`
}

const (
	OriginAuthored        = "authored"
	OriginImported        = "imported"
	ReviewVerdictPending  = "pending"
	ReviewVerdictPassed   = "passed"
	ReviewVerdictRejected = "rejected"
)

// Action represents a typed executable wrapper over one controlled CLI command.
//
// DOC: docs/concepts/ACTIONS.md
type Action struct {
	BaseEntity
	ID          string                  `json:"id"`
	Name        string                  `json:"name"`
	Description string                  `json:"description,omitempty"`
	Status      string                  `json:"status"`
	Owner       ActionOwner             `json:"owner"`
	Command     ActionCommand           `json:"command"`
	Inputs      map[string]ActionInput  `json:"inputs,omitempty"`
	Outputs     map[string]ActionOutput `json:"outputs,omitempty"`
	Permissions ActionPermissions       `json:"permissions,omitempty"`
	Examples    []ActionExample         `json:"examples,omitempty"`
	Tags        []string                `json:"tags,omitempty"`
	Execution   *ActionExecution        `json:"execution,omitempty"`
	Validation  *ActionValidation       `json:"validation,omitempty"`
	Timestamps

	// Runtime fields (not persisted in action.json)
	Pack string `json:"-"`
}

// ActionOwner identifies the Vrooli-owned surface responsible for the command.
type ActionOwner struct {
	Type string `json:"type"`
	ID   string `json:"id"`
}

// ActionCommand declares the exact argv template this Action wraps.
type ActionCommand struct {
	Argv []string `json:"argv"`
}

// ActionInput declares one typed input accepted by an Action.
type ActionInput struct {
	Type           string   `json:"type"`
	Description    string   `json:"description,omitempty"`
	Required       bool     `json:"required,omitempty"`
	Enum           []string `json:"enum,omitempty"`
	Default        any      `json:"default,omitempty"`
	Pattern        string   `json:"pattern,omitempty"`
	Min            *float64 `json:"min,omitempty"`
	Max            *float64 `json:"max,omitempty"`
	MaxLength      *int     `json:"maxLength,omitempty"`
	AllowMultiline bool     `json:"allowMultiline,omitempty"`
}

// ActionOutput declares one structured output emitted by an Action.
type ActionOutput struct {
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
}

// ActionPermissions declares side effects the Action may require.
type ActionPermissions struct {
	FilesystemRead   bool `json:"filesystemRead,omitempty"`
	FilesystemWrite  bool `json:"filesystemWrite,omitempty"`
	LocalhostNetwork bool `json:"localhostNetwork,omitempty"`
	ExternalNetwork  bool `json:"externalNetwork,omitempty"`
	APIRead          bool `json:"apiRead,omitempty"`
	APIWrite         bool `json:"apiWrite,omitempty"`
	ProcessStart     bool `json:"processStart,omitempty"`
	ProcessStop      bool `json:"processStop,omitempty"`
	HostConfigure    bool `json:"hostConfigure,omitempty"`
	SecretRead       bool `json:"secretRead,omitempty"`
	SecretWrite      bool `json:"secretWrite,omitempty"`
	Destructive      bool `json:"destructive,omitempty"`
}

// ActionExample shows a concrete input payload for an Action.
type ActionExample struct {
	Description string         `json:"description,omitempty"`
	Input       map[string]any `json:"input,omitempty"`
}

// ActionExecution contains optional runtime policy for future execution support.
type ActionExecution struct {
	TimeoutSeconds *int   `json:"timeoutSeconds,omitempty"`
	OutputMode     string `json:"outputMode,omitempty"`
	RunEligible    *bool  `json:"runEligible,omitempty"`
}

// ActionValidation contains optional owner-specific validation metadata.
type ActionValidation struct {
	Mode string   `json:"mode,omitempty"`
	Argv []string `json:"argv,omitempty"`
}

// ActionRunHistoryEntry records a bounded audit entry for Action execution.
type ActionRunHistoryEntry struct {
	ActionID        string    `json:"actionId"`
	StartedAt       time.Time `json:"startedAt"`
	FinishedAt      time.Time `json:"finishedAt"`
	DurationMs      int64     `json:"durationMs"`
	Status          string    `json:"status"`
	Argv            []string  `json:"argv,omitempty"`
	ExitCode        *int      `json:"exitCode,omitempty"`
	Stdout          string    `json:"stdout,omitempty"`
	Stderr          string    `json:"stderr,omitempty"`
	StdoutTruncated bool      `json:"stdoutTruncated,omitempty"`
	StderrTruncated bool      `json:"stderrTruncated,omitempty"`
	Error           string    `json:"error,omitempty"`
	ValidationValid bool      `json:"validationValid"`
}

// Agent represents an agent entity from agent.json
type Agent struct {
	BaseEntity
	ID                string             `json:"id"`
	DisplayName       string             `json:"displayName"`
	Description       string             `json:"description,omitempty"`
	Status            string             `json:"status"`
	Appearance        *AgentAppearance   `json:"appearance,omitempty"`
	Capabilities      *AgentCapabilities `json:"capabilities,omitempty"`
	Connectors        []AgentConnector   `json:"connectors,omitempty"`
	DefaultProfileRef string             `json:"defaultProfileRef,omitempty"`
	Heartbeat         *AgentHeartbeat    `json:"heartbeat,omitempty"`
	Tags              []string           `json:"tags,omitempty"`
	FileOrder         []string           `json:"fileOrder,omitempty"`
	Runtime           *AgentRuntime      `json:"runtime,omitempty"`
	Timestamps
}

// AgentAppearance represents visual appearance for 3D UI
type AgentAppearance struct {
	Body   string `json:"body"`
	Head   string `json:"head"`
	Accent string `json:"accent"`
}

// AgentCapability represents a single capability with verbs
type AgentCapability struct {
	CapabilityID string   `json:"capabilityId"`
	Verbs        []string `json:"verbs,omitempty"`
}

// AgentCapabilities represents capability requirements and provisions
type AgentCapabilities struct {
	Provides []AgentCapability `json:"provides,omitempty"`
	Requires []AgentCapability `json:"requires,omitempty"`
}

// AgentConnector represents an external system connector
type AgentConnector struct {
	Type    string `json:"type"`
	ID      string `json:"id"`
	Enabled bool   `json:"enabled"`
}

// AgentHeartbeat represents health monitoring configuration
type AgentHeartbeat struct {
	IntervalSeconds int `json:"intervalSeconds,omitempty"`
	TimeoutSeconds  int `json:"timeoutSeconds,omitempty"`
	MaxMissedBeats  int `json:"maxMissedBeats,omitempty"`
}

// AgentRuntime contains runtime state pointers
type AgentRuntime struct {
	WorkspaceRef string `json:"workspaceRef,omitempty"`
}

// Team represents a team entity from team.json
type Team struct {
	CreationProof *TeamCreationProof `json:"creationProof,omitempty"`
	Purpose       string             `json:"purpose,omitempty"`
	Lifetime      string             `json:"lifetime,omitempty"`
	EffortRefs    []string           `json:"effortRefs,omitempty"`
	// ObjectivesServed is the team's authored declaration from team.json. It is
	// an import and drift-comparison input, not the current-state authority;
	// internal/objectives owns current objective state.
	ObjectivesServed []teamconfig.ObjectiveDeclaration `json:"objectivesServed,omitempty"`
	PurposeSet       bool                              `json:"-"`
	LifetimeSet      bool                              `json:"-"`

	BaseEntity
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Mission     string `json:"mission,omitempty"`
	// HomePath is the repo-relative directory of this team's delivery home
	// (e.g. .vrooli/work/delivery/<id>/) when the team keeps its working
	// ledger in the central work root instead of nested in a product
	// scenario. Advisory link only: the agent-manager effort enrollment's
	// destination_ref remains the authority the supervisor actually reads.
	HomePathSet       bool                            `json:"-"`
	HomePath          string                          `json:"homePath,omitempty"`
	Enabled           bool                            `json:"enabled"`
	EnabledSet        bool                            `json:"-"`
	Archived          bool                            `json:"archived"`
	ArchivedSet       bool                            `json:"-"`
	Runtime           teamconfig.Runtime              `json:"runtime"`
	Coordination      teamconfig.Coordination         `json:"coordination"`
	Execution         teamconfig.Execution            `json:"execution"`
	OperatingContract *teamcontract.OperatingContract `json:"operatingContract"`
	// ValidationFindings are read-time diagnostics for an otherwise readable
	// team.json. They are never persisted and do not weaken write validation.
	ValidationFindings []TeamValidationFinding `json:"validationFindings,omitempty"`
	Shared             *TeamShared             `json:"shared,omitempty"`
	Retention          *RetentionConfig        `json:"retention,omitempty"`
	// AttributionValidFrom is the per-team Pillar 3 cutoff. Team-corpus
	// entries written on or after this ISO-8601 date (YYYY-MM-DD) MUST
	// carry runtime attribution conforming to scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md;
	// pre-cutoff entries are treated as kind="legacy" and skipped by
	// ruleActualWriterUndeclared. The value is set at migration time
	// by the cutover migration and may be widened retroactively
	// by the operator if a migration introduces unexpected drift.
	// Empty string means the team has not yet adopted the runtime contract;
	// the validator skips such teams entirely.
	AttributionValidFrom string `json:"attributionValidFrom,omitempty"`
	// Policy carries opt-in per-team thresholds the runtime-attribution
	// validators consult. Nil / omitted means "every default applies"; in
	// particular, nil disables the per-week thresholds (external writes
	// are tracked but never flagged). See scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md
	// § kind enum for the field-by-field semantics, and the TeamPolicy
	// struct below for the active set.
	Policy *TeamPolicy `json:"policy,omitempty"`
	Timestamps
}

// TeamValidationFinding identifies one contract defect without hiding the
// team that needs repair from operators.
type TeamValidationFinding struct {
	Source string `json:"source"`
	// Rule is the catalogued rule id when the finding came from a rule family
	// that has one. teamconfig checks are config-load errors and leave it empty.
	Rule    string `json:"rule,omitempty"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// TeamPolicy holds opt-in thresholds and toggles consulted by the Pillar 3
// runtime-attribution validator (and any future runtime-only validators
// that a team can dial up or down without changing topics.json shape).
//
// Every field is "off" at zero — adding a new field never silently changes
// existing teams' validator behavior. The whole struct is optional on
// team.json; the validator treats a missing Policy as if every threshold
// were zero.
type TeamPolicy struct {
	// FlagExternalWritesPerWeek is the per-week count above which
	// kind="external" knowledge writes fire `actual_writer_undeclared`
	// findings. Zero (or omitted) means "track but never flag" — the
	// expected default for teams that are not yet routing external
	// writers through prompt-manager. Set to a positive integer to opt
	// in; the validator emits one warning per entry past the threshold
	// in any ISO week from `attributionValidFrom` forward.
	//
	// The "per week" semantics are deterministic and side-effect-free:
	// each entry's ISO week (year-week, derived from the entry's `at`
	// timestamp) is the bucket; the threshold is compared against the
	// bucket's count. No rolling clock, no `time.Now()` dependency —
	// `prompt-manager graph topics` produces the same findings on a
	// frozen team-corpus ledger regardless of when it runs.
	FlagExternalWritesPerWeek int `json:"flagExternalWritesPerWeek,omitempty"`
}

// TeamShared configures shared document access
type TeamShared struct {
	Path      string `json:"path"`
	MountHint string `json:"mountHint,omitempty"` // readOnly or readWrite
}

// RetentionConfig controls automatic cleanup of completed tasks. Team-corpus
// entries live in Source Ledger and are append-only, so they are never pruned
// by prompt-manager.
type RetentionConfig struct {
	Tasks *TaskRetention `json:"tasks,omitempty"`
}

// TaskRetention controls how completed tasks are pruned.
type TaskRetention struct {
	MaxCompleted int `json:"maxCompleted"` // keep N newest completed tasks (0 = unlimited)
	MaxAgeDays   int `json:"maxAgeDays"`   // remove completed tasks older than N days (0 = unlimited)
}

// DefaultRetentionConfig returns the default retention policy.
func DefaultRetentionConfig() RetentionConfig {
	return RetentionConfig{
		Tasks: &TaskRetention{MaxCompleted: 20, MaxAgeDays: 30},
	}
}

// EffectiveRetention returns the team's retention config with defaults for nil sub-fields.
func (t *Team) EffectiveRetention() RetentionConfig {
	d := DefaultRetentionConfig()
	if t.Retention == nil {
		return d
	}
	r := *t.Retention
	if r.Tasks == nil {
		r.Tasks = d.Tasks
	}
	return r
}

func (t *Team) Contract() teamconfig.Contract {
	if t == nil {
		return teamconfig.Contract{}
	}
	return teamconfig.Contract{
		Purpose: t.Purpose, Lifetime: t.Lifetime, EffortRefs: t.EffortRefs,
		Runtime:      t.Runtime,
		Coordination: t.Coordination,
		Execution:    t.Execution,
	}
}

// TeamRoles represents role definitions for a team
type TeamRoles struct {
	BaseEntity
	TeamID string `json:"teamId"`
	Roles  []Role `json:"roles"`
}

// Role represents a single role definition
type Role struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

// OrgChart represents organizational hierarchy for a team
type OrgChart struct {
	BaseEntity
	TeamID           string            `json:"teamId"`
	Edges            []OrgEdge         `json:"edges"`
	ManagedTeamEdges []ManagedTeamEdge `json:"managedTeamEdges,omitempty"`
}

// OrgEdge represents a manager-report relationship
type OrgEdge struct {
	ManagerAgentID string `json:"managerAgentId"`
	ReportAgentID  string `json:"reportAgentId"`
}

// ManagedTeamEdge represents a team-level supervision relationship. It is
// stored on the manager team's org chart; incoming edges are derived by the
// API from all team charts.
type ManagedTeamEdge struct {
	ManagerTeamID string `json:"managerTeamId"`
	ManagedTeamID string `json:"managedTeamId"`
	Relationship  string `json:"relationship,omitempty"`
	AuthorityRef  string `json:"authorityRef,omitempty"`
	Status        string `json:"status,omitempty"`
}

// TeamMemberRelation represents a team-member relationship
type TeamMemberRelation struct {
	BaseEntity
	TeamID  string   `json:"teamId"`
	AgentID string   `json:"agentId"`
	Roles   []string `json:"roles,omitempty"`
	Status  string   `json:"status"`
}

// Topic represents a topic entity from topic.json
type Topic struct {
	BaseEntity
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	Description   string   `json:"description,omitempty"`
	ParentTopicID *string  `json:"parentTopicId,omitempty"`
	Skills        []string `json:"skills,omitempty"`
	Icon          string   `json:"icon,omitempty"`
	Status        string   `json:"status"`
	Timestamps
}

// TopicsIndex is the generated index of all topics
type TopicsIndex struct {
	GeneratedAt string             `json:"generatedAt"`
	Items       []TopicsIndexEntry `json:"items"`
}

// TopicsIndexEntry is a single entry in the topics index
type TopicsIndexEntry struct {
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	ParentTopicID *string `json:"parentTopicId,omitempty"`
	SkillCount    int     `json:"skillCount"`
	Status        string  `json:"status"`
}

// HistoryEntry represents a version in the skill history
type HistoryEntry struct {
	Version   int    `json:"version"`
	Timestamp string `json:"timestamp"`
	Action    string `json:"action"`
	Summary   string `json:"summary"`
}

// PackOrder represents the pack precedence configuration
type PackOrder struct {
	ActivePacks   []string `json:"activePacks"`
	InactivePacks []string `json:"inactivePacks"`
}

// Index types

// SkillsIndex is the generated index of all skills
type SkillsIndex struct {
	GeneratedAt string             `json:"generatedAt"`
	Items       []SkillsIndexEntry `json:"items"`
}

// SkillsIndexEntry is a single entry in the skills index
type SkillsIndexEntry struct {
	ID     string   `json:"id"`
	Pack   string   `json:"pack"`
	Name   string   `json:"name"`
	Modes  []string `json:"modes,omitempty"`
	Tags   []string `json:"tags,omitempty"`
	Status string   `json:"status"`
}

// AgentsIndex is the generated index of all agents
type AgentsIndex struct {
	GeneratedAt string             `json:"generatedAt"`
	Items       []AgentsIndexEntry `json:"items"`
}

// AgentsIndexEntry is a single entry in the agents index
type AgentsIndexEntry struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Status      string `json:"status"`
}

// TeamsIndex is the generated index of all teams
type TeamsIndex struct {
	GeneratedAt string            `json:"generatedAt"`
	Items       []TeamsIndexEntry `json:"items"`
}

// TeamsIndexEntry is a single entry in the teams index
type TeamsIndexEntry struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	MemberCount int    `json:"memberCount"`
}

// HeartbeatConfig represents the heartbeat configuration for a team member
//
// DOC: docs/concepts/HEARTBEATS.md
type HeartbeatConfig struct {
	BaseEntity
	WakeAdmission       *teamconfig.WakeAdmission `json:"wakeAdmission,omitempty"`
	TeamID              string                    `json:"teamId"`
	AgentID             string                    `json:"agentId"`
	Enabled             bool                      `json:"enabled"`
	Schedule            string                    `json:"schedule"`                 // Cron expression
	ProfileKey          string                    `json:"profileKey,omitempty"`     // agent-manager profile key
	TimeoutSeconds      int                       `json:"timeoutSeconds,omitempty"` // 0 = use default
	ConsecutiveFailures int                       `json:"consecutiveFailures"`
	LifecycleState      string                    `json:"lifecycleState"`
	// LastManualTriggerAt bounds repeated operator/API triggers to one run per
	// schedule window. Scheduled executions do not update this marker.
	LastManualTriggerAt     string               `json:"lastManualTriggerAt,omitempty"`
	LastExecution           *HeartbeatExecResult `json:"lastExecution,omitempty"`
	LastSuccessfulExecution *HeartbeatExecResult `json:"lastSuccessfulExecution,omitempty"`
	Timestamps
}

// HeartbeatAdmissionState is runtime evidence for ordinary wake admission.
// It is kept separate from heartbeat configuration so a quiet tick does not
// mutate the configuration revision or create a configuration-write storm.
type HeartbeatAdmissionState struct {
	Version          int    `json:"version"`
	LastSignal       string `json:"lastSignal,omitempty"`
	LastDecision     string `json:"lastDecision,omitempty"`
	LastReason       string `json:"lastReason,omitempty"`
	LastCheckedAt    string `json:"lastCheckedAt,omitempty"`
	LastAdmittedAt   string `json:"lastAdmittedAt,omitempty"`
	LastAdmissionKey string `json:"lastAdmissionKey,omitempty"`
	AdmittedCount    int64  `json:"admittedCount"`
	QuietCount       int64  `json:"quietCount"`
	FailOpenCount    int64  `json:"failOpenCount"`
}

// HeartbeatExecResult represents the result of a heartbeat execution
type HeartbeatExecResult struct {
	ExecutionID string `json:"executionId,omitempty"`
	StartedAt   string `json:"startedAt"`
	EndedAt     string `json:"endedAt,omitempty"`
	Status      string `json:"status"` // validated against HeartbeatExecutionStatus at the store boundary
	Phase       string `json:"phase,omitempty"`
	RunID       string `json:"runId,omitempty"`
	LogPath     string `json:"logPath,omitempty"`
	Error       string `json:"error,omitempty"`
	// AdmissionReason is the bounded reason returned by Agent Manager's
	// service-admission gate. It is an enum, never a response body or credential.
	AdmissionReason string `json:"admissionReason,omitempty"`
	// AdmissionOrigin records only an explicitly captured scheduled/manual trigger.
	// Empty remains unknown for legacy and unqualified executions.
	AdmissionOrigin string `json:"admissionOrigin,omitempty"`
	beginIntent     bool   `json:"-"`
	resumeIntent    bool   `json:"-"`
}

// HeartbeatExecutionStatus is the state of one latest-execution record. A new
// execution id begins an execution; within it, status changes follow one graph.
type HeartbeatExecutionStatus string

const (
	HeartbeatExecutionRunning             HeartbeatExecutionStatus = HeartbeatStatusRunning
	HeartbeatExecutionCompleted           HeartbeatExecutionStatus = HeartbeatStatusCompleted
	HeartbeatExecutionFailed              HeartbeatExecutionStatus = HeartbeatStatusFailed
	HeartbeatExecutionCancelled           HeartbeatExecutionStatus = HeartbeatStatusCancelled
	HeartbeatExecutionApprovalPending     HeartbeatExecutionStatus = HeartbeatStatusApprovalPending
	HeartbeatExecutionNeedsReview         HeartbeatExecutionStatus = HeartbeatStatusNeedsReview
	HeartbeatExecutionObserverUnavailable HeartbeatExecutionStatus = HeartbeatStatusObserverUnavailable
)

var ErrInvalidHeartbeatExecutionTransition = errors.New("invalid heartbeat execution status transition")

func (status HeartbeatExecutionStatus) Valid() bool {
	switch status {
	case HeartbeatExecutionRunning, HeartbeatExecutionCompleted, HeartbeatExecutionFailed,
		HeartbeatExecutionCancelled, HeartbeatExecutionApprovalPending,
		HeartbeatExecutionNeedsReview, HeartbeatExecutionObserverUnavailable:
		return true
	default:
		return false
	}
}

func (status HeartbeatExecutionStatus) CanTransitionTo(next HeartbeatExecutionStatus) bool {
	if !status.Valid() || !next.Valid() {
		return false
	}
	if status == next {
		return true
	}
	switch status {
	case HeartbeatExecutionRunning:
		return next == HeartbeatExecutionCompleted || next == HeartbeatExecutionFailed ||
			next == HeartbeatExecutionCancelled || next == HeartbeatExecutionApprovalPending ||
			next == HeartbeatExecutionNeedsReview || next == HeartbeatExecutionObserverUnavailable
	case HeartbeatExecutionApprovalPending, HeartbeatExecutionNeedsReview, HeartbeatExecutionObserverUnavailable:
		return next == HeartbeatExecutionRunning || next == HeartbeatExecutionCompleted ||
			next == HeartbeatExecutionFailed || next == HeartbeatExecutionCancelled ||
			next == HeartbeatExecutionNeedsReview || next == HeartbeatExecutionObserverUnavailable
	default:
		return false
	}
}

// TransitionTo is the only in-memory owner for a persisted execution status.
// An empty status is accepted only for a newly created legacy-shaped record.
func (result *HeartbeatExecResult) TransitionTo(next HeartbeatExecutionStatus) error {
	return result.transitionTo(next, "")
}

func (result *HeartbeatExecResult) transitionTo(next HeartbeatExecutionStatus, resumedRunID string) error {
	if result == nil || !next.Valid() {
		return ErrInvalidHeartbeatExecutionTransition
	}
	current := HeartbeatExecutionStatus(result.Status)
	if current == "" {
		result.Status = string(next)
		return nil
	}
	resumeSameRun := current == HeartbeatExecutionCompleted && next == HeartbeatExecutionRunning &&
		resumedRunID != "" && result.RunID == resumedRunID
	if !current.CanTransitionTo(next) && !resumeSameRun {
		return fmt.Errorf("%w: %q -> %q", ErrInvalidHeartbeatExecutionTransition, current, next)
	}
	result.Status = string(next)
	if resumeSameRun {
		result.resumeIntent = true
	}
	return nil
}

// BeginExecution creates a new latest-execution identity with its first state.
func (result *HeartbeatExecResult) BeginExecution(executionID string, first HeartbeatExecutionStatus) error {
	if result == nil || executionID == "" || !first.Valid() {
		return fmt.Errorf("%w: new execution requires an id and valid initial status", ErrInvalidHeartbeatExecutionTransition)
	}
	result.ExecutionID = executionID
	result.Status = ""
	result.beginIntent = true
	return result.TransitionTo(first)
}

// BeginRun reuses the latest-execution slot for a different owner run. The
// RunID is the identity boundary; its prior terminal status is historical data
// about the previous run and cannot block the new run from starting.
func (result *HeartbeatExecResult) BeginRun(startedAt, runID string) error {
	if result == nil || runID == "" {
		return fmt.Errorf("%w: new run requires run id", ErrInvalidHeartbeatExecutionTransition)
	}
	result.StartedAt = startedAt
	result.RunID = runID
	return result.BeginExecution(runID, HeartbeatExecutionRunning)
}

// ResumeRun records an owner-confirmed continuation of the same run after a
// prior terminal projection. It cannot be used to reopen a different run.
func (result *HeartbeatExecResult) ResumeRun(runID string) error {
	if result == nil || runID == "" || result.RunID != runID {
		return fmt.Errorf("%w: resume must match the current run id", ErrInvalidHeartbeatExecutionTransition)
	}
	return result.transitionTo(HeartbeatExecutionRunning, runID)
}

// ValidateHeartbeatExecutionTransition checks a proposed latest-execution
// projection against the durable current value. New records use ExecutionID;
// legacy records fall back to their run ID and then start time. It never
// mutates either input.
func ValidateHeartbeatExecutionTransition(current, next *HeartbeatExecResult) error {
	if next == nil {
		if current != nil {
			return fmt.Errorf("%w: cannot remove the latest execution", ErrInvalidHeartbeatExecutionTransition)
		}
		return nil
	}
	proposed := *next
	if current != nil && current.ExecutionID != "" && current.ExecutionID != next.ExecutionID {
		if next.ExecutionID == "" || !next.beginIntent {
			return fmt.Errorf("%w: changing execution identity requires BeginExecution", ErrInvalidHeartbeatExecutionTransition)
		}
		proposed.Status = ""
		return proposed.TransitionTo(HeartbeatExecutionStatus(next.Status))
	}
	if current != nil && current.ExecutionID == "" && next.ExecutionID != "" &&
		!(current.RunID != "" && current.RunID == next.RunID) {
		if !next.beginIntent {
			return fmt.Errorf("%w: adopting execution identity requires BeginExecution", ErrInvalidHeartbeatExecutionTransition)
		}
		proposed.Status = ""
		return proposed.TransitionTo(HeartbeatExecutionStatus(next.Status))
	}
	legacyIdentityChanged := current != nil && current.ExecutionID == "" && next.ExecutionID == "" &&
		((next.RunID != "" && current.RunID != next.RunID) || (next.RunID == "" && current.StartedAt != next.StartedAt))
	if current == nil || legacyIdentityChanged {
		proposed.Status = ""
		return proposed.TransitionTo(HeartbeatExecutionStatus(next.Status))
	}
	proposed.Status = current.Status
	if current.Status == HeartbeatStatusCompleted && next.resumeIntent && current.RunID != "" && current.RunID == next.RunID {
		if err := proposed.ResumeRun(current.RunID); err != nil {
			return err
		}
		if proposed.Status != next.Status {
			return proposed.TransitionTo(HeartbeatExecutionStatus(next.Status))
		}
		return nil
	}
	return proposed.TransitionTo(HeartbeatExecutionStatus(next.Status))
}

// HeartbeatAttempt records an attempted heartbeat dispatch, including failures
// that happen before agent-manager can create a run.
type HeartbeatAttempt struct {
	ID      string `json:"id"`
	TeamID  string `json:"teamId"`
	AgentID string `json:"agentId"`
	// OwnerObligationID and RetainedOwnerState identify an owner-state review
	// fact emitted from the durable team queue. These facts use the heartbeat
	// event publisher but are not dispatch attempts and are excluded from the
	// attempt-history projection.
	OwnerObligationID  string `json:"ownerObligationId,omitempty"`
	RetainedOwnerState string `json:"retainedOwnerState,omitempty"`
	ObservedAt         string `json:"observedAt,omitempty"`
	ProfileKey         string `json:"profileKey,omitempty"`
	TaskID             string `json:"taskId,omitempty"`
	RunID              string `json:"runId,omitempty"`
	Tag                string `json:"tag,omitempty"`
	Status             string `json:"status"`
	Phase              string `json:"phase"`
	StartedAt          string `json:"startedAt"`
	EndedAt            string `json:"endedAt,omitempty"`
	ErrorCategory      string `json:"errorCategory,omitempty"`
	Error              string `json:"error,omitempty"`
	// AdmissionReason retains the owner's allowlisted authorization category.
	AdmissionReason string `json:"admissionReason,omitempty"`
	// AdmissionOrigin is the frozen trigger origin when the executor had one.
	// Historical or unqualified rows intentionally remain empty.
	AdmissionOrigin   string `json:"admissionOrigin,omitempty"`
	Recovery          string `json:"recovery,omitempty"`
	RecoveryRequestID string `json:"recoveryRequestId,omitempty"`
	// ConsecutiveFailures, FailureEpisodeID, and RecoveryOutcome let consumers
	// render threshold-or-later failures without inferring across attempts. The
	// request outcome describes only the existing recovery-request seam; it is
	// not evidence of approval or completed remediation.
	ConsecutiveFailures int    `json:"consecutiveFailures,omitempty"`
	FailureEpisodeID    string `json:"failureEpisodeId,omitempty"`
	RecoveryOutcome     string `json:"recoveryOutcome,omitempty"`
	ReviewURL           string `json:"reviewUrl,omitempty"`
	AttentionEligible   bool   `json:"attentionEligible,omitempty"`
}

const (
	HeartbeatRecoveryNotRequested         = "not_requested"
	HeartbeatRecoveryBelowThreshold       = "below_threshold"
	HeartbeatRecoveryRequestSubmitted     = "request_submitted"
	HeartbeatRecoveryRequestUnconfirmed   = "request_unconfirmed"
	HeartbeatRecoveryRequestSuppressed    = "request_suppressed"
	HeartbeatRecoveryRequesterUnavailable = "requester_unavailable"
)

const (
	HeartbeatOwnerStateDispatchUncertain      = "dispatch_uncertain"
	HeartbeatOwnerStateOwnerUnreachable       = "owner_unreachable"
	HeartbeatOwnerStateNeedsReview            = "needs_review"
	HeartbeatOwnerStateWatcherUnavailable     = "watcher_unavailable"
	HeartbeatOwnerStatePreparationInterrupted = "preparation_interrupted"
)

// Heartbeat config constants
const (
	KindHeartbeatConfig = "heartbeat-config"

	HeartbeatStatusRunning             = "running"
	HeartbeatStatusCompleted           = "completed"
	HeartbeatStatusFailed              = "failed"
	HeartbeatStatusCancelled           = "cancelled"
	HeartbeatStatusApprovalPending     = "approval_pending"
	HeartbeatStatusNeedsReview         = "needs_review"
	HeartbeatStatusObserverUnavailable = "observer_unavailable"

	HeartbeatLifecycleDisabled            = "disabled"
	HeartbeatLifecycleNeverFired          = "never_fired"
	HeartbeatLifecycleHealthy             = "healthy"
	HeartbeatLifecycleDegraded            = "degraded"
	HeartbeatLifecycleBroken              = "broken"
	HeartbeatLifecycleApprovalPending     = "approval_pending"
	HeartbeatLifecycleNeedsReview         = "needs_review"
	HeartbeatLifecycleObserverUnavailable = "observer_unavailable"

	DefaultHeartbeatTimeoutSeconds = 2700 // 45 minutes
	MinHeartbeatTimeoutSeconds     = 60   // 1 minute
	MaxHeartbeatTimeoutSeconds     = 7200 // 120 minutes
)

// RefreshHealth derives the operator-facing lifecycle state from persisted
// execution facts. A legacy record without the new fields naturally starts at
// zero failures and is classified without requiring an eager migration.
func (c *HeartbeatConfig) RefreshHealth() {
	if c.LastSuccessfulExecution == nil && c.LastExecution != nil && c.LastExecution.Status == HeartbeatStatusCompleted {
		lastSuccess := *c.LastExecution
		c.LastSuccessfulExecution = &lastSuccess
	}
	if !c.Enabled {
		c.LifecycleState = HeartbeatLifecycleDisabled
		return
	}
	if c.LastExecution == nil {
		c.LifecycleState = HeartbeatLifecycleNeverFired
		return
	}
	// These states come from explicit owner responses. Age alone never turns a
	// running heartbeat into a crash or review finding.
	if c.LastExecution.Status == HeartbeatStatusApprovalPending {
		c.LifecycleState = HeartbeatLifecycleApprovalPending
		return
	}
	if c.LastExecution.Status == HeartbeatStatusNeedsReview {
		c.LifecycleState = HeartbeatLifecycleNeedsReview
		return
	}
	if c.LastExecution.Status == HeartbeatStatusObserverUnavailable {
		c.LifecycleState = HeartbeatLifecycleObserverUnavailable
		return
	}
	if c.ConsecutiveFailures >= 2 {
		c.LifecycleState = HeartbeatLifecycleBroken
		return
	}
	if c.ConsecutiveFailures == 1 {
		c.LifecycleState = HeartbeatLifecycleDegraded
		return
	}
	c.LifecycleState = HeartbeatLifecycleHealthy
}

// RecordLastExecutionOutcome updates the failure streak and derived lifecycle.
// Cancellation is not an execution failure, so it preserves the current streak.
func (c *HeartbeatConfig) RecordLastExecutionOutcome() {
	status := ""
	if c.LastExecution != nil {
		status = c.LastExecution.Status
	}
	switch status {
	case HeartbeatStatusFailed:
		c.ConsecutiveFailures++
	case HeartbeatStatusCompleted:
		c.ConsecutiveFailures = 0
		if c.LastExecution != nil && c.LastExecution.Status == HeartbeatStatusCompleted {
			lastSuccess := *c.LastExecution
			c.LastSuccessfulExecution = &lastSuccess
		}
	}
	c.RefreshHealth()
}

// EffectiveTimeout returns the timeout duration for this config,
// clamped to [Min, Max] and defaulting to 45 minutes when unset.
func (c *HeartbeatConfig) EffectiveTimeout() time.Duration {
	s := c.TimeoutSeconds
	if s <= 0 {
		s = DefaultHeartbeatTimeoutSeconds
	}
	if s < MinHeartbeatTimeoutSeconds {
		s = MinHeartbeatTimeoutSeconds
	}
	if s > MaxHeartbeatTimeoutSeconds {
		s = MaxHeartbeatTimeoutSeconds
	}
	return time.Duration(s) * time.Second
}

// --- Handoff ---

// HandoffEntry represents a single handoff record in the team's handoff history.
type HandoffEntry struct {
	AgentID   string `json:"agentId"`
	RunID     string `json:"runId"`
	Timestamp string `json:"timestamp"`
	Content   string `json:"content"`
}

// MaxHandoffHistoryEntries bounds the number of entries returned by a bounded history read.
const MaxHandoffHistoryEntries = 100

// --- Task Board ---

// TaskNote represents a note appended to a task.
type TaskNote struct {
	At   string `json:"at"`
	By   string `json:"by"`
	Text string `json:"text"`
}

// TeamTask represents a task on the team's shared task board.
type TeamTask struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Status    string     `json:"status"`    // "todo", "in-progress", "blocked", "done"
	Assignee  string     `json:"assignee"`  // agent ID
	Priority  string     `json:"priority"`  // "P1"-"P5"
	CreatedBy string     `json:"createdBy"` // agent ID
	CreatedAt string     `json:"createdAt"`
	UpdatedAt string     `json:"updatedAt"`
	Notes     []TaskNote `json:"notes,omitempty"`
}

// TeamTaskBoard holds the full task board for a team.
type TeamTaskBoard struct {
	Tasks []TeamTask `json:"tasks"`
}

// --- Knowledge Log ---

// Knowledge writer-kind enum. Closed vocabulary; new kinds require a
// meta-optimization gated work item and a migration plan. The canon contract is
// scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md § kind enum.
const (
	// KnowledgeKindAgentMember is a team member's agent process running
	// under agent-manager. Requires MemberID, TeamID, RunID on attribution.
	KnowledgeKindAgentMember = teamattribution.KindAgentMember
	// KnowledgeKindWriterSkill is a registered writer skill (e.g.
	// report-friction, morning-vision-walk). Requires SourceSkillID and
	// TeamID; MemberID/RunID are populated when invoked from a run.
	KnowledgeKindWriterSkill = teamattribution.KindWriterSkill
	// KnowledgeKindOperatorDirect is a human at the CLI not running under
	// any agent context. No required fields beyond Kind.
	KnowledgeKindOperatorDirect = teamattribution.KindOperatorDirect
	// KnowledgeKindExternal is a non-Vrooli system (webhook, future
	// integration). No required fields beyond Kind.
	KnowledgeKindExternal = teamattribution.KindExternal
	// KnowledgeKindLegacy is set during the cutover on every pre-cutoff entry.
	// The original freeform `by` value is preserved on
	// the entry's CallerNote field. Skipped by ruleActualWriterUndeclared.
	KnowledgeKindLegacy = teamattribution.KindLegacy
	// KnowledgeKindInvestigation is a bug-investigator or root-cause-analysis
	// run reproducing or annotating an existing entry. Requires RunID;
	// treated as read-only relative to topic-flow declarations.
	KnowledgeKindInvestigation = teamattribution.KindInvestigation
)

// KnowledgeKinds enumerates every valid AttributionInfo.Kind value. Used by
// the API handler to reject unknown kinds at write time and by tests
// to assert constant coverage.
var KnowledgeKinds = teamattribution.Kinds

// Spawn-origin enum. Closed vocabulary; informational signal for triage and
// curation (debt-curator joins on this to spot patterns), not a gating field.
// The canon contract is scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md
// § spawn_origin enum.
const (
	// SpawnOriginHeartbeat — run was spawned by prompt-manager's heartbeat
	// scheduler.
	SpawnOriginHeartbeat = teamattribution.SpawnOriginHeartbeat
	// SpawnOriginConversation — an operator starts a conversation with a member.
	SpawnOriginConversation = teamattribution.SpawnOriginConversation
	// SpawnOriginOperatorCLI — run was spawned directly from an operator's
	// terminal.
	SpawnOriginOperatorCLI = teamattribution.SpawnOriginOperatorCLI
	// SpawnOriginSwarmTask — run was spawned as part of a swarm-manager
	// initiative or sub-task.
	SpawnOriginSwarmTask = teamattribution.SpawnOriginSwarmTask
	// SpawnOriginVisionWalk — run was spawned from morning-vision-walk's
	// seeded inbox entries.
	SpawnOriginVisionWalk = teamattribution.SpawnOriginVisionWalk
	// SpawnOriginInvestigation — run was spawned by another run's
	// investigate action.
	SpawnOriginInvestigation = teamattribution.SpawnOriginInvestigation
	// SpawnOriginLegacy — pre-cutoff entry; origin not recorded.
	SpawnOriginLegacy = teamattribution.SpawnOriginLegacy
	// SpawnOriginUnknown — origin could not be determined (e.g., a writer
	// skill invoked outside any run context).
	SpawnOriginUnknown = teamattribution.SpawnOriginUnknown
)

// SpawnOrigins enumerates every valid AttributionInfo.SpawnOrigin value.
// Used by the API handler to reject unknown origins at write time
// and by tests to assert constant coverage.
var SpawnOrigins = teamattribution.SpawnOrigins

// AttributionInfo is the structured-attribution payload carried on every
// post-cutoff knowledge entry. The API handler populates it at write time
// from the X-Vrooli-Attribution HTTP header.
//
// The canon contract is scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md
// § The structured-attribution payload — that doc owns field semantics,
// per-kind required-field rules, and the cryptographic-strengthening path.
//
// Optional pointer fields marshal as JSON null when nil; the canon
// preserves null over omission to keep the on-disk shape uniform across
// kinds (so every legacy entry has the same field set as every live
// entry, with kind-driven nulls rather than missing keys).
type AttributionInfo = teamattribution.Info

// KnowledgeEntry represents a piece of team knowledge persisted across heartbeats.
//
// Identity: every post-cutoff entry carries structured Attribution that the
// API populates from the X-Vrooli-Attribution HTTP header. Caller is a
// derived display string the API computes at write time — never accepted
// as input. CallerNote is optional freeform context. The full contract is
// scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md.
//
// Pre-cutover entries use kind=legacy with the original `by` field value
// preserved on CallerNote. Post-cutover entries with kind=legacy are not
// produced.
type KnowledgeEntry struct {
	ID         string `json:"id"`
	At         string `json:"at"`
	Topic      string `json:"topic"`
	Content    string `json:"content"`
	Source     string `json:"source,omitempty"`
	Supersedes string `json:"supersedes,omitempty"`
	// Caller is the human-readable display label derived at write time
	// from Attribution. Format depends on Attribution.Kind (see
	// scenarios/prompt-manager/docs/internal/RUNTIME_ATTRIBUTION.md § Derived display: caller).
	// Persisted verbatim so list/search reads don't need to parse
	// Attribution. NEVER accepted as input — clients send Attribution and
	// the API derives Caller.
	Caller string `json:"caller"`
	// CallerNote is optional freeform context the writer may attach (debug
	// breadcrumb, retry note, cutover trail). Capped at 256 chars by the
	// API handler. No identity meaning; never read by validators.
	// The cutover preserves the original `by` field's value here on every
	// pre-cutover entry.
	CallerNote string `json:"caller_note,omitempty"`
	// Attribution is the structured truth about who wrote this entry.
	// Always present (post-cutoff and migrated entries alike). The API
	// rejects mutating writes that lack the X-Vrooli-Attribution header
	// or carry a malformed payload.
	Attribution AttributionInfo `json:"attribution"`
	// Closure is derived at read time from the latest closure record for
	// this id; it is set only on listings that include closed entries and is
	// never persisted in the entry body.
	Closure *KnowledgeClosure `json:"closure,omitempty"`
}
