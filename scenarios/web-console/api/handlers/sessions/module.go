// Package sessions is the HTTP-handler home for the sessions domain.
// It exposes the generated Connect-RPC SessionsService (proto schema:
// packages/proto/schemas/web-console/v1/sessions).
package sessions

import (
	"context"
	"log"
	"time"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectx"

	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"
	sessionsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions/sessions_v1connect"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/shared"

	"web-console/internal/errorcontract"
	"web-console/internal/module"
)

type operationIDContextKey struct{}

func WithOperationID(ctx context.Context, operationID string) context.Context {
	return context.WithValue(ctx, operationIDContextKey{}, operationID)
}

func OperationID(ctx context.Context) string {
	value, _ := ctx.Value(operationIDContextKey{}).(string)
	return value
}

// Service is the seam the Connect handler depends on. The concrete
// implementation lives in package main and adapts SessionManager,
// SessionStore, the policy resolver, and the recovery flow.
type Service interface {
	Create(ctx context.Context, in CreateInput) (Session, error)
	List(ctx context.Context) ([]Session, error)
	CountArchived(ctx context.Context) (int, error)
	CountRecoverable(ctx context.Context) (int, error)
	ListArchived(ctx context.Context) ([]ArchivedSession, error)
	RecoveryStatus(ctx context.Context) RecoveryStatus
	Get(ctx context.Context, id string) (Session, error)
	Archive(ctx context.Context, id string) error
	Unarchive(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	GetArchiveRetention(ctx context.Context) (ArchiveRetentionSnapshot, error)
	PruneArchive(ctx context.Context, apply bool) (ArchivePruneResult, error)

	ListRecoverable(ctx context.Context) ([]RecoverableSession, error)
	DismissRecoverable(ctx context.Context, id string) error
	Recover(ctx context.Context, in RecoverInput) (RecoverResult, error)

	GetPolicy(ctx context.Context, id string) (PolicyView, error)
	UpdatePolicy(ctx context.Context, id string, policy Policy) (PolicyView, error)
}

// DelegationMinter mints and stores a short-lived, session-scoped human-owner
// delegation. It returns true only when a usable token was stored, allowing
// callers to try the next credential source only after refusal.
type DelegationMinter func(ctx context.Context, sessionID, rawCredential string) bool

// RemoteService is the server-side federation seam. It returns the same
// transport-neutral session shape as local creation so the generated
// SessionsService remains the single control surface for UI and CLI callers.
// Implementations own Bridge credentials and the binary terminal transport.
type RemoteService interface {
	Create(ctx context.Context, in CreateInput) (Session, error)
	List(ctx context.Context) ([]Session, error)
	Get(ctx context.Context, id string) (Session, error)
}

// Policy is the transport-neutral expiration policy.
type Policy struct {
	Mode     string
	Duration string
}

// RecoveryStatus is the transport-neutral snapshot of startup session recovery.
// Surfaced on List so a client opening the app mid-recovery sees an honest state.
type RecoveryStatus struct {
	InProgress        bool
	Total             int
	Recovered         int
	AwaitingRecovery  int
	Adopted           int
	StartedAtUnixMs   int64
	CompletedAtUnixMs int64
}

// Session mirrors the legacy SessionResponse JSON shape.
type Session struct {
	CreateFingerprint string
	ID                string
	Shell             string
	CreatedAt         string
	Cols              int
	Rows              int
	Backend           string
	SurvivesRestart   bool
	Policy            Policy
	Recovered         bool
	RecoveredFrom     []string
	// Provenance. Origin is the closed-set vocabulary
	// "ui" | "programmatic" | "remote".
	Origin                  string
	Owner                   string
	DisplayLabel            string
	TrackingDegraded        bool
	LaunchMode              string
	ControlMode             string
	NativeOwner             string
	NativeTransport         string
	ProviderVersion         string
	NativeThreadID          string
	LastVerifiedTurnID      string
	ForkedFromNativeSession string
	Target                  *sharedv1.Target
	// Activity is what the session's agent is doing now; live sessions only.
	// Deliberately absent from the idempotency cache: it is never replayable.
	Activity *sessionsv1.SessionActivity
}

type RestoreState string

const (
	RestoreStateReopenable       RestoreState = "reopenable"
	RestoreStateReadOnly         RestoreState = "read_only"
	RestoreStateNothingToRestore RestoreState = "nothing_to_restore"
)

// ArchiveRetentionPolicy is the resolved server policy. Zero values disable
// the corresponding bound; this keeps a fresh installation non-destructive.
type ArchiveRetentionPolicy struct {
	MessageLessAge time.Duration
	AgentHomeAge   time.Duration
	MaxBytes       int64
}

type ArchiveRetentionStats struct {
	EntryCount      int64
	MessageCount    int64
	TranscriptBytes int64
	AgentHomeBytes  int64
	TotalBytes      int64
}

type ArchiveRetentionSnapshot struct {
	Policy ArchiveRetentionPolicy
	Stats  ArchiveRetentionStats
}

type PruneKind string

const (
	PruneAgentHome  PruneKind = "agent_home"
	PruneTranscript PruneKind = "transcript"
	// PruneAgentDaemon stops the per-home agent daemon of an archived or
	// dismissed session. Its Bytes are memory held by the daemon processes, not
	// disk, so they are not part of ArchivePruneResult.ReclaimedBytes.
	PruneAgentDaemon PruneKind = "agent_daemon"
)

type ArchivePruneAction struct {
	SessionID string
	Kind      PruneKind
	Bytes     int64
	Applied   bool
}

// AgentDaemonUsage is what a session's agent daemon holds, or what stopping it
// freed.
type AgentDaemonUsage struct {
	Processes   int
	MemoryBytes int64
}

// AgentDaemonControl owns the per-session agent daemons (a Codex home's app
// server). Stop is idempotent and must only be called for a session that is no
// longer in use.
type AgentDaemonControl interface {
	// Running reports the daemon each session currently holds, keyed by session id.
	Running(ctx context.Context) (map[string]AgentDaemonUsage, error)
	Stop(ctx context.Context, sessionID string) (AgentDaemonUsage, error)
}

type ArchivePruneResult struct {
	DryRun         bool
	Actions        []ArchivePruneAction
	ReclaimedBytes int64
	Before         ArchiveRetentionStats
	After          ArchiveRetentionStats
}

// ArchivedSession is the archive projection for one collapsed reopen lineage.
type ArchivedSession struct {
	LiveSessionID      string
	ID                 string
	ArchivedAt         string
	CreatedAt          string
	AgentType          string
	AgentSessionID     string
	CWD                string
	PaneName           string
	HeaderColor        string
	GroupName          string
	MessageCount       int64
	RestoreState       RestoreState
	RestoreStateReason string
	AgentMissing       bool
	AwaitingRecovery   bool
	// ArchiveNote is why a policy archived the session; empty when manual.
	ArchiveNote string
}

// CreateInput carries the fields a caller may set when creating a session.
// HasPolicy distinguishes "client explicitly set the policy" from
// "client omitted policy → use defaults".
// AgentLaunch is what the operator chose for one launch. The server resolves it
// against the catalog and composes the command; empty fields keep the harness's
// own behaviour.
type AgentLaunch struct {
	AgentID            string
	BusinessAccountID  string
	MaxCredits         int64
	Model              string
	Provider           string
	ContextLimitTokens int64
	ReasoningEffort    string
	StepLimit          int64
}

type CreateInput struct {
	AgentLaunch        *AgentLaunch
	RequestedSessionID string
	RequestFingerprint string
	Shell              string
	Cols               int
	Rows               int
	Backend            string
	Policy             Policy
	HasPolicy          bool
	LaunchCommand      string
	// RestartSummary is local, server-generated context for an explicit source
	// switch. Keep transcript data out of launch metadata and terminal input.
	RestartSummary string `json:"-"`
	// ExecuteLaunchCommand, when true, types LaunchCommand into the new
	// pane's PTY server-side so the command runs exactly once without the
	// client typing it after the WebSocket connects.
	ExecuteLaunchCommand bool
	AgentType            string
	IdempotencyKey       string
	// Provenance. Origin is the closed-set vocabulary
	// "ui" | "programmatic" | "remote"; the empty string normalizes to
	// "programmatic" at Create time.
	Origin       string
	Owner        string
	DisplayLabel string
	TargetID     string
	WorkingDir   string
	// TmuxMouseMode is the creation-time mouse capture choice for persistent
	// sessions. Other backends ignore it.
	TmuxMouseMode        bool
	LaunchMode           string
	LaunchDescriptorJSON string
	BusinessAccountID    string
	// HumanOwnerSubject is the verified human on whose behalf a service caller
	// (agent-manager) is opening this session, carried on the X-Human-Owner-Subject
	// request header. It is a creator-identity LABEL only — web-console never
	// derives authority from it; authority stays with the caller's own verified
	// grant. When set it overrides the service caller's own OwnerSubject for the
	// session's stable-create owner so a tunnel-UI spawn is attributed to the
	// operator, not the service principal. Empty leaves the prior behaviour.
	HumanOwnerSubject string
	// AgentRunIdentityToken is a sensitive child-run credential accepted only on the verified local reserved-create path.
	AgentRunIdentityToken string
	ManagedToolProfile    string
	// HumanOwnerCredentials are request-local credential candidates carried only
	// for a best-effort delegation mint before a new PTY environment is built.
	// They are never persisted, logged, or placed in the agent env; only the
	// derived token reaches the env through the delegation holder. Empty leaves
	// behavior unchanged (no mint).
	HumanOwnerCredentials []string
}

// RecoverInput bundles inputs for the recovery RPC.
type RecoverInput struct {
	startupInterruption time.Time
	ID                  string
	IdempotencyKey      string
	// HumanOwnerCredentials are request-local candidates for a fresh, scoped
	// delegation during recovery. They are used only when the verified human
	// principal matches the persisted source-session owner, and are never stored.
	HumanOwnerCredentials []string
}

// RecoverResult is the result returned by Recover.
type RecoverResult struct {
	OldSessionID    string
	NewSessionID    string
	AgentType       string
	CommandSent     string
	CodexHomeCopied bool
	MessagesCopied  bool
}

// RecoverableSession mirrors the legacy RecoverableSessionResponse.
type RecoverableSession struct {
	LiveSessionID           string
	ID                      string
	Backend                 string
	Shell                   string
	Cols                    int
	Rows                    int
	CreatedAt               string
	OrphanedAt              string
	LastActivityAt          string
	AgentType               string
	AgentSessionID          string
	LaunchCommand           string
	CWD                     string
	LastRolloutPath         string
	Recoverable             bool
	NotRecoverable          string
	PaneName                string
	HeaderColor             string
	GroupName               string
	LaunchMode              string
	ControlMode             string
	NativeOwner             string
	NativeTransport         string
	ProviderVersion         string
	NativeThreadID          string
	LastVerifiedTurnID      string
	ForkedFromNativeSession string
}

// PolicyView mirrors the legacy PolicyResponse: policy with derived
// expiry. HasExpiry encodes the legacy "expires_at/ttl_seconds present"
// signal so the wire schema can stay flat.
type PolicyView struct {
	SessionID  string
	Policy     Policy
	ExpiresAt  string
	TTLSeconds float64
	HasExpiry  bool
}

// Module wires the sessions domain into the API server. delegationMinter is
// optional (nil disables human-owner delegation minting). The mint runs inside
// the Adapter through a pre-spawn hook so the delegation is stored BEFORE the
// session's PTY environment is built; Module installs it on an *Adapter svc
// rather than on the handler, which no longer mints.
func Module(svc Service, logger *log.Logger, delegationMinter DelegationMinter) module.Module {
	if logger == nil {
		logger = log.Default()
	}
	if delegationMinter != nil {
		if adapter, ok := svc.(*Adapter); ok && adapter.DelegationMinter == nil {
			adapter.DelegationMinter = delegationMinter
		}
	}
	handler := NewConnectHandler(Deps{
		Service: svc,
		Logger:  logger,
	})
	connectPath, connectHandler := sessionsconnect.NewSessionsServiceHandler(handler, connect.WithInterceptors(errorcontract.ConnectFailureInterceptor(logger), handler.failureInterceptor()))
	return module.Module{
		Name: "sessions",
		Mount: func(r *mux.Router) {
			connectx.RegisterServices(r, connectx.ServiceMount{Path: connectPath, Handler: connectHandler})
		},
		Endpoints: Endpoints,
	}
}
