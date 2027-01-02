package sessions

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/identity"
	opencodeversion "github.com/vrooli/vrooli/packages/opencode-version"
	sessionsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/web-console/v1/sessions"

	"github.com/vrooli/api-core/nodereach"
	"github.com/vrooli/api-core/scopecatalog"
	"web-console/backends/codex"
	"web-console/internal/backend"
	"web-console/internal/config"
	"web-console/internal/continuity"
	"web-console/internal/events"
	intmetrics "web-console/internal/metrics"
	"web-console/internal/policy"
	intsessions "web-console/internal/sessions"
	"web-console/internal/sessionstore"
	intworkspace "web-console/internal/workspace"
	"web-console/session"
)

// SessionManager is the slice of session.Manager the Adapter depends on.
type SessionManager interface {
	Create(ctx context.Context, shell string, cols, rows uint16, backend backend.ID, policy *policy.Policy) (*session.Session, error)
	CreateWithWorkingDir(ctx context.Context, shell string, cols, rows uint16, backend backend.ID, policy *policy.Policy, workingDir string) (*session.Session, error)
	CreateWithOptions(ctx context.Context, shell string, cols, rows uint16, backend backend.ID, policy *policy.Policy, workingDir string, tmuxMouseMode bool) (*session.Session, error)
	Get(id string) (*session.Session, bool)
	List() []*session.Session
	Delete(ctx context.Context, id string) error
	Archive(ctx context.Context, id string) error
	RecoveryBackend(backend.ID) backend.ID
	ReattachInterrupted(context.Context, sessionstore.Store, sessionstore.Metadata) (bool, error)
	RecoveryProgress() session.RecoveryProgress
}

// ManagedCodexService owns sessions that have no PTY writer. It is optional
// so legacy/test adapters continue to use only SessionManager.
type ManagedCodexService interface {
	Create(context.Context, CreateInput) (Session, error)
	List(context.Context) ([]Session, error)
	Get(context.Context, string) (Session, error)
	Delete(context.Context, string) error
	Archive(context.Context, string) error
}

// ConversationsStore is the minimal seam for moving/clearing conversation
// state during the session lifecycle. The production *ConversationStore
// satisfies it. CopySession carries a recovered session's prior message
// history onto its fresh replacement id so the messages view is not empty
// after reattach.
type ConversationsStore interface {
	DeleteSession(ctx context.Context, id string) error
	CopySession(ctx context.Context, oldID, newID string) error
	HasConversationAfter(ctx context.Context, sessionID string, after time.Time) bool
	CountSessionEvents(ctx context.Context, sessionID string) int64
	SessionEventCounts(context.Context, []string) (map[string]int64, error)
	SessionStorageBytes(ctx context.Context, sessionID string) int64
}

// CodexCheckpoints is the minimal seam for clearing per-source ingestion
// checkpoint state on session deletion. Both the codex byte-offset store and
// the generic agent-transcript checkpoint store (Grok/OpenCode) satisfy it.
type CodexCheckpoints interface {
	DeleteSession(ctx context.Context, id string) error
}

// Adapter is the production Service implementation. It is constructed in
// api/main.go with typed deps — no *Server import — and passed to Module.
type Adapter struct {
	PaneTitles func(context.Context) map[string]string
	// ComposeAgentLaunch applies a launch's settings to its command. The harness
	// descriptor owns how, so a client never rewrites command text.
	ResolveCodingBackup      func(context.Context, CreateInput) (context.Context, CreateInput, error)
	ComposeAgentLaunch       func(ctx context.Context, intent AgentLaunch, command, targetID string) (string, error)
	NativeUsage              func(context.Context, *sessionsv1.ReadNativeUsageRequest) (*sessionsv1.ReadNativeUsageResponse, error)
	NativeThreadState        func(context.Context, *sessionsv1.ReadNativeThreadStateRequest) (*sessionsv1.ReadNativeThreadStateResponse, error)
	recovering               recoveryClaims
	createMu                 sync.Mutex
	creating                 map[string]bool
	Manager                  SessionManager
	ManagedCodex             ManagedCodexService
	Store                    sessionstore.Store
	Idempotency              *intsessions.IdempotencyCache
	Events                   *events.Logger
	Metrics                  *intmetrics.Metrics
	Conversations            ConversationsStore
	CodexCheckpoints         CodexCheckpoints
	AgentCheckpoints         CodexCheckpoints
	Workspace                intworkspace.Store
	ReleaseTranscriptReaders func(string)
	DirectAgentHome          func(agent, command string) session.LocalLaunchEnvironment
	PrepareOpenCode          func(context.Context, string, int) (OpenCodeLaunch, error)
	RecoveryCommandAvailable func(string) bool
	PlanAgentRecovery        func(sessionstore.Metadata) AgentRecovery
	Logger                   *log.Logger
	AgentHistoryPresent      func(sessionstore.Metadata) bool
	ClaudeTrackingDelayed    func(sessionstore.Metadata, time.Time) bool
	InterruptedCodexHistory  func(context.Context) func(sessionstore.Metadata) (string, bool)
	InstalledOpenCodeMajors  func() map[int]bool
	OpenCodeHistory          func(context.Context, []sessionstore.Metadata) map[string]int
	RetentionPolicy          func() ArchiveRetentionPolicy
	AgentHistorySize         func(sessionstore.Metadata) (int64, error)
	PruneAgentHistory        func(sessionstore.Metadata) (int64, error)
	RemoveAgentHomes         func(sessionID string) error
	// AgentDaemons stops the agent daemon a session's home leaves running when
	// the session is archived, dismissed, pruned or deleted.
	AgentDaemons AgentDaemonControl
	Now          func() time.Time
	Remote       RemoteService
	// DelegationMinter, when set, mints and stores a short-lived, session-scoped
	// human-owner delegation for a verified-human create or owner-matched
	// recovery. The adapter invokes it through a pre-spawn hook after the fresh
	// session id is known and before the PTY environment is built. rawCredential
	// is request-local and never persisted here. Best-effort: it must never fail
	// or block session creation. A nil minter leaves behavior unchanged.
	DelegationMinter         DelegationMinter
	PreparePaidCodingSession func(context.Context, string, string, string, int64) (func(string), func(), error)
	RemovePaidCodingSession  func(sessionID string)
	LifecycleLedger          continuity.Ledger
	ContinuityCatalog        interface {
		EnqueueTombstone(context.Context, string) error
		List(context.Context, string, int) ([]continuity.CatalogRecord, bool, error)
		ListArchiveOnly(context.Context) ([]continuity.CatalogRecord, error)
	}
}

func (a *Adapter) logger() *log.Logger {
	if a.Logger != nil {
		return a.Logger
	}
	return log.Default()
}

func (a *Adapter) updateCatalogLifecycle(ctx context.Context, sessionID string, state continuity.State) error {
	if a.ContinuityCatalog == nil {
		return nil
	}
	catalog, ok := a.ContinuityCatalog.(continuity.LifecycleCatalog)
	if !ok {
		return nil
	}
	if err := catalog.UpdateLifecycleState(ctx, sessionID, state); err != nil {
		return fmt.Errorf("update continuity catalog for %s: %w", sanitizeID(sessionID), err)
	}
	return nil
}

func verifiedAgentManager(p identity.Principal) bool {
	return p.IsVerified() && p.Kind == identity.ActorService && p.Source == identity.SourceScenarioAuthenticator && p.Subject == "agent-manager"
}

// The stored creator also owns any browser approval for this conversation.
// Only Agent Manager can attribute a new session to its verified human caller.
func sessionCreator(p identity.Principal, human string) string {
	if subject := strings.TrimSpace(human); subject != "" && verifiedAgentManager(p) {
		return subject
	}
	return p.OwnerSubject()
}

func sameVerifiedHumanOwner(ctx context.Context, owner string) bool {
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !principal.IsHuman() || principal.ExpiresAt.IsZero() || !time.Now().Before(principal.ExpiresAt) {
		return false
	}
	owner = strings.TrimSpace(owner)
	return owner != "" && principal.OwnerSubject() == owner
}

func withDelegationPreSpawn(ctx context.Context, minter DelegationMinter, credentials []string) context.Context {
	if minter == nil || len(credentials) == 0 {
		return ctx
	}
	// Copy the request-local candidates so the hook cannot observe later caller
	// mutation. These values are never stored in session metadata or a durable
	// receipt.
	credentials = append([]string(nil), credentials...)
	return session.WithPreSpawnHook(ctx, func(sessionID string) {
		if sessionID == "" {
			return
		}
		for _, credential := range credentials {
			if credential = strings.TrimSpace(credential); credential != "" && minter(ctx, sessionID, credential) {
				// Prefer the first accepted credential (account bearer before the
				// Cloudflare fallback); a later candidate must not replace it.
				return
			}
		}
	})
}

func (a *Adapter) beginLifecycleReceipt(ctx context.Context, command, sessionID string, from, to continuity.State) (continuity.Receipt, bool, error) {
	if err := continuity.ValidateState(from); err != nil {
		return continuity.Receipt{}, false, fmt.Errorf("invalid lifecycle receipt prior state: %w", err)
	}
	if err := continuity.ValidateState(to); err != nil {
		return continuity.Receipt{}, false, fmt.Errorf("invalid lifecycle receipt resulting state: %w", err)
	}
	if a.LifecycleLedger == nil {
		return continuity.Receipt{}, false, nil
	}
	op := lifecycleOperationID(ctx, command, sessionID)
	receipt, err := a.LifecycleLedger.Put(ctx, continuity.Receipt{OperationID: op, SessionID: sessionID, ActorKind: "operator", Command: command, FromState: from, ToState: to, ReasonCode: command, Status: "pending", CreatedAt: time.Now().UTC()})
	if err != nil {
		if a.Metrics != nil {
			a.Metrics.ContinuityFailures.Add(1)
		}
		return continuity.Receipt{}, false, err
	}
	// Put can return another caller's existing row after a concurrent insert.
	if err := checkLifecycleIntent(receipt, command, sessionID); err != nil {
		return continuity.Receipt{}, false, err
	}
	if a.Metrics != nil {
		a.Metrics.ContinuityReceipts.Add(1)
	}
	// A recorded failure is not a verdict on every future attempt. The web UI
	// derives this operation id from the session id alone, so replaying a
	// failure here made the operator's Close button permanently dead for that
	// session — one refusal, then the same refusal forever, with no way to ask
	// again. Reopening lets this attempt run and record its own outcome, the
	// way catalog reconciliation already retries its failed receipts.
	if receipt.Status == "failed" {
		retryable, ok := a.LifecycleLedger.(continuity.RetryableLedger)
		if !ok {
			return receipt, true, nil
		}
		reopened, reopenErr := retryable.Reopen(ctx, op)
		if reopenErr != nil {
			return continuity.Receipt{}, false, fmt.Errorf("reopen failed %s receipt %q: %w", command, op, reopenErr)
		}
		receipt = reopened
	}
	return receipt, receipt.Status != "pending", nil
}

func lifecycleOperationID(ctx context.Context, command, sessionID string) string {
	op := OperationID(ctx)
	if op == "" {
		op = "web-console:" + command + ":" + sessionID
	}
	return op
}

func checkLifecycleIntent(receipt continuity.Receipt, command, sessionID string) error {
	if receipt.SessionID != sessionID || receipt.Command != command {
		return ErrIdempotencyConflict
	}
	return nil
}

// A failed attempt may retry the same intent. A pending receipt still fences
// duplicate work, and only a matching success may supply a replacement ID.
func (a *Adapter) lifecycleReplay(ctx context.Context, command, sessionID string) (continuity.Receipt, bool, error) {
	if a.LifecycleLedger == nil {
		return continuity.Receipt{}, false, nil
	}
	receipt, err := a.LifecycleLedger.Get(ctx, lifecycleOperationID(ctx, command, sessionID))
	if errors.Is(err, sql.ErrNoRows) {
		return continuity.Receipt{}, false, nil
	}
	if err != nil {
		return continuity.Receipt{}, true, fmt.Errorf("read %s receipt: %v: %w", command, err, ErrInternal)
	}
	if err := checkLifecycleIntent(receipt, command, sessionID); err != nil {
		return continuity.Receipt{}, true, err
	}
	if receipt.Status == "failed" {
		return continuity.Receipt{}, false, nil
	}
	return receipt, true, replayLifecycleResult(receipt, command)
}

func (a *Adapter) replayRecoverReceipt(ctx context.Context, oldID string) (RecoverResult, bool, error) {
	receipt, replay, err := a.lifecycleReplay(ctx, "recover", oldID)
	if !replay || err != nil {
		return RecoverResult{}, replay, err
	}
	if receipt.ActorID == "" {
		return RecoverResult{}, true, fmt.Errorf("recover operation %q has no replacement session: %w", receipt.OperationID, ErrFailedPrecondition)
	}
	return RecoverResult{OldSessionID: oldID, NewSessionID: receipt.ActorID}, true, nil
}

func (a *Adapter) finishLifecycleReceipt(ctx context.Context, receipt continuity.Receipt, command string, operationErr error) error {
	if a.LifecycleLedger == nil || receipt.OperationID == "" {
		return nil
	}
	status, code := "succeeded", ""
	if operationErr != nil {
		status, code = "failed", failureContract(operationErr, "sessions."+command, false).Code
	}
	_, err := a.LifecycleLedger.Complete(ctx, receipt.OperationID, status, code, time.Now().UTC())
	if a.Metrics != nil {
		if err != nil || operationErr != nil {
			a.Metrics.ContinuityFailures.Add(1)
		}
	}
	return err
}

// Native and remote operators can change the visible inventory without
// emitting a PTY event. Notify readers only after the change is visible.
func (a *Adapter) inventoryChanged(id string) {
	if a.Events != nil {
		a.Events.Emit(events.WorkspaceLayoutUpdated, id, nil)
	}
}

func (a *Adapter) finishLifecycleResult(ctx context.Context, receipt continuity.Receipt, operationErr error, command string) error {
	if finishErr := a.finishLifecycleReceipt(ctx, receipt, command, operationErr); finishErr != nil {
		completionErr := fmt.Errorf("complete %s receipt: %v: %w", command, finishErr, ErrInternal)
		if operationErr != nil {
			return errors.Join(operationErr, completionErr)
		}
		return completionErr
	}
	return operationErr
}

func replayLifecycleResult(receipt continuity.Receipt, command string) error {
	switch receipt.Status {
	case "succeeded":
		return nil
	case "failed":
		message := fmt.Sprintf("%s operation %q previously failed", command, receipt.OperationID)
		if receipt.ErrorCode != "" {
			message += ": " + receipt.ErrorCode
		}
		return fmt.Errorf("%s: %w", message, ErrFailedPrecondition)
	default:
		return fmt.Errorf("%s operation %q has unresolved status %q: %w", command, receipt.OperationID, receipt.Status, ErrFailedPrecondition)
	}
}

// recordLifecycleFailure makes a rejected lifecycle command observable too.
// A failed precondition does not change the source state, but it still needs a
// durable, idempotent result so an operator can distinguish a safe refusal
// from an unrecorded or interrupted request.
func (a *Adapter) recordLifecycleFailure(ctx context.Context, command, sessionID string, from, to continuity.State, operationErr error) error {
	if a.LifecycleLedger == nil {
		return operationErr
	}
	receipt, replay, err := a.beginLifecycleReceipt(ctx, command, sessionID, from, to)
	if err != nil {
		return errors.Join(operationErr, fmt.Errorf("record %s refusal: %w", command, err))
	}
	if replay {
		return operationErr
	}
	if err := a.finishLifecycleReceipt(ctx, receipt, command, operationErr); err != nil {
		return errors.Join(operationErr, fmt.Errorf("complete %s refusal receipt: %w", command, err))
	}
	return operationErr
}

func lifecycleStateForMetadata(meta sessionstore.Metadata) continuity.State {
	if !meta.ArchivedAt.IsZero() {
		return continuity.StateArchived
	}
	if meta.Status == sessionstore.StatusAwaitingRecovery {
		return continuity.StateRecoverable
	}
	return continuity.StateLive
}

// -----------------------------------------------------------------------------
// CRUD
// -----------------------------------------------------------------------------

func (a *Adapter) Create(ctx context.Context, in CreateInput) (Session, error) {
	if a.ResolveCodingBackup != nil {
		var err error
		ctx, in, err = a.ResolveCodingBackup(ctx, in)
		if err != nil {
			return Session{}, err
		}
	}
	if in.AgentLaunch != nil {
		launch := *in.AgentLaunch
		launch.BusinessAccountID = strings.TrimSpace(in.BusinessAccountID)
		in.AgentLaunch = &launch
		if a.ComposeAgentLaunch == nil {
			return Session{}, fmt.Errorf("%w: agent launch settings are unavailable", ErrFailedPrecondition)
		}
		composed, err := a.ComposeAgentLaunch(ctx, *in.AgentLaunch, in.LaunchCommand, in.TargetID)
		if err != nil {
			return Session{}, err
		}
		in.LaunchCommand = composed
	}
	in.BusinessAccountID = strings.TrimSpace(in.BusinessAccountID)
	var paidBindingSessionID string
	paidBindingCommitted := false
	if in.BusinessAccountID != "" {
		if in.AgentLaunch == nil || in.AgentLaunch.Provider != "vrooli-credits" || !in.ExecuteLaunchCommand || in.TargetID != "" && in.TargetID != "local" || in.RequestedSessionID != "" || in.LaunchMode != "" {
			return Session{}, fmt.Errorf("%w: paid inference requires an explicit local credits selection", ErrFailedPrecondition)
		}
		if a.PreparePaidCodingSession == nil || a.RemovePaidCodingSession == nil {
			return Session{}, fmt.Errorf("%w: account-bound paid inference is unavailable", ErrFailedPrecondition)
		}
		register, revoke, err := a.PreparePaidCodingSession(ctx, in.BusinessAccountID, in.AgentLaunch.AgentID, in.AgentLaunch.Model, in.AgentLaunch.MaxCredits)
		if err != nil {
			return Session{}, fmt.Errorf("prepare paid coding session: %v: %w", err, ErrFailedPrecondition)
		}
		ctx = session.ChainPreSpawnHook(ctx, func(sessionID string) {
			if sessionID == "" {
				return
			}
			register(sessionID)
			paidBindingSessionID = sessionID
		})
		defer func() {
			if !paidBindingCommitted {
				if paidBindingSessionID != "" {
					a.RemovePaidCodingSession(paidBindingSessionID)
				} else {
					revoke()
				}
			}
		}()
	}
	if principal, ok := identity.PrincipalFromContext(ctx); ok {
		in.Owner = sessionCreator(principal, in.HumanOwnerSubject)
	} else if status, ok := identity.StatusFromContext(ctx); ok {
		in.Owner = ""
		// A normal UI terminal can start without an owner, as it already does
		// when no proof is presented. Failed proof never supplies the owner or
		// stable-create identity. Reserved and programmatic creates retain their
		// verified-owner boundary.
		ordinaryUICreate := in.Origin == "ui" && in.RequestedSessionID == "" && in.AgentRunIdentityToken == ""
		if status.FailureClass != "" && status.FailureClass != identity.FailureMissing && !ordinaryUICreate {
			return Session{}, fmt.Errorf("verified session owner required: %s: %w", status.FailureClass, ErrFailedPrecondition)
		}
	}
	if err := validateAgentRunIdentityCreate(ctx, in); err != nil {
		return Session{}, err
	}
	if in.ManagedToolProfile != "" {
		descriptor, err := sessionstore.ParseLaunchDescriptor(in.LaunchDescriptorJSON)
		if in.ManagedToolProfile != sessionstore.ManagedToolProfileResearchReview || err != nil ||
			descriptor.ControlsVersion != 1 || !descriptor.NetworkAccessDisabled || !reservedCodexIdentityCreate(in) || in.HumanOwnerSubject != "" {
			return Session{}, fmt.Errorf("%w: managed tool profile requires the reserved network-denied Codex owner launch", ErrFailedPrecondition)
		}
	}
	fingerprint := createFingerprint(in)
	if in.RequestFingerprint != "" {
		fingerprint = in.RequestFingerprint
	}
	reservedNativeCreate := reservedCodexIdentityCreate(in)
	if in.RequestedSessionID != "" {
		if _, err := uuid.Parse(in.RequestedSessionID); err != nil {
			return Session{}, fmt.Errorf("%w: requested session id must be a UUID", ErrInvalidArgument)
		}
		if a.Store == nil || in.TargetID != "" && in.TargetID != "local" || hasNativeLaunchIntent(in) && !reservedNativeCreate || in.ExecuteLaunchCommand {
			return Session{}, fmt.Errorf("%w: reserved creation requires local durable terminal and client launch", ErrFailedPrecondition)
		}
		a.createMu.Lock()
		if a.creating == nil {
			a.creating = map[string]bool{}
		}
		if a.creating[in.RequestedSessionID] {
			a.createMu.Unlock()
			return Session{}, fmt.Errorf("%w: reserved creation is in progress", ErrFailedPrecondition)
		}
		a.creating[in.RequestedSessionID] = true
		a.createMu.Unlock()
		defer func() { a.createMu.Lock(); delete(a.creating, in.RequestedSessionID); a.createMu.Unlock() }()
		existing, err := a.Store.Get(ctx, in.RequestedSessionID)
		if err == nil {
			if existing.CreateFingerprint != fingerprint || existing.Owner != in.Owner {
				return Session{}, fmt.Errorf("%w: reserved identity belongs to different request or owner", ErrIdempotencyConflict)
			}
			if existing.Status != sessionstore.StatusLive {
				return Session{}, fmt.Errorf("%w: reserved session is not live; recover the existing identity", ErrFailedPrecondition)
			}
			return a.Get(ctx, in.RequestedSessionID)
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return Session{}, fmt.Errorf("%w: read reserved session: %v", ErrInternal, err)
		}
	}
	descriptorJSON := strings.TrimSpace(in.LaunchDescriptorJSON)
	if descriptorJSON == "" && in.LaunchMode != "" {
		raw, _ := json.Marshal(map[string]string{"agent": in.AgentType, "launchMode": in.LaunchMode})
		descriptorJSON = string(raw)
	}
	descriptor, descriptorErr := sessionstore.ParseLaunchDescriptor(descriptorJSON)
	if descriptorErr != nil {
		return Session{}, fmt.Errorf("%w: %s", ErrInvalidArgument, descriptorErr)
	}
	if in.LaunchMode != "" && in.LaunchMode != descriptor.LaunchMode {
		return Session{}, fmt.Errorf("%w: launch mode does not match launch descriptor", ErrInvalidArgument)
	}
	if in.LaunchMode == string(sessionstore.LaunchModeCodexAppServer) || descriptor.LaunchMode == string(sessionstore.LaunchModeCodexAppServer) {
		if in.AgentRunIdentityToken != "" {
			if !putSessionRunIdentity(in.RequestedSessionID, in.AgentRunIdentityToken) {
				return Session{}, fmt.Errorf("%w: child identity already staged for reserved session", ErrFailedPrecondition)
			}
			defer deleteSessionRunIdentity(in.RequestedSessionID)
		}
		if a.ManagedCodex == nil {
			return Session{}, fmt.Errorf("%w: Codex app-server managed owner is not configured", session.ErrBackendUnavailable)
		}
		created, err := a.ManagedCodex.Create(ctx, in)
		if err != nil {
			return Session{}, mapCreateError(err)
		}
		if in.IdempotencyKey != "" && a.Idempotency != nil {
			cached := handlerSessionToResponse(created)
			cached.Fingerprint = fingerprint
			a.Idempotency.Set(in.IdempotencyKey, cached)
		}
		a.inventoryChanged(created.ID)
		return created, nil
	}
	if in.IdempotencyKey != "" && a.Idempotency != nil {
		if cached, ok := a.Idempotency.Get(in.IdempotencyKey); ok {
			if cached.Fingerprint != "" && cached.Fingerprint != fingerprint {
				return Session{}, fmt.Errorf("%w: %s", ErrIdempotencyConflict, in.IdempotencyKey)
			}
			a.logger().Printf("create-session: idempotency hit for key %q, returning cached session %s", in.IdempotencyKey, cached.ID)
			return responseToHandlerSession(cached), nil
		}
	}
	if targetID := strings.TrimSpace(in.TargetID); targetID != "" && targetID != "local" {
		if a.Remote == nil {
			return Session{}, fmt.Errorf("%w: remote session service is not configured", ErrRemoteUnavailable)
		}
		created, err := a.Remote.Create(ctx, in)
		if err != nil {
			// Remote creation crosses the browser-facing error boundary just like
			// local creation. Keep Bridge/nodereach details out of the Connect
			// response and preserve the actionable scope/recovery classification.
			return Session{}, mapCreateError(err)
		}
		if a.Store != nil && (in.LaunchCommand != "" || in.AgentType != "") {
			agentType := intsessions.NormalizeAgentType(in.AgentType)
			if err := a.Store.UpdateAgentInfo(ctx, created.ID, sessionstore.AgentInfo{AgentType: agentType, LaunchCommand: in.LaunchCommand}); err != nil {
				return Session{}, fmt.Errorf("persist remote session metadata for %q: %v: %w", sanitizeID(created.ID), err, ErrInternal)
			}
		}
		if in.IdempotencyKey != "" && a.Idempotency != nil {
			cached := handlerSessionToResponse(created)
			cached.Fingerprint = fingerprint
			a.Idempotency.Set(in.IdempotencyKey, cached)
		}
		a.inventoryChanged(created.ID)
		return created, nil
	}

	// A session's policy is fixed at creation. This block only chooses the
	// default a creator left unset: an explicit choice always wins.
	origin := intsessions.NormalizeOrigin(in.Origin)
	policyPtr, err := resolveCreatePolicy(in, origin)
	if err != nil {
		return Session{}, err
	}

	// Under a routed test lease, force a disposable shape: standard backend
	// (no tmux pane on the operator's shared server, cannot be re-adopted by
	// recovery) and a short expiry so a leaked session reaps itself. See
	// testmode.go.
	bid, policyPtr := applyTestLeaseShape(ctx, backend.ID(in.Backend), policyPtr)

	// Best-effort human-owner delegation: for a plain-terminal local create with
	// candidate human credentials, install a create-scoped pre-spawn hook so the
	// delegation is minted and stored BEFORE the PTY environment is built. This
	// is the ordering fix — minting after Create returned left the env builder
	// with nothing, so the launched agent forwarded no delegation. The mint only
	// talks to scenario-authenticator (never agent-manager) and can never fail
	// the create. The reserved-creation path (RequestedSessionID) is excluded: it
	// rejects ExecuteLaunchCommand and is not the human-spawn launcher path.
	if in.RequestedSessionID == "" {
		ctx = withDelegationPreSpawn(ctx, a.DelegationMinter, in.HumanOwnerCredentials)
	}

	// Persist the original model selection, never the process environment.
	terminalCommand := in.LaunchCommand
	if in.RestartSummary != "" {
		if !in.ExecuteLaunchCommand || in.TargetID != "local" || in.AgentLaunch == nil {
			return Session{}, fmt.Errorf("%w: backup context requires a local agent launch", ErrInvalidArgument)
		}
		summary := strings.ToValidUTF8(strings.ReplaceAll(in.RestartSummary, "\x00", "�"), "�")
		ctx = session.WithLocalLaunchEnvironment(ctx, func(string) map[string]string {
			return map[string]string{"WC_RESTART_SUMMARY": summary}
		})
	}
	var openCode OpenCodeLaunch
	if a.PrepareOpenCode != nil && in.ExecuteLaunchCommand && in.AgentType == "opencode" && (in.TargetID == "" || in.TargetID == "local") && in.BusinessAccountID == "" {
		prepared, prepareErr := a.PrepareOpenCode(ctx, in.LaunchCommand, 0)
		if prepareErr != nil {
			return Session{}, prepareErr
		}
		openCode = prepared
		terminalCommand = prepared.Command
		ctx = prepared.withExecutable(ctx)
		if prepared.Environment != nil {
			ctx = session.WithLocalLaunchEnvironment(ctx, prepared.Environment)
		}
	}
	if in.ExecuteLaunchCommand && a.DirectAgentHome != nil {
		if build := a.DirectAgentHome(in.AgentType, in.LaunchCommand); build != nil {
			ctx = session.WithLocalLaunchEnvironment(ctx, build)
		}
	}

	if in.AgentRunIdentityToken != "" {
		if !putSessionRunIdentity(in.RequestedSessionID, in.AgentRunIdentityToken) {
			return Session{}, fmt.Errorf("%w: child identity already staged for reserved session", ErrFailedPrecondition)
		}
		defer deleteSessionRunIdentity(in.RequestedSessionID)
	}
	if in.ExecuteLaunchCommand && (in.TargetID == "" || in.TargetID == "local") && in.AgentType == "claude" {
		ctx, terminalCommand = prepareTerminalCommand(ctx, in.Shell, terminalCommand)
	}
	var sess *session.Session
	if in.RequestedSessionID != "" {
		manager, ok := a.Manager.(interface {
			CreateWithIdentity(context.Context, string, uint16, uint16, backend.ID, *policy.Policy, string, bool, sessionstore.Metadata) (*session.Session, error)
		})
		if !ok {
			return Session{}, fmt.Errorf("%w: reserved session creation unsupported", ErrFailedPrecondition)
		}
		sess, err = manager.CreateWithIdentity(ctx, in.Shell, uint16(in.Cols), uint16(in.Rows), bid, policyPtr, in.WorkingDir, in.TmuxMouseMode, sessionstore.Metadata{ID: in.RequestedSessionID, CreateFingerprint: fingerprint, Origin: intsessions.NormalizeOrigin(in.Origin), Owner: in.Owner, DisplayLabel: in.DisplayLabel})
	} else {
		sess, err = a.Manager.CreateWithOptions(ctx, in.Shell, uint16(in.Cols), uint16(in.Rows), bid, policyPtr, in.WorkingDir, in.TmuxMouseMode)
	}
	if err != nil {
		return Session{}, mapCreateError(err)
	}

	// The manager resolves an empty workingDir to the server's launch directory
	// and persists it. Repeat that resolution here: this adapter-owned Save must
	// not overwrite the manager's row with an empty CWD, because CWD is half of
	// the key that lets a watcher attribute an agent's native transcript.
	launchDir := strings.TrimSpace(in.WorkingDir)
	if launchDir == "" {
		launchDir = config.ResolveWorkingDir()
	}
	if a.Store != nil {
		if err := a.Store.Save(ctx, sessionstore.Metadata{
			ID:                sess.ID,
			Backend:           sess.Backend,
			Shell:             sess.Shell,
			Cols:              sess.Cols,
			Rows:              sess.Rows,
			Policy:            sess.GetPolicy(),
			Created:           sess.CreatedAt,
			Detached:          sess.Backend == backend.Persistent,
			CWD:               launchDir,
			CreateFingerprint: fingerprint,
			BusinessAccountID: in.BusinessAccountID,
			Origin:            origin, Owner: in.Owner, DisplayLabel: in.DisplayLabel,
		}); err != nil {
			return a.failCreateAfterPersistenceError(ctx, sess.ID, err)
		}
	}

	if a.Store != nil && (in.LaunchCommand != "" || in.AgentType != "" || in.LaunchMode != "" || descriptorJSON != "") {
		agentType := intsessions.NormalizeAgentType(in.AgentType)
		launchMode := sessionstore.LaunchModeTerminalPTY
		controlMode := sessionstore.ControlModeTranscriptOnly
		if err := a.Store.UpdateAgentInfo(ctx, sess.ID, sessionstore.AgentInfo{
			AgentType:            agentType,
			AgentSessionID:       openCode.SessionID,
			ProviderVersion:      openCode.Version,
			LaunchCommand:        in.LaunchCommand,
			LaunchMode:           launchMode,
			ControlMode:          controlMode,
			LaunchDescriptorJSON: descriptorJSON,
		}); err != nil {
			return a.failCreateAfterPersistenceError(ctx, sess.ID, err)
		}
	}

	// Provenance: an origin-less create can only be programmatic (every
	// first-party UI client sets origin explicitly), so normalize before we
	// persist and echo it back.
	owner, displayLabel := in.Owner, in.DisplayLabel
	if isTestLease(ctx) {
		// Stamp test provenance so a leaked session is identifiable and
		// bulk-removable rather than indistinguishable from an operator tab.
		owner, displayLabel = testSessionOwner, testSessionLabel
	}
	if a.Store != nil {
		if err := a.Store.SetProvenance(ctx, sess.ID, origin, owner, displayLabel); err != nil {
			return a.failCreateAfterPersistenceError(ctx, sess.ID, err)
		}
	}

	// Commands use keystroke semantics: a newline inside bracketed paste is
	// literal text in Bash and does not submit the command. Clipboard input
	// keeps paste semantics. A requested launch must reach the PTY before
	// we publish a pane or remember a successful idempotency receipt.
	if in.ExecuteLaunchCommand && in.LaunchCommand != "" {
		if in.RestartSummary != "" {
			terminalCommand = restartCommand(sess.Shell, terminalCommand, in.AgentType, openCode)
		} else {
			terminalCommand = openCode.forShell(sess.Shell, terminalCommand)
		}
		if err := sess.SendInput(session.InputText(terminalSubmission(sess.Shell, terminalCommand+"\n")).WithSource("launch")); err != nil {
			// A backend error may contain the submitted command or its arguments.
			a.logger().Printf("create-session[%s]: terminal rejected launch input (%T)", sanitizeID(sess.ID), err)
			return a.rollbackCreate(ctx, sess.ID, errLaunchDelivery)
		}
	}

	a.Events.Emit(events.SessionCreated, sess.ID, map[string]string{
		"shell":   sess.Shell,
		"cols":    fmt.Sprintf("%d", sess.Cols),
		"rows":    fmt.Sprintf("%d", sess.Rows),
		"backend": string(sess.Backend),
		"origin":  string(origin),
		"owner":   in.Owner,
		"label":   in.DisplayLabel,
		"agent":   string(intsessions.NormalizeAgentType(in.AgentType)),
	})
	a.Metrics.SessionsCreated.Add(1)
	a.Metrics.ActiveSessions.Add(1)

	resp := intsessions.FromSession(sess)
	resp.Origin = string(origin)
	resp.Owner = in.Owner
	resp.DisplayLabel = in.DisplayLabel
	if in.IdempotencyKey != "" && a.Idempotency != nil {
		resp.Fingerprint = fingerprint
		a.Idempotency.Set(in.IdempotencyKey, resp)
	}
	created := responseToHandlerSession(resp)
	created.CreateFingerprint = fingerprint
	paidBindingCommitted = true
	return created, nil
}

// resolveCreatePolicy picks the policy a new session starts under. A creator's
// explicit choice always wins. Otherwise a machine-started agent session starts
// under the idle policy, and everything else keeps the never-expire default.
//
// Idle is only assigned where it can actually fire: the sweeper decides idleness
// from the agent's work record, so a programmatic bare shell — which has none —
// would sit under a policy that could never archive it.
//
// The result is persisted with the session, so a later change to these defaults
// never rewrites a session that already started.
func resolveCreatePolicy(in CreateInput, origin sessionstore.Origin) (*policy.Policy, error) {
	if in.HasPolicy {
		p := policy.Policy{
			Mode:     policy.Mode(in.Policy.Mode),
			Duration: in.Policy.Duration,
		}
		if err := policy.Validate(p); err != nil {
			return nil, fmt.Errorf("%w: %s", ErrInvalidArgument, err.Error())
		}
		return &p, nil
	}
	if origin == sessionstore.OriginProgrammatic && intsessions.NormalizeAgentType(in.AgentType) != sessionstore.AgentNone {
		p := policy.ProgrammaticDefault()
		return &p, nil
	}
	return nil, nil
}

// failCreateAfterPersistenceError makes a partially persisted create
// fail-closed. The runtime and its base metadata row were created before the
// adapter could persist the richer identity fields; returning success here
// would expose an untracked pane to recovery and reconciliation.
func (a *Adapter) failCreateAfterPersistenceError(ctx context.Context, sessionID string, persistErr error) (Session, error) {
	return a.rollbackCreate(ctx, sessionID, fmt.Errorf("persist session metadata for %q: %v", sanitizeID(sessionID), persistErr))
}

// Only the newly allocated replacement belongs to this rollback. In
// particular, retain the original transcript, reader checkpoints and home.
// Restore workspace pointers before removing the replacement metadata.
func (a *Adapter) rollbackRecovery(parent context.Context, oldID, id string, paneMoved, roleMoved bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(parent), 5*time.Second)
	defer cancel()
	if err := a.Manager.Delete(ctx, id); err != nil {
		return fmt.Errorf("stop incomplete recovery: %w", err)
	}
	if roleMoved {
		if err := a.Workspace.ReassignRoleSession(ctx, id, oldID); err != nil {
			return fmt.Errorf("restore workspace role: %w", err)
		}
	}
	if paneMoved {
		if err := a.Workspace.ReassignPane(ctx, id, oldID); err != nil {
			return fmt.Errorf("restore workspace pane: %w", err)
		}
	}
	if a.ReleaseTranscriptReaders != nil {
		a.ReleaseTranscriptReaders(id)
	}
	var cleanup []error
	if a.Conversations != nil {
		cleanup = append(cleanup, a.Conversations.DeleteSession(ctx, id))
	}
	if a.CodexCheckpoints != nil {
		cleanup = append(cleanup, a.CodexCheckpoints.DeleteSession(ctx, id))
	}
	if a.AgentCheckpoints != nil {
		cleanup = append(cleanup, a.AgentCheckpoints.DeleteSession(ctx, id))
	}
	if a.RemoveAgentHomes != nil {
		cleanup = append(cleanup, a.RemoveAgentHomes(id))
	}
	cleanup = append(cleanup, a.Store.Delete(ctx, id))
	if err := errors.Join(cleanup...); err != nil {
		return fmt.Errorf("remove incomplete recovery: %w", err)
	}
	return nil
}

// rollbackCreate owns only the newly allocated runtime and its incomplete
// metadata. A disconnected caller must not leave a phantom recoverable pane.
func (a *Adapter) rollbackCreate(ctx context.Context, sessionID string, cause error) (Session, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	cleanupErrs := []error{cause}
	if a.Manager != nil {
		if err := a.Manager.Delete(ctx, sessionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("terminate partially created session %q: %w", sanitizeID(sessionID), err))
		}
	}
	if a.Store != nil {
		if err := a.Store.Delete(ctx, sessionID); err != nil {
			cleanupErrs = append(cleanupErrs, fmt.Errorf("remove partially persisted session %q: %w", sanitizeID(sessionID), err))
		}
	}
	return Session{}, fmt.Errorf("create session failed closed: %w", errors.Join(cleanupErrs...))
}

// Only carry browser drafts along explicit, unambiguous recovery edges.
func recoveryAncestors(id string, sessions map[string]sessionstore.Metadata, predecessors map[string]string) []string {
	current := sessions[id]
	if current.AgentSessionID == "" {
		return nil
	}
	var ids []string
	seen := map[string]bool{id: true}
	for prev := predecessors[id]; prev != ""; prev = predecessors[prev] {
		if seen[prev] {
			return nil
		}
		old := sessions[prev]
		if !old.RecoveredAs(current) {
			break
		}
		current = old
		seen[prev] = true
		ids = append(ids, prev)
	}
	return ids
}

func (a *Adapter) List(ctx context.Context) ([]Session, error) {
	live := a.Manager.List()
	// The store is the source of truth for provenance (origin/owner/label);
	// the in-memory session carries only PTY/terminal state. Merge one store
	// read into the live list rather than reading per-session.
	provenance := a.provenanceByID(ctx)
	predecessors := make(map[string]string)
	for _, meta := range provenance {
		if meta.RecoveredInto != "" {
			if _, duplicate := predecessors[meta.RecoveredInto]; duplicate {
				// Ambiguous history must never select a draft by map order.
				predecessors[meta.RecoveredInto] = ""
			} else {
				predecessors[meta.RecoveredInto] = meta.ID
			}
		}
	}
	titles := sync.OnceValue(func() map[string]string {
		if a.PaneTitles == nil {
			return nil
		}
		return a.PaneTitles(ctx)
	})
	out := make([]Session, 0, len(live))
	for _, sess := range live {
		// Remote sessions share the local manager for lifecycle and terminal
		// state, but Remote.List owns their public projection (including target
		// identity). Emitting the manager row here as well produced a second,
		// targetless copy of every remote session in the workspace response.
		if sess.Backend == backend.Remote {
			continue
		}
		s := responseToHandlerSession(intsessions.FromSession(sess))
		if p, ok := provenance[s.ID]; ok {
			if !p.ArchivedAt.IsZero() {
				continue
			}
			s.Origin, s.Owner, s.DisplayLabel = string(p.Origin), p.Owner, p.DisplayLabel
			s.LaunchMode, s.ControlMode = string(p.LaunchMode), string(p.ControlMode)
			s.NativeOwner, s.NativeTransport, s.ProviderVersion = p.NativeOwner, p.NativeTransport, p.ProviderVersion
			s.NativeThreadID, s.LastVerifiedTurnID, s.ForkedFromNativeSession = p.NativeThreadID, p.LastVerifiedTurnID, p.ForkedFromNativeSession
		}
		s.RecoveredFrom = recoveryAncestors(s.ID, provenance, predecessors)
		if needsSessionTitle(s) {
			title := ""
			if sess.Backend == backend.Persistent {
				title = titles()[s.ID]
			}
			if label := sessionTitle(title, provenance[s.ID].AgentType, provenance[predecessors[s.ID]].AgentType); label != "" {
				s.DisplayLabel = label
			}
		}
		if provenance[predecessors[s.ID]].AgentType == sessionstore.AgentClaude && a.claudeTrackingDegraded(ctx, sess, provenance[s.ID]) {
			s.TrackingDegraded = true
		}
		if activity, ok := sess.Activity(); ok {
			s.Activity = activityToProto(s.ID, activity)
		}
		out = append(out, s)
	}
	if a.ManagedCodex != nil {
		managed, err := a.ManagedCodex.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("list managed Codex sessions: %w", err)
		}
		out = append(out, managed...)
	}
	if a.Remote != nil {
		remote, err := a.Remote.List(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: list remote sessions: %v", ErrRemoteUnavailable, err)
		}
		out = append(out, remote...)
	}
	return out, nil
}

type archiveInventory struct {
	stored map[string]*sessionstore.Metadata
	rows   map[string]*sessionstore.Metadata
	live   sessionstore.LiveConversations
}

// Counts and full lists must agree on recovery chains, deleted rows and
// catalog-only evidence. Defer layout, message and provider reads to the list.
func (a *Adapter) archiveInventory(ctx context.Context, countOnly bool) (*archiveInventory, error) {
	byID, err := a.Store.ListArchiveInventory(ctx, countOnly)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve archive lineages: %s", ErrInternal, err)
	}
	live := make(sessionstore.LiveConversations)
	collapsed := make(map[string]*sessionstore.Metadata)
	lineages := intsessions.NewLineageResolver(byID)
	for _, row := range byID {
		if !countOnly {
			live.Add(*row)
		}
		if row.ArchivedAt.IsZero() && row.Status != sessionstore.StatusDismissed && row.Status != sessionstore.StatusAwaitingRecovery {
			continue
		}
		newest := lineages.Resolve(row)
		if newest.ArchivedAt.IsZero() && newest.Status != sessionstore.StatusDismissed && newest.Status != sessionstore.StatusAwaitingRecovery {
			continue
		}
		collapsed[newest.ID] = newest
	}

	// Catalog records are the recovery projection of durable conversation
	// evidence. Include records that have no session-store row so a missing live
	// projection cannot make an intact transcript disappear from the archive
	// drawer. They are intentionally read-only here: without session metadata
	// there is no safe process/recovery operation to expose.
	if a.ContinuityCatalog != nil {
		catalogRows, catalogErr := a.ContinuityCatalog.ListArchiveOnly(ctx)
		if catalogErr != nil {
			return nil, fmt.Errorf("%w: list continuity catalog: %s", ErrInternal, catalogErr)
		}
		for _, record := range catalogRows {
			if _, exists := byID[record.SessionID]; exists || record.LifecycleState == continuity.StateDeleted {
				continue
			}
			collapsed[record.SessionID] = &sessionstore.Metadata{
				ID:             record.SessionID,
				DisplayLabel:   record.CurrentTitle,
				AgentType:      sessionstore.Agent(record.AgentType),
				AgentSessionID: record.AgentSessionID,
				CWD:            record.CWD,
				Created:        record.CreatedAt,
				LastActivityAt: record.LastActivityAt,
				ArchivedAt:     record.LastActivityAt,
				Status:         sessionstore.StatusDismissed,
			}
		}
	}

	return &archiveInventory{stored: byID, rows: collapsed, live: live}, nil
}

func (a *Adapter) CountArchived(ctx context.Context) (int, error) {
	if a.Store == nil {
		return 0, nil
	}
	inventory, err := a.archiveInventory(ctx, true)
	if err != nil {
		return 0, err
	}
	return len(inventory.rows), nil
}

func (a *Adapter) CountRecoverable(ctx context.Context) (int, error) {
	if a.Store == nil {
		return 0, nil
	}
	count, err := a.Store.CountRecoverable(ctx)
	if err != nil {
		return 0, fmt.Errorf("%w: count interrupted sessions: %v", ErrInternal, err)
	}
	return count, nil
}

func (a *Adapter) ListArchived(ctx context.Context) ([]ArchivedSession, error) {
	if a.Store == nil {
		return nil, nil
	}
	inventory, err := a.archiveInventory(ctx, false)
	if err != nil {
		return nil, err
	}
	byID, collapsed, live := inventory.stored, inventory.rows, inventory.live
	panes := map[string]intworkspace.Pane{}
	groups := map[string]string{}
	if a.Workspace != nil {
		layout, layoutErr := a.Workspace.GetLayout(ctx)
		if layoutErr != nil {
			return nil, fmt.Errorf("%w: load archived workspace identity: %s", ErrInternal, layoutErr)
		}
		for _, pane := range layout.Panes {
			panes[pane.SessionID] = pane
		}
		for _, group := range layout.Groups {
			groups[group.ID] = group.Name
		}
	}

	var counts map[string]int64
	if a.Conversations != nil && len(collapsed) > 0 {
		ids := make([]string, 0, len(collapsed))
		for id := range collapsed {
			ids = append(ids, id)
		}
		counts, err = a.Conversations.SessionEventCounts(ctx, ids)
		if err != nil {
			return nil, fmt.Errorf("%w: count archive events: %v", ErrInternal, err)
		}
	}
	var candidates []sessionstore.Metadata
	for _, row := range collapsed {
		if row.AgentType == sessionstore.AgentOpenCode && byID[row.ID] != nil {
			candidates = append(candidates, *row)
		}
	}
	history := a.inventoryEvidence(ctx, candidates, live)
	result := make([]ArchivedSession, 0, len(collapsed))
	for _, row := range collapsed {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		messageCount := counts[row.ID]
		archivedAt := row.ArchivedAt
		if archivedAt.IsZero() {
			archivedAt = row.OrphanedAt
		}
		if archivedAt.IsZero() {
			archivedAt = row.LastActivityAt
		}
		if archivedAt.IsZero() {
			archivedAt = row.Created
		}
		entry := ArchivedSession{
			ID:               row.ID,
			ArchivedAt:       formatTimeOrEmpty(archivedAt),
			CreatedAt:        formatTimeOrEmpty(row.Created),
			AgentType:        string(row.AgentType),
			AgentSessionID:   row.AgentSessionID,
			CWD:              row.CWD,
			MessageCount:     messageCount,
			AwaitingRecovery: row.Status == sessionstore.StatusAwaitingRecovery,
			PaneName:         row.DisplayLabel,
			ArchiveNote:      row.ArchiveNote,
		}
		if _, hasSessionRow := byID[row.ID]; hasSessionRow {
			entry.RestoreState, entry.RestoreStateReason = a.restoreStateWithHistory(*row, messageCount, history)
			entry.AgentMissing = history.missingAgent[row.ID]
			entry.LiveSessionID = history.owner(*row)
		} else {
			entry.RestoreState = RestoreStateReadOnly
			entry.RestoreStateReason = "session metadata is absent; transcript remains available for inspection, but process recovery requires a native session record"
		}
		if pane, ok := panes[row.ID]; ok {
			if pane.Name != "" {
				entry.PaneName = pane.Name
			}
			entry.HeaderColor = pane.HeaderColor
			entry.GroupName = groups[pane.GroupID]
		}
		result = append(result, entry)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].ArchivedAt == result[j].ArchivedAt {
			return result[i].ID < result[j].ID
		}
		return result[i].ArchivedAt > result[j].ArchivedAt
	})
	return result, nil
}

type retentionCandidate struct {
	meta            sessionstore.Metadata
	messageCount    int64
	transcriptBytes int64
	homeBytes       int64
}

func (a *Adapter) retentionPolicy() ArchiveRetentionPolicy {
	if a.RetentionPolicy == nil {
		return ArchiveRetentionPolicy{}
	}
	return a.RetentionPolicy()
}

// StopAgentDaemon stops the per-home agent daemon of a session that is no
// longer in use. A failure is logged and never fails the lifecycle operation:
// the transition already happened, and the next archive-prune or retention
// cycle stops whatever is left.
func (a *Adapter) StopAgentDaemon(ctx context.Context, id string) {
	if a.AgentDaemons == nil {
		return
	}
	usage, err := a.AgentDaemons.Stop(ctx, id)
	if err != nil {
		a.logger().Printf("agent daemon[%s]: stop failed: %v", sanitizeID(id), err)
		return
	}
	if usage.Processes > 0 {
		a.logger().Printf("agent daemon[%s]: stopped %d processes, %d bytes", sanitizeID(id), usage.Processes, usage.MemoryBytes)
	}
}

func (a *Adapter) now() time.Time {
	if a.Now != nil {
		return a.Now().UTC()
	}
	return time.Now().UTC()
}

func (a *Adapter) measureRetentionRow(ctx context.Context, row sessionstore.Metadata) (retentionCandidate, error) {
	candidate := retentionCandidate{meta: row}
	if a.Conversations != nil {
		candidate.messageCount = a.Conversations.CountSessionEvents(ctx, row.ID)
		candidate.transcriptBytes = a.Conversations.SessionStorageBytes(ctx, row.ID)
	}
	if a.AgentHistorySize != nil {
		homeBytes, err := a.AgentHistorySize(row)
		if err != nil {
			return retentionCandidate{}, err
		}
		candidate.homeBytes = homeBytes
	}
	return candidate, nil
}

func (a *Adapter) retentionCandidates(ctx context.Context) ([]retentionCandidate, error) {
	if a.Store == nil {
		return nil, nil
	}
	rows, err := a.Store.ListRetentionCandidates(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: list archive retention candidates: %s", ErrInternal, err)
	}
	candidates := make([]retentionCandidate, 0, len(rows))
	for _, row := range rows {
		candidate, measureErr := a.measureRetentionRow(ctx, row)
		if measureErr != nil {
			return nil, fmt.Errorf("%w: measure agent history for %s: %s", ErrInternal, row.ID, measureErr)
		}
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

func (a *Adapter) archiveRetentionStats(ctx context.Context) (ArchiveRetentionStats, error) {
	if a.Store == nil {
		return ArchiveRetentionStats{}, nil
	}
	entries, err := a.ListArchived(ctx)
	if err != nil {
		return ArchiveRetentionStats{}, err
	}
	all, err := a.Store.List(ctx)
	if err != nil {
		return ArchiveRetentionStats{}, fmt.Errorf("%w: list archive metadata for storage totals: %s", ErrInternal, err)
	}
	byID := make(map[string]sessionstore.Metadata, len(all))
	for _, row := range all {
		byID[row.ID] = row
	}
	stats := ArchiveRetentionStats{EntryCount: int64(len(entries))}
	for _, entry := range entries {
		stats.MessageCount += entry.MessageCount
		if a.Conversations != nil {
			stats.TranscriptBytes += a.Conversations.SessionStorageBytes(ctx, entry.ID)
		}
		if row, ok := byID[entry.ID]; ok && a.AgentHistorySize != nil {
			size, sizeErr := a.AgentHistorySize(row)
			if sizeErr != nil {
				return ArchiveRetentionStats{}, fmt.Errorf("%w: measure agent history for %s: %s", ErrInternal, row.ID, sizeErr)
			}
			stats.AgentHomeBytes += size
		}
	}
	stats.TotalBytes = stats.TranscriptBytes + stats.AgentHomeBytes
	return stats, nil
}

func (a *Adapter) GetArchiveRetention(ctx context.Context) (ArchiveRetentionSnapshot, error) {
	stats, err := a.archiveRetentionStats(ctx)
	if err != nil {
		return ArchiveRetentionSnapshot{}, err
	}
	return ArchiveRetentionSnapshot{Policy: a.retentionPolicy(), Stats: stats}, nil
}

func (a *Adapter) pruneAgentHistoryWithReceipt(ctx context.Context, candidate retentionCandidate) (int64, error) {
	if a.PruneAgentHistory == nil {
		return 0, fmt.Errorf("%w: agent-history prune is unavailable", ErrInternal)
	}
	// A home is never removed from under its running daemon.
	a.StopAgentDaemon(ctx, candidate.meta.ID)
	if a.LifecycleLedger == nil {
		return a.PruneAgentHistory(candidate.meta)
	}
	receiptCtx := ctx
	if operationID := OperationID(ctx); operationID != "" {
		receiptCtx = WithOperationID(ctx, operationID+":agent-home:"+candidate.meta.ID)
	}
	receipt, replay, err := a.beginLifecycleReceipt(receiptCtx, "retention_agent_home", candidate.meta.ID, continuity.StateArchived, continuity.StateArchived)
	if err != nil {
		return 0, fmt.Errorf("begin agent-history retention receipt: %w", err)
	}
	if replay {
		if err := replayLifecycleResult(receipt, "retention_agent_home"); err != nil {
			return 0, err
		}
		return candidate.homeBytes, nil
	}
	reclaimed, pruneErr := a.PruneAgentHistory(candidate.meta)
	if finishErr := a.finishLifecycleReceipt(receiptCtx, receipt, "retention_agent_home", pruneErr); finishErr != nil {
		if pruneErr != nil {
			return 0, errors.Join(pruneErr, finishErr)
		}
		return 0, fmt.Errorf("complete agent-history retention receipt: %w", finishErr)
	}
	if pruneErr != nil {
		return 0, pruneErr
	}
	return reclaimed, nil
}

// PruneArchive is fail-safe by default: apply=false only reports the ordered
// actions. Candidate membership is already constrained by the store's SQL
// query to rows with a non-empty archived_at value.
func (a *Adapter) PruneArchive(ctx context.Context, apply bool) (ArchivePruneResult, error) {
	candidates, err := a.retentionCandidates(ctx)
	if err != nil {
		return ArchivePruneResult{}, err
	}
	before, err := a.archiveRetentionStats(ctx)
	if err != nil {
		return ArchivePruneResult{}, err
	}
	policy := a.retentionPolicy()
	result := ArchivePruneResult{DryRun: !apply, Before: before, After: before}
	daemonActions, err := a.retiredDaemonActions(ctx, apply)
	if err != nil {
		return ArchivePruneResult{}, err
	}
	result.Actions = append(result.Actions, daemonActions...)
	now := a.now()
	projectedBytes := before.TotalBytes

	for _, candidate := range candidates {
		archivedAt := candidate.meta.ArchivedAt
		emptyDue := policy.MessageLessAge > 0 && candidate.messageCount == 0 && !archivedAt.After(now.Add(-policy.MessageLessAge))
		homeDue := policy.AgentHomeAge > 0 && !archivedAt.After(now.Add(-policy.AgentHomeAge))
		overSize := policy.MaxBytes > 0 && projectedBytes > policy.MaxBytes
		if candidate.homeBytes > 0 && (homeDue || overSize || emptyDue) {
			action := ArchivePruneAction{SessionID: candidate.meta.ID, Kind: PruneAgentHome, Bytes: candidate.homeBytes}
			if apply {
				reclaimed, pruneErr := a.pruneAgentHistoryWithReceipt(ctx, candidate)
				if pruneErr != nil {
					return ArchivePruneResult{}, fmt.Errorf("%w: prune agent history for %s: %s", ErrInternal, candidate.meta.ID, pruneErr)
				}
				action.Bytes = reclaimed
				action.Applied = true
			}
			result.Actions = append(result.Actions, action)
			result.ReclaimedBytes += action.Bytes
			projectedBytes -= candidate.homeBytes
		}

		if emptyDue {
			action := ArchivePruneAction{SessionID: candidate.meta.ID, Kind: PruneTranscript, Bytes: candidate.transcriptBytes}
			if apply {
				deleteCtx := ctx
				if operationID := OperationID(ctx); operationID != "" {
					// A prune request can contain multiple destructive child
					// operations. Give each child its own durable receipt so one
					// candidate cannot consume the parent idempotency key and
					// accidentally suppress later deletions.
					deleteCtx = WithOperationID(ctx, operationID+":delete:"+candidate.meta.ID)
				}
				if err := a.Delete(deleteCtx, candidate.meta.ID); err != nil {
					return ArchivePruneResult{}, err
				}
				action.Applied = true
			}
			result.Actions = append(result.Actions, action)
			result.ReclaimedBytes += action.Bytes
			projectedBytes -= candidate.transcriptBytes
		}
	}

	if apply {
		result.After, err = a.archiveRetentionStats(ctx)
		if err != nil {
			return ArchivePruneResult{}, err
		}
	}
	return result, nil
}

// retiredDaemonActions reconciles agent daemons left running by archived or
// dismissed sessions. It is independent of the retention policy: a daemon with
// no session using it is a leak, not retained data. Every session is re-read
// before its daemon is stopped so a session unarchived since the scan is kept.
func (a *Adapter) retiredDaemonActions(ctx context.Context, apply bool) ([]ArchivePruneAction, error) {
	if a.AgentDaemons == nil || a.Store == nil {
		return nil, nil
	}
	running, err := a.AgentDaemons.Running(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: list agent daemons: %s", ErrInternal, err)
	}
	if len(running) == 0 {
		return nil, nil
	}
	rows, err := a.Store.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: list sessions for agent daemons: %s", ErrInternal, err)
	}
	var retired []string
	for _, row := range rows {
		if _, ok := running[row.ID]; ok && row.Retired() {
			retired = append(retired, row.ID)
		}
	}
	sort.Strings(retired)
	var actions []ArchivePruneAction
	var failures []error
	for _, id := range retired {
		action := ArchivePruneAction{SessionID: id, Kind: PruneAgentDaemon, Bytes: running[id].MemoryBytes}
		if apply {
			fresh, getErr := a.Store.Get(ctx, id)
			if getErr != nil || !fresh.Retired() {
				continue
			}
			usage, stopErr := a.AgentDaemons.Stop(ctx, id)
			if stopErr != nil {
				failures = append(failures, fmt.Errorf("%s: %w", sanitizeID(id), stopErr))
				continue
			}
			action.Bytes, action.Applied = usage.MemoryBytes, true
		}
		actions = append(actions, action)
	}
	if len(failures) > 0 {
		return nil, fmt.Errorf("%w: stop agent daemons: %v", ErrInternal, errors.Join(failures...))
	}
	return actions, nil
}

const missingCodexHistory = "The original Codex conversation could not be found in this session’s saved files. Restore the missing rollout before retrying."
const missingOpenCodeHistory = "The original OpenCode conversation could not be verified in the local database. Check the project directory and OpenCode installation before retrying."

func (a *Adapter) openCodeAvailability(ctx context.Context, rows []sessionstore.Metadata) map[string]int {
	if a.OpenCodeHistory == nil {
		return nil
	}
	return a.OpenCodeHistory(ctx, rows)
}

// Share the same identity and native-history gate across inventory and launch.
func (a *Adapter) recoveryEligibility(row sessionstore.Metadata, history *recoveryEvidence) (bool, string) {
	if ok, reason := intsessions.Recoverability(row); !ok {
		return false, reason
	}
	if history != nil && alreadyOpen(row, history.live) {
		return false, conversationAlreadyOpen
	}
	// The shell accepting input does not establish that the CLI exists.
	// Share lookups across a list, but always check again on Recover.
	if history != nil && a.RecoveryCommandAvailable != nil {
		available, checked := history.executables[row.AgentType]
		if !checked {
			if history.executables == nil {
				history.executables = make(map[sessionstore.Agent]bool)
			}
			available = a.RecoveryCommandAvailable(string(row.AgentType))
			history.executables[row.AgentType] = available
		}
		if !available {
			if history.missingAgent == nil {
				history.missingAgent = make(map[string]bool)
			}
			history.missingAgent[row.ID] = true
			return false, fmt.Sprintf("Web Console cannot find %s. Install it or add it to Web Console’s PATH, then retry.", row.AgentType)
		}
	}
	if row.AgentType == sessionstore.AgentClaude && a.AgentHistoryPresent != nil && !a.AgentHistoryPresent(row) {
		return false, "The original Claude conversation could not be verified in the active profile. Check the project directory and Claude configuration before retrying."
	}
	if row.AgentType == sessionstore.AgentOpenCode && a.OpenCodeHistory != nil {
		if history == nil || history.openCodeMajor[row.ID] == 0 {
			return false, missingOpenCodeHistory
		}
		major := history.openCodeMajor[row.ID]
		if history.installedMajors != nil && !history.installedMajors[major] {
			return false, fmt.Sprintf("Install OpenCode %d to resume this conversation.", major)
		}
	}
	return true, ""
}

// Interrupted agents may resume through a shared native home. Only archived
// sessions require the extra on-disk archive check. Launch rechecks ownership.
func (a *Adapter) interruptedEligibility(m sessionstore.Metadata, history *recoveryEvidence) (bool, string) {
	ok, reason := a.recoveryEligibility(m, history)
	if ok && m.AgentType == sessionstore.AgentCodex {
		if history != nil && history.interruptedCodex != nil {
			path, present := history.interruptedCodex(m)
			if !present {
				return false, missingCodexHistory
			}
			if path != "" && path != m.LastRolloutPath {
				m.LastRolloutPath = path
				if owner, open := history.live.Owner(m); open {
					if history.movedOwners == nil {
						history.movedOwners = make(map[string]string)
					}
					history.movedOwners[m.ID] = owner
					return false, conversationAlreadyOpen
				}
			}
		} else if a.AgentHistoryPresent != nil && !a.AgentHistoryPresent(m) {
			return false, missingCodexHistory
		}
	}
	if ok && m.AgentType == sessionstore.AgentGrok && (a.PlanAgentRecovery == nil || a.PlanAgentRecovery(m).ThreadID == "") {
		return false, missingGrokHistory
	}
	return ok, reason
}

func (a *Adapter) restoreStateWithHistory(row sessionstore.Metadata, messageCount int64, history *recoveryEvidence) (RestoreState, string) {
	if row.AgentType == sessionstore.AgentNone && messageCount == 0 {
		return RestoreStateNothingToRestore, "no agent identity or conversation recorded"
	}
	if row.Status == sessionstore.StatusAwaitingRecovery && row.ArchivedAt.IsZero() {
		if ok, reason := a.interruptedEligibility(row, history); !ok {
			return RestoreStateReadOnly, reason
		}
		return RestoreStateReopenable, ""
	}
	if ok, reason := a.recoveryEligibility(row, history); !ok {
		return RestoreStateReadOnly, reason
	}
	if (row.AgentType == sessionstore.AgentOpenCode && a.OpenCodeHistory != nil) || (row.AgentType == sessionstore.AgentClaude && a.AgentHistoryPresent != nil) {
		return RestoreStateReopenable, ""
	}
	present := a.AgentHistoryPresent
	if present == nil {
		present = func(meta sessionstore.Metadata) bool {
			if meta.LastRolloutPath == "" {
				return false
			}
			_, err := os.Stat(meta.LastRolloutPath)
			return err == nil
		}
	}
	if !present(row) {
		if row.AgentType == sessionstore.AgentCodex {
			return RestoreStateReadOnly, missingCodexHistory
		}
		return RestoreStateReadOnly, "agent history is no longer available on disk"
	}
	return RestoreStateReopenable, ""
}

const trackingGracePeriod = 2 * time.Minute

func (a *Adapter) claudeTrackingDegraded(ctx context.Context, sess *session.Session, meta sessionstore.Metadata) bool {
	if a.Conversations == nil || sess.CreatedAt.IsZero() || time.Since(sess.CreatedAt) < trackingGracePeriod {
		return false
	}
	if outputAt := sess.LastFrameAt(); outputAt.IsZero() || !outputAt.After(sess.CreatedAt) {
		return false
	}
	if a.Conversations.HasConversationAfter(ctx, sess.ID, sess.CreatedAt) || ctx.Err() != nil {
		return false
	}
	return a.ClaudeTrackingDelayed == nil || a.ClaudeTrackingDelayed(meta, time.Now().Add(-trackingGracePeriod))
}

// provenanceByID snapshots stored provenance keyed by session id. Returns an
// empty map when no store is configured (e.g. minimal test servers).
func (a *Adapter) provenanceByID(ctx context.Context) map[string]sessionstore.Metadata {
	if a.Store == nil {
		return nil
	}
	rows, err := a.Store.List(ctx)
	if err != nil {
		a.logger().Printf("list sessions: load provenance: %v", err)
		return nil
	}
	byID := make(map[string]sessionstore.Metadata, len(rows))
	for _, m := range rows {
		byID[m.ID] = m
	}
	return byID
}

// RecoveryStatus exposes startup session-recovery progress for the List
// response so the UI can show an honest "sessions still recovering" indicator.
func (a *Adapter) RecoveryStatus(ctx context.Context) RecoveryStatus {
	p := a.Manager.RecoveryProgress()
	rs := RecoveryStatus{
		InProgress:       p.InProgress,
		Total:            p.Total,
		Recovered:        p.Recovered,
		AwaitingRecovery: p.AwaitingRecovery,
		Adopted:          p.Adopted,
	}
	if !p.StartedAt.IsZero() {
		rs.StartedAtUnixMs = p.StartedAt.UnixMilli()
	}
	if !p.CompletedAt.IsZero() {
		rs.CompletedAtUnixMs = p.CompletedAt.UnixMilli()
	}
	return rs
}

func (a *Adapter) Get(ctx context.Context, id string) (Session, error) {
	sess, ok := a.Manager.Get(id)
	if !ok {
		if a.ManagedCodex != nil {
			if managed, err := a.ManagedCodex.Get(ctx, id); err == nil {
				return managed, nil
			}
		}
		return Session{}, fmt.Errorf("session %q: %w", sanitizeID(id), ErrNotFound)
	}
	s := responseToHandlerSession(intsessions.FromSession(sess))
	if activity, ok := sess.Activity(); ok {
		s.Activity = activityToProto(s.ID, activity)
	}
	if a.Store != nil {
		m, err := a.Store.Get(ctx, id)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return Session{}, fmt.Errorf("session metadata unavailable: %w", errors.Join(ErrUnavailable, err))
		}
		if err == nil {
			if m.CreateFingerprint != "" && (m.Status != sessionstore.StatusLive || !m.ArchivedAt.IsZero()) {
				return Session{}, fmt.Errorf("session %q: %w", sanitizeID(id), ErrNotFound)
			}
			s.CreateFingerprint = m.CreateFingerprint
			s.Origin, s.Owner, s.DisplayLabel = string(m.Origin), m.Owner, m.DisplayLabel
			s.LaunchMode, s.ControlMode = string(m.LaunchMode), string(m.ControlMode)
			s.NativeOwner, s.NativeTransport, s.ProviderVersion = m.NativeOwner, m.NativeTransport, m.ProviderVersion
			s.NativeThreadID, s.LastVerifiedTurnID, s.ForkedFromNativeSession = m.NativeThreadID, m.LastVerifiedTurnID, m.ForkedFromNativeSession
		}
	}
	return s, nil
}

func (a *Adapter) Delete(ctx context.Context, id string) error {
	fromState := continuity.StateLive
	managed := false
	if a.Manager != nil {
		_, managed = a.Manager.Get(id)
	}
	if !managed && a.Store != nil {
		if meta, getErr := a.Store.Get(ctx, id); getErr == nil {
			fromState = lifecycleStateForMetadata(meta)
		}
	}
	if !managed && a.ManagedCodex != nil {
		if _, err := a.ManagedCodex.Get(ctx, id); err == nil {
			err := a.ManagedCodex.Delete(ctx, id)
			if err == nil {
				a.inventoryChanged(id)
			}
			return err
		}
	}
	receipt, replay, err := a.beginLifecycleReceipt(ctx, "delete", id, fromState, continuity.StateDeleted)
	if err != nil {
		return fmt.Errorf("begin delete receipt: %v: %w", err, ErrInternal)
	}
	if replay {
		return replayLifecycleResult(receipt, "delete")
	}
	operationErr := func() error {
		managed := false
		if a.Manager != nil {
			_, managed = a.Manager.Get(id)
		}
		persisted := false
		if a.Store != nil {
			_, err := a.Store.Get(ctx, id)
			persisted = err == nil
		}
		// A session that is neither live nor persisted does not exist. Report
		// that instead of returning success: a caller cannot otherwise tell a
		// completed delete from one that matched nothing, and an id that is
		// merely mistyped or truncated reads as a successful deletion. Genuine
		// retries are already absorbed by the receipt replay path above, so
		// this costs no idempotency. Archive reports the same condition the
		// same way.
		if !managed && !persisted {
			return fmt.Errorf("no session row with id %q: %w", sanitizeID(id), ErrNotFound)
		}
		if a.ContinuityCatalog != nil {
			if err := a.ContinuityCatalog.EnqueueTombstone(ctx, id); err != nil {
				return fmt.Errorf("queue external search tombstone: %v: %w", err, ErrInternal)
			}
		}
		if managed {
			if err := a.Manager.Delete(ctx, id); err != nil {
				return fmt.Errorf("delete live session %q: %v: %w", sanitizeID(id), err, ErrInternal)
			}
			a.Metrics.ActiveSessions.Add(-1)
		}
		if a.RemovePaidCodingSession != nil {
			a.RemovePaidCodingSession(id)
		}
		if a.Conversations != nil {
			if err := a.Conversations.DeleteSession(ctx, id); err != nil {
				return fmt.Errorf("delete conversation evidence for %q: %v: %w", sanitizeID(id), err, ErrInternal)
			}
		}
		if a.CodexCheckpoints != nil {
			if err := a.CodexCheckpoints.DeleteSession(ctx, id); err != nil {
				return fmt.Errorf("delete Codex checkpoint for %q: %v: %w", sanitizeID(id), err, ErrInternal)
			}
		}
		if a.AgentCheckpoints != nil {
			if err := a.AgentCheckpoints.DeleteSession(ctx, id); err != nil {
				return fmt.Errorf("delete agent checkpoint for %q: %v: %w", sanitizeID(id), err, ErrInternal)
			}
		}
		// A deleted session's agent daemon has no session to belong to any
		// more. Stop it before the home goes away so nothing keeps running
		// from a directory that no longer exists.
		a.StopAgentDaemon(ctx, id)
		if a.RemoveAgentHomes != nil {
			if err := a.RemoveAgentHomes(id); err != nil {
				return fmt.Errorf("delete agent homes for %q: %v: %w", sanitizeID(id), err, ErrInternal)
			}
		}
		// Keep the metadata row until every durable evidence source has
		// acknowledged deletion. If any earlier step fails, the row remains
		// visible so the explicit delete can be retried instead of leaving a
		// silent metadata orphan.
		if persisted && a.Store != nil {
			if err := a.Store.Delete(ctx, id); err != nil {
				return fmt.Errorf("delete archived session %q: %v: %w", sanitizeID(id), err, ErrInternal)
			}
		}
		a.Events.Emit(events.SessionDeleted, id, nil)
		a.Metrics.SessionsDeleted.Add(1)
		return nil
	}()
	return a.finishLifecycleResult(ctx, receipt, operationErr, "delete")
}

// Archive stops the live process while preserving every durable artifact. It
// is intentionally separate from Delete, whose cascade remains the explicit
// permanent-destruction path.
func (a *Adapter) Archive(ctx context.Context, id string) error {
	return a.ArchiveWithNote(ctx, id, "")
}

// ArchiveWithNote is Archive for a policy trigger: note records why the
// session was archived and what it left (shown in the archive list). An empty
// note is a manual archive.
func (a *Adapter) ArchiveWithNote(ctx context.Context, id, note string) error {
	receipt, replay, err := a.beginLifecycleReceipt(ctx, "archive", id, continuity.StateLive, continuity.StateArchived)
	if err != nil {
		return fmt.Errorf("begin archive receipt: %v: %w", err, ErrInternal)
	}
	if replay {
		// Older archive receipts only marked native metadata; they did not
		// retire its runtime. Reconfirm that owner even when replaying a
		// successful receipt, rather than converting historical success into
		// false process-exit proof. The native owner makes this idempotent.
		if receipt.Status == "succeeded" && a.Store != nil {
			meta, getErr := a.Store.Get(ctx, id)
			if getErr != nil {
				return fmt.Errorf("verify archived runtime metadata: %v: %w", getErr, ErrUnavailable)
			}
			if meta.LaunchMode == sessionstore.LaunchModeCodexAppServer {
				if a.ManagedCodex == nil {
					return fmt.Errorf("native runtime owner unavailable: %w", ErrUnavailable)
				}
				if err := a.ManagedCodex.Archive(ctx, id); err != nil {
					return fmt.Errorf("verify native archive retirement: %v: %w", err, ErrUnavailable)
				}
			}
		}
		return replayLifecycleResult(receipt, "archive")
	}
	if a.Store == nil {
		operationErr := fmt.Errorf("session store not configured: %w", ErrInternal)
		return a.finishLifecycleResult(ctx, receipt, operationErr, "archive")
	}
	// Archive has to be able to close anything List showed. A live session can
	// outlive its metadata row — a routed test lease writes its rows to a
	// database that is later discarded while the PTY keeps running — and
	// refusing here left the operator looking at a row they could see, could
	// not close, and whose failure the ledger then replayed forever. Delete
	// already treats "managed OR persisted" as enough; Archive now agrees, and
	// re-persists the row from the live session so the archive is real (it
	// lands in the archive view and can be unarchived) rather than a silent
	// stop with no durable trace.
	if _, err := a.Store.Get(ctx, id); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return a.finishLifecycleResult(ctx, receipt, fmt.Errorf("read archive runtime metadata: %v: %w", err, ErrUnavailable), "archive")
		}
		if !a.persistLiveSessionRow(ctx, id) {
			// Missing metadata cannot prove that a separately managed native
			// runtime is gone. Preserve the owner and make cleanup retryable;
			// AM deliberately treats true NotFound as successful retirement.
			if a.ManagedCodex != nil {
				_, nativeErr := a.ManagedCodex.Get(ctx, id)
				if nativeErr == nil || !errors.Is(nativeErr, ErrNotFound) {
					return a.finishLifecycleResult(ctx, receipt, fmt.Errorf("native runtime metadata absent or ownership unverified: %w", ErrUnavailable), "archive")
				}
			}
			operationErr := fmt.Errorf("no session row with id %q: %w", sanitizeID(id), ErrNotFound)
			return a.finishLifecycleResult(ctx, receipt, operationErr, "archive")
		}
	}
	var operationErr error
	if err := a.Store.MarkArchived(ctx, id, time.Now().UTC(), note); err != nil {
		operationErr = fmt.Errorf("mark archived: %v: %w", err, ErrInternal)
	} else if err := a.updateCatalogLifecycle(ctx, id, continuity.StateArchived); err != nil {
		operationErr = fmt.Errorf("mark continuity catalog archived: %v: %w", err, ErrInternal)
	} else if meta, err := a.Store.Get(ctx, id); err != nil {
		operationErr = fmt.Errorf("read archived session runtime owner: %v: %w", err, ErrInternal)
	} else if meta.LaunchMode == sessionstore.LaunchModeCodexAppServer {
		if a.ManagedCodex == nil {
			operationErr = fmt.Errorf("native runtime owner unavailable: %w", ErrUnavailable)
		} else if err := a.ManagedCodex.Archive(ctx, id); err != nil {
			operationErr = fmt.Errorf("retire archived native session %q: %v: %w", sanitizeID(id), err, ErrInternal)
		}
	} else if a.Manager != nil {
		if _, managed := a.Manager.Get(id); managed {
			if err := a.Manager.Archive(ctx, id); err != nil {
				operationErr = fmt.Errorf("stop archived session %q: %v: %w", sanitizeID(id), err, ErrInternal)
			} else {
				a.Metrics.ActiveSessions.Add(-1)
				if a.RemovePaidCodingSession != nil {
					a.RemovePaidCodingSession(id)
				}
			}
		}
	}
	if operationErr == nil {
		// The terminal is stopped, so nothing uses the home's daemon any more.
		// Reopen, unarchive and recovery start one again through Codex.
		a.StopAgentDaemon(ctx, id)
		a.inventoryChanged(id)
	}
	return a.finishLifecycleResult(ctx, receipt, operationErr, "archive")
}

// persistLiveSessionRow re-creates the metadata row for a session the manager
// is still running but the store has no row for. It reports whether the row
// now exists. The live session is the authority for everything the row needs
// except provenance, which is genuinely unknown here and stays empty rather
// than being invented.
func (a *Adapter) persistLiveSessionRow(ctx context.Context, id string) bool {
	if a.Manager == nil || a.Store == nil {
		return false
	}
	sess, ok := a.Manager.Get(id)
	if !ok {
		return false
	}
	if err := a.Store.Save(ctx, sessionstore.Metadata{
		ID:       sess.ID,
		Backend:  sess.Backend,
		Shell:    sess.Shell,
		Cols:     sess.Cols,
		Rows:     sess.Rows,
		Policy:   sess.GetPolicy(),
		Created:  sess.CreatedAt,
		Detached: sess.Backend == backend.Persistent,
	}); err != nil {
		a.logger().Printf("archive[%s]: re-persist metadata for orphaned live session: %v", sanitizeID(id), err)
		return false
	}
	return true
}

// Unarchive clears the archive marker for the short undo path. It does not
// create a process or run an agent resume command.
func (a *Adapter) Unarchive(ctx context.Context, id string) error {
	if _, replay, err := a.lifecycleReplay(ctx, "unarchive", id); replay {
		return err
	}
	if a.Store == nil {
		return a.recordLifecycleFailure(ctx, "unarchive", id, continuity.StateArchived, continuity.StateLive,
			fmt.Errorf("session store not configured: %w", ErrInternal))
	}
	meta, err := a.Store.Get(ctx, id)
	if err != nil {
		return a.recordLifecycleFailure(ctx, "unarchive", id, continuity.StateArchived, continuity.StateLive,
			fmt.Errorf("session %q: %w", sanitizeID(id), ErrNotFound))
	}
	if meta.ArchivedAt.IsZero() {
		return a.recordLifecycleFailure(ctx, "unarchive", id, lifecycleStateForMetadata(meta), continuity.StateLive,
			fmt.Errorf("session %q is not archived: %w", sanitizeID(id), ErrFailedPrecondition))
	}
	receipt, replay, err := a.beginLifecycleReceipt(ctx, "unarchive", id, continuity.StateArchived, continuity.StateLive)
	if err != nil {
		return fmt.Errorf("begin unarchive receipt: %v: %w", err, ErrInternal)
	}
	if replay {
		return replayLifecycleResult(receipt, "unarchive")
	}
	if err := a.Store.MarkUnarchived(ctx, id); err != nil {
		opErr := fmt.Errorf("unarchive session %q: %v: %w", sanitizeID(id), err, ErrNotFound)
		return a.finishLifecycleResult(ctx, receipt, opErr, "unarchive")
	}
	if err := a.updateCatalogLifecycle(ctx, id, continuity.StateLive); err != nil {
		opErr := fmt.Errorf("unarchive continuity catalog %q: %v: %w", sanitizeID(id), err, ErrInternal)
		return a.finishLifecycleResult(ctx, receipt, opErr, "unarchive")
	}
	a.inventoryChanged(id)
	return a.finishLifecycleResult(ctx, receipt, nil, "unarchive")
}

// -----------------------------------------------------------------------------
// Recovery
// -----------------------------------------------------------------------------

func (a *Adapter) ListRecoverable(ctx context.Context) ([]RecoverableSession, error) {
	if a.Store == nil {
		return nil, nil
	}
	rows, err := a.Store.ListRecoverable(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInternal, err.Error())
	}
	live, err := a.liveConversations(ctx, rows)
	if err != nil {
		return nil, err
	}
	history := a.inventoryEvidence(ctx, rows, live)
	out := make([]RecoverableSession, 0, len(rows))
	panes := map[string]intworkspace.Pane{}
	groups := map[string]string{}
	if a.Workspace != nil {
		layout, err := a.Workspace.GetLayout(ctx)
		if err != nil {
			return nil, fmt.Errorf("%w: load workspace identity: %s", ErrInternal, err.Error())
		}
		for _, pane := range layout.Panes {
			panes[pane.SessionID] = pane
		}
		for _, group := range layout.Groups {
			groups[group.ID] = group.Name
		}
	}
	for _, m := range rows {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := a.toHandlerRecoverable(m, history)
		r.LiveSessionID = history.owner(m)
		if pane, ok := panes[m.ID]; ok {
			r.PaneName, r.HeaderColor, r.GroupName = pane.Name, pane.HeaderColor, groups[pane.GroupID]
		}
		out = append(out, r)
	}
	return out, nil
}

func (a *Adapter) DismissRecoverable(ctx context.Context, id string) error {
	if _, replay, err := a.lifecycleReplay(ctx, "dismiss", id); replay {
		return err
	}
	if a.Store == nil {
		return a.recordLifecycleFailure(ctx, "dismiss", id, continuity.StateRecoverable, continuity.StateArchived,
			fmt.Errorf("session store not configured: %w", ErrNotFound))
	}
	meta, err := a.Store.Get(ctx, id)
	if err != nil {
		return a.recordLifecycleFailure(ctx, "dismiss", id, continuity.StateRecoverable, continuity.StateArchived,
			fmt.Errorf("no session row with id %q: %w", sanitizeID(id), ErrNotFound))
	}
	if meta.Status != sessionstore.StatusAwaitingRecovery {
		return a.recordLifecycleFailure(ctx, "dismiss", id, lifecycleStateForMetadata(meta), continuity.StateArchived,
			fmt.Errorf("session %q is in status %q, not awaiting_recovery: %w", sanitizeID(id), meta.Status, ErrFailedPrecondition))
	}
	receipt, replay, err := a.beginLifecycleReceipt(ctx, "dismiss", id, continuity.StateRecoverable, continuity.StateArchived)
	if err != nil {
		return fmt.Errorf("begin dismiss receipt: %v: %w", err, ErrInternal)
	}
	if replay {
		return replayLifecycleResult(receipt, "dismiss")
	}
	if err := a.Store.MarkDismissed(ctx, id, ""); err != nil {
		opErr := fmt.Errorf("mark dismissed: %v: %w", err, ErrInternal)
		return a.finishLifecycleResult(ctx, receipt, opErr, "dismiss")
	}
	if err := a.updateCatalogLifecycle(ctx, id, continuity.StateArchived); err != nil {
		opErr := fmt.Errorf("dismiss continuity catalog %q: %v: %w", sanitizeID(id), err, ErrInternal)
		return a.finishLifecycleResult(ctx, receipt, opErr, "dismiss")
	}
	a.StopAgentDaemon(ctx, id)
	return a.finishLifecycleResult(ctx, receipt, nil, "dismiss")
}

const missingGrokHistory = "The saved Grok conversation is missing or does not match this session."

// OpenCodeLaunch separates the persisted launch intent from version-specific
// terminal input and the private environment supplied before spawn.
type OpenCodeLaunch struct {
	Command, SessionID, Version string
	Executable                  string // verified local binary, never persisted in the launch command
	Environment                 session.LocalLaunchEnvironment
}

// AgentRecovery binds the resolved thread, launch environment and history
// preparation to one decision made before the replacement is created.
type AgentRecovery struct {
	Claim       func(context.Context) (release func(), busy bool, err error)
	ThreadID    string
	Environment session.LocalLaunchEnvironment
	Prepare     func(context.Context, string) (string, error)
	Private     bool
}

// ResumeAtStartup uses the same source and conversation claims as a manual
// resume. No HTTP caller can supply a startup interruption.
func (a *Adapter) ResumeAtStartup(ctx context.Context, id string, interrupted time.Time) error {
	_, err := a.Recover(ctx, RecoverInput{ID: id, startupInterruption: interrupted})
	return err
}

func (a *Adapter) Recover(ctx context.Context, in RecoverInput) (res RecoverResult, err error) {
	oldID := in.ID
	if replay, ok, replayErr := a.replayRecoverReceipt(ctx, oldID); ok {
		return replay, replayErr
	}
	if a.Store == nil {
		failure := fmt.Errorf("session store not configured: %w", ErrNotFound)
		return RecoverResult{}, a.recordLifecycleFailure(ctx, "recover", oldID, continuity.StateRecoverable, continuity.StateLive, failure)
	}

	if in.IdempotencyKey != "" {
		if a.Idempotency != nil {
			if cached, ok := a.Idempotency.Get("recover:" + oldID + ":" + in.IdempotencyKey); ok {
				return RecoverResult{
					OldSessionID:    oldID,
					NewSessionID:    cached.ID,
					CodexHomeCopied: false,
				}, nil
			}
		}
	}

	if _, busy := a.recovering.sources.LoadOrStore(oldID, struct{}{}); busy {
		return RecoverResult{}, recoveryRefusal("This session is already reopening.")
	}
	defer a.recovering.sources.Delete(oldID)
	old, err := a.Store.Get(ctx, oldID)
	if err != nil {
		failure := fmt.Errorf("no session row with id %q: %w", sanitizeID(oldID), ErrNotFound)
		return RecoverResult{}, a.recordLifecycleFailure(ctx, "recover", oldID, continuity.StateRecoverable, continuity.StateLive, failure)
	}
	isCrashRecovery := old.Status == sessionstore.StatusAwaitingRecovery
	if !in.startupInterruption.IsZero() && (!isCrashRecovery || !old.StartupResumeCandidate() ||
		!old.OrphanedAt.Equal(in.startupInterruption) || a.Manager.RecoveryBackend(old.Backend) != backend.Persistent) {
		return RecoverResult{}, recoveryRefusal("This pane is no longer eligible for automatic restart recovery.")
	}
	isArchived := !old.ArchivedAt.IsZero()
	if !isCrashRecovery && !isArchived {
		failure := fmt.Errorf("session %q is neither awaiting_recovery nor archived: %w", sanitizeID(oldID), ErrFailedPrecondition)
		return RecoverResult{}, a.recordLifecycleFailure(ctx, "recover", oldID, continuity.StateLive, continuity.StateLive, failure)
	}
	if key, shared := old.SharedConversation(); shared {
		if _, busy := a.recovering.conversations.LoadOrStore(key, struct{}{}); busy {
			return RecoverResult{}, recoveryRefusal("This conversation is already reopening in another pane.")
		}
		defer a.recovering.conversations.Delete(key)
	}
	sourceRows := []sessionstore.Metadata{old}
	live, err := a.liveConversations(ctx, sourceRows)
	if err != nil {
		return RecoverResult{}, err
	}
	// Check the original pane before requiring a binary or saved transcript.
	// Planning may take time, so check again before committing to a replacement.
	tryAttach := func(live sessionstore.LiveConversations) (RecoverResult, bool, error) {
		if !isCrashRecovery || isArchived || old.Backend != backend.Persistent || old.LaunchMode == sessionstore.LaunchModeCodexAppServer {
			return RecoverResult{}, false, nil
		}
		if alreadyOpen(old, live) {
			return RecoverResult{}, false, recoveryRefusal(conversationAlreadyOpen)
		}
		attached, err := a.Manager.ReattachInterrupted(ctx, a.Store, old)
		if err != nil {
			a.logger().Printf("recover[%s]: %v", oldID, err)
			return RecoverResult{}, false, recoveryRefusal("Web Console could not verify or reconnect the original terminal. Retry to avoid starting a duplicate agent.")
		}
		if !attached {
			return RecoverResult{}, false, nil
		}
		if a.Events != nil {
			a.Events.Emit(events.SessionCreated, oldID, map[string]string{"backend": string(old.Backend), "recovered": "true", "reattached": "true"})
		}
		return RecoverResult{OldSessionID: oldID, NewSessionID: oldID, AgentType: string(old.AgentType)}, true, nil
	}
	if result, attached, attachErr := tryAttach(live); attached || attachErr != nil {
		return result, attachErr
	}
	history := a.recoveryEvidence(ctx, sourceRows, live)
	if isArchived {
		messageCount := int64(0)
		if a.Conversations != nil {
			messageCount = a.Conversations.CountSessionEvents(ctx, old.ID)
		}
		if state, reason := a.restoreStateWithHistory(old, messageCount, history); state != RestoreStateReopenable {
			failure := recoveryRefusal(reason)
			return RecoverResult{}, a.recordLifecycleFailure(ctx, "recover", oldID, continuity.StateArchived, continuity.StateLive, failure)
		}
	} else if ok, reason := a.recoveryEligibility(old, history); !ok {
		failure := recoveryRefusal(reason)
		return RecoverResult{}, a.recordLifecycleFailure(ctx, "recover", oldID, continuity.StateRecoverable, continuity.StateLive, failure)
	}
	var plan AgentRecovery
	if old.AgentType == sessionstore.AgentClaude && a.PlanAgentRecovery != nil {
		plan = a.PlanAgentRecovery(old)
	}
	if old.AgentType == sessionstore.AgentGrok && a.PlanAgentRecovery == nil {
		return RecoverResult{}, recoveryRefusal(missingGrokHistory)
	}
	if old.AgentType == sessionstore.AgentCodex || old.AgentType == sessionstore.AgentGrok {
		if old.AgentType == sessionstore.AgentCodex {
			old.AgentSessionID = intsessions.CodexResumeID(old)
		}
		if a.PlanAgentRecovery != nil {
			plan = a.PlanAgentRecovery(old)
			if plan.Claim != nil {
				release, busy, claimErr := plan.Claim(ctx)
				if claimErr != nil {
					return RecoverResult{}, fmt.Errorf("check active Codex sessions: %v: %w", claimErr, ErrInternal)
				}
				if busy {
					return RecoverResult{}, recoveryRefusal("This Codex conversation is already open or reopening in another pane.")
				}
				defer release()
			}
			old.AgentSessionID = plan.ThreadID
			if old.AgentSessionID == "" {
				if old.AgentType == sessionstore.AgentGrok {
					return RecoverResult{}, recoveryRefusal(missingGrokHistory)
				}
				return RecoverResult{}, recoveryRefusal(missingCodexHistory)
			}
		}
		if old.AgentType == sessionstore.AgentCodex && old.NativeThreadID != "" {
			old.NativeThreadID = old.AgentSessionID
		}
		if ok, reason := intsessions.Recoverability(old); !ok {
			return RecoverResult{}, recoveryRefusal(reason)
		}
	}
	cmd := intsessions.BuildResumeCommand(old)
	var openCode OpenCodeLaunch
	if old.AgentType == sessionstore.AgentOpenCode && a.PrepareOpenCode != nil {
		expectedMajor, _ := opencodeversion.ParseMajor(old.ProviderVersion)
		if expectedMajor == 0 {
			expectedMajor = history.openCodeMajor[old.ID]
		}
		prepared, prepareErr := a.PrepareOpenCode(ctx, strings.TrimSuffix(cmd, "\n"), expectedMajor)
		if prepareErr != nil {
			return RecoverResult{}, prepareErr
		}
		cmd = prepared.Command + "\n"
		openCode = prepared
		ctx = prepared.withExecutable(ctx)
		plan.Environment = prepared.Environment
		if prepared.Version != "" && prepared.Version != old.ProviderVersion {
			// Recheck the selected executable's schema before creating a pane.
			old.ProviderVersion = prepared.Version
			if a.OpenCodeHistory != nil && a.openCodeAvailability(ctx, []sessionstore.Metadata{old})[old.ID] == 0 {
				return RecoverResult{}, recoveryRefusal(missingOpenCodeHistory)
			}
		}
	}
	if isCrashRecovery && !isArchived && old.Backend == backend.Persistent {
		live, err = a.liveConversations(ctx, sourceRows)
		if err != nil {
			return RecoverResult{}, err
		}
	}
	if result, attached, attachErr := tryAttach(live); attached || attachErr != nil {
		return result, attachErr
	}
	fromState := continuity.StateRecoverable
	if isArchived {
		fromState = continuity.StateArchived
	}
	receipt, replay, err := a.beginLifecycleReceipt(ctx, "recover", oldID, fromState, continuity.StateLive)
	if err != nil {
		return RecoverResult{}, fmt.Errorf("begin recover receipt: %w: %w", err, ErrInternal)
	}
	if replay {
		return RecoverResult{}, fmt.Errorf("recovery operation %q is already recorded; retry with its original idempotency key: %w", receipt.OperationID, ErrFailedPrecondition)
	}
	defer func() {
		// Even a canceled request must release its pending receipt after rollback.
		finishCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if finishErr := a.finishLifecycleReceipt(finishCtx, receipt, "recover", err); finishErr != nil {
			completionErr := fmt.Errorf("complete recover receipt: %v: %w", finishErr, ErrInternal)
			res = RecoverResult{}
			if err != nil {
				err = errors.Join(err, completionErr)
			} else {
				err = completionErr
			}
		}
	}()

	cols := old.Cols
	rows := old.Rows
	if cols == 0 {
		cols = 120
	}
	if rows == 0 {
		rows = 36
	}
	pol := old.Policy
	// A replacement session may inherit owner attribution only from the same
	// currently verified human that owns the persisted source session. The
	// owner label is not authority by itself; it is compared with the verified
	// request principal before any credential is sent to scenario-authenticator.
	// Install this only after replay and recoverability checks, immediately
	// before the replacement session is created.
	if sameVerifiedHumanOwner(ctx, old.Owner) {
		ctx = withDelegationPreSpawn(ctx, a.DelegationMinter, in.HumanOwnerCredentials)
	}
	if plan.Environment != nil {
		ctx = session.WithLocalLaunchEnvironment(ctx, plan.Environment)
	}
	ctx, cmd = prepareTerminalCommand(ctx, old.Shell, cmd)
	newSess, err := a.Manager.CreateWithWorkingDir(ctx, old.Shell, cols, rows, a.Manager.RecoveryBackend(old.Backend), &pol, old.CWD)
	if err != nil {
		a.logger().Printf("recover[%s]: create new session: %v", oldID, err)
		return RecoverResult{}, mapCreateError(err)
	}
	// Until input reaches the terminal this is a provisional shell. Never
	// leave it owning the native conversation after a failed preparation.
	submitted, paneMoved, roleMoved := false, false, false
	defer func() {
		if err != nil && !submitted {
			err = errors.Join(err, a.rollbackRecovery(ctx, oldID, newSess.ID, paneMoved, roleMoved))
		}
	}()

	// Shared homes resume the very same file. Drain its old readers before
	// snapshotting history so they cannot acknowledge a new reply on the
	// dismissed pane in the gap before the next discovery scan.
	if a.ReleaseTranscriptReaders != nil {
		a.ReleaseTranscriptReaders(oldID)
	}
	// Carry the prior conversation history onto the new session id so the
	// messages view is populated after reattach. A recovery that claims success
	// without preserving the transcript would make the durable evidence appear
	// lost, so copy failure is fatal and the receipt records the failure.
	messagesCopied := false
	if a.Conversations != nil {
		if err := a.Conversations.CopySession(ctx, oldID, newSess.ID); err != nil {
			return RecoverResult{}, fmt.Errorf("copy conversation history: %v: %w", err, ErrInternal)
		} else {
			messagesCopied = true
		}
	}

	// The copied files become discoverable by the tailer. Install history
	// first so a checkpoint never skips messages absent from the new pane.
	var rolloutPath string
	codexHomeCopied := false
	if plan.Prepare != nil {
		rolloutPath, err = plan.Prepare(ctx, newSess.ID)
		if err != nil {
			a.logger().Printf("recover[%s -> %s]: prepare agent history: %v", oldID, newSess.ID, err)
			return RecoverResult{}, fmt.Errorf("prepare agent history: %v: %w", err, ErrInternal)
		}
		codexHomeCopied = old.AgentType == sessionstore.AgentCodex && plan.Private
	}

	if err := a.Store.UpdateAgentInfo(ctx, newSess.ID, sessionstore.AgentInfo{
		AgentType:       old.AgentType,
		AgentSessionID:  old.AgentSessionID,
		LastRolloutPath: rolloutPath,
		LaunchCommand:   old.LaunchCommand,
		CWD:             old.CWD,
		// This path creates a terminal. Only a new provider handshake can
		// establish native ownership or authorize app-server auto-resume.
		LaunchMode:              sessionstore.LaunchModeTerminalPTY,
		ControlMode:             sessionstore.ControlModeTranscriptOnly,
		ClearNativeOwner:        true,
		ProviderVersion:         old.ProviderVersion,
		NativeThreadID:          old.NativeThreadID,
		LastVerifiedTurnID:      old.LastVerifiedTurnID,
		ForkedFromNativeSession: old.ForkedFromNativeSession,
	}); err != nil {
		return RecoverResult{}, fmt.Errorf("persist recovered agent identity: %v: %w", err, ErrInternal)
	}
	// Carry provenance onto the recovered session so it keeps its original
	// origin/owner/label in the sidebar.
	if err := a.Store.SetProvenance(ctx, newSess.ID, old.Origin, old.Owner, old.DisplayLabel); err != nil {
		return RecoverResult{}, fmt.Errorf("persist recovered provenance: %v: %w", err, ErrInternal)
	}
	if a.Workspace != nil {
		if err := a.Workspace.ReassignPane(ctx, oldID, newSess.ID); err != nil {
			a.logger().Printf("recover[%s -> %s]: migrate workspace pane: %v", oldID, newSess.ID, err)
			return RecoverResult{}, fmt.Errorf("migrate workspace pane: %v: %w", err, ErrInternal)
		}
		paneMoved = true
		// A role points at a session id. Recovery mints a new one, so the
		// role has to follow the pane or it would keep naming a session that
		// no longer exists — and a handoff aimed at that role would be
		// delivered to nothing. Fatal for the same reason the pane move is:
		// a half-migrated workspace identity is worse than a failed recovery
		// the operator can retry. No-op when the session backs no role.
		if err := a.Workspace.ReassignRoleSession(ctx, oldID, newSess.ID); err != nil {
			a.logger().Printf("recover[%s -> %s]: migrate workspace role: %v", oldID, newSess.ID, err)
			return RecoverResult{}, fmt.Errorf("migrate workspace role: %v: %w", err, ErrInternal)
		}
		roleMoved = true
	}

	// Legacy rows may have no shell. The session manager resolves the default.
	cmd = openCode.forShell(newSess.Shell, cmd)
	if err := ctx.Err(); err != nil {
		return RecoverResult{}, err
	}
	if err := newSess.SendInput(session.InputText(terminalSubmission(newSess.Shell, cmd)).WithSource("recover")); err != nil {
		a.logger().Printf("recover[%s -> %s]: SendInput: %v", oldID, newSess.ID, err)
		return RecoverResult{}, fmt.Errorf("execute resume command: %v: %w", err, ErrInternal)
	}

	submitted = true
	// Once the terminal accepts the resume command, the replacement can run
	// independently. Finish linking it even if the requesting client leaves.
	commitCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	a.Events.Emit(events.SessionCreated, newSess.ID, map[string]string{
		"shell":     newSess.Shell,
		"cols":      fmt.Sprintf("%d", newSess.Cols),
		"rows":      fmt.Sprintf("%d", newSess.Rows),
		"backend":   string(newSess.Backend),
		"recovered": "true",
		"from":      oldID,
		"origin":    string(old.Origin),
		"owner":     old.Owner,
		"label":     old.DisplayLabel,
		"agent":     string(old.AgentType),
	})

	if err := a.Store.MarkDismissed(commitCtx, oldID, newSess.ID); err != nil {
		return RecoverResult{}, fmt.Errorf("mark recovered source dismissed: %v: %w", err, ErrInternal)
	}
	if err := a.updateCatalogLifecycle(commitCtx, oldID, continuity.StateArchived); err != nil {
		return RecoverResult{}, fmt.Errorf("mark recovered source in continuity catalog: %v: %w", err, ErrInternal)
	}

	a.logger().Printf("recover[%s -> %s]: agent=%s codexHome=%t messages=%t", oldID, newSess.ID, old.AgentType, codexHomeCopied, messagesCopied)

	res = RecoverResult{
		OldSessionID:    oldID,
		NewSessionID:    newSess.ID,
		AgentType:       string(old.AgentType),
		CommandSent:     cmd,
		CodexHomeCopied: codexHomeCopied,
		MessagesCopied:  messagesCopied,
	}
	if ledger, ok := a.LifecycleLedger.(continuity.ResultLedger); ok {
		if _, err := ledger.SetActorID(commitCtx, receipt.OperationID, res.NewSessionID); err != nil {
			return RecoverResult{}, fmt.Errorf("persist recovered session in receipt: %v: %w", err, ErrInternal)
		}
	}

	if in.IdempotencyKey != "" {
		if a.Idempotency != nil {
			a.Idempotency.Set("recover:"+oldID+":"+in.IdempotencyKey, intsessions.Response{
				ID:              res.NewSessionID,
				Backend:         newSess.Backend,
				SurvivesRestart: newSess.Backend == backend.Persistent,
				Recovered:       true,
			})
		}
	}
	return res, nil
}

// -----------------------------------------------------------------------------
// Policy
// -----------------------------------------------------------------------------

func (a *Adapter) GetPolicy(ctx context.Context, id string) (PolicyView, error) {
	sess, ok := a.Manager.Get(id)
	if !ok {
		return PolicyView{}, fmt.Errorf("session %q: %w", sanitizeID(id), ErrNotFound)
	}
	return policyViewFor(sess, sess.GetPolicy()), nil
}

func (a *Adapter) UpdatePolicy(ctx context.Context, id string, in Policy) (PolicyView, error) {
	sess, ok := a.Manager.Get(id)
	if !ok {
		return PolicyView{}, fmt.Errorf("session %q: %w", sanitizeID(id), ErrNotFound)
	}
	pol := policy.Policy{Mode: policy.Mode(in.Mode), Duration: in.Duration}
	if err := policy.Validate(pol); err != nil {
		return PolicyView{}, fmt.Errorf("%w: %s", ErrInvalidArgument, err.Error())
	}
	oldPolicy := sess.GetPolicy()
	if a.Store != nil {
		if err := a.Store.UpdatePolicy(ctx, sess.ID, pol); err != nil {
			return PolicyView{}, fmt.Errorf("persist policy for session %q: %v: %w", sanitizeID(id), err, ErrInternal)
		}
	}
	sess.SetPolicy(pol)
	if oldPolicy.Mode != pol.Mode || oldPolicy.Duration != pol.Duration {
		a.Events.Emit(events.SessionPolicyUpdate, sess.ID, map[string]string{
			"mode":     in.Mode,
			"duration": in.Duration,
		})
	}
	return policyViewFor(sess, pol), nil
}

// -----------------------------------------------------------------------------
// helpers
// -----------------------------------------------------------------------------

func mapCreateError(err error) error {
	// Remote errors must be redacted before they cross the browser boundary.
	// nodereach.Error deliberately retains node/transport diagnostics for logs,
	// but its Error string is not a safe operator-facing response.
	var nodeErr *nodereach.Error
	if errors.As(err, &nodeErr) {
		switch nodeErr.Kind {
		case nodereach.ErrMissingScope:
			requiredScope := strings.TrimSpace(nodeErr.Scope)
			if requiredScope == "" {
				requiredScope, _ = scopecatalog.TransportScope("interactive-session:write")
			}
			return fmt.Errorf("%w: remote node lacks required scope %q; manage the machine permissions", ErrTargetUnavailable, requiredScope)
		case nodereach.ErrNodeNotFound:
			return fmt.Errorf("%w: remote node was not found; refresh the machine catalog", ErrTargetNotFound)
		case nodereach.ErrNodeUnavailable, nodereach.ErrBridgeUnavailable:
			return fmt.Errorf("%w: remote node is offline or Bridge is unavailable; reconnect the machine and refresh", ErrTargetUnavailable)
		case nodereach.ErrUnauthenticated:
			return fmt.Errorf("%w: Bridge did not accept this Web Console's owner credential, so it cannot open sessions on any machine; sign in with `vrooli-bridge auth login`, then restart Web Console", ErrTargetUnavailable)
		case nodereach.ErrMissingReauth:
			return fmt.Errorf("%w: Bridge requires owner re-authentication before it opens a shell on this machine; sign in again with `vrooli-bridge auth login` and retry", ErrTargetUnavailable)
		case nodereach.ErrHandshakeRejected:
			return fmt.Errorf("%w: the remote node rejected the session handshake; refresh the machine and try again", ErrTargetUnavailable)
		case nodereach.ErrTransport, nodereach.ErrStreaming:
			return fmt.Errorf("%w: the remote session transport is unavailable; reconnect the machine and try again", ErrTargetUnavailable)
		case nodereach.ErrInvalidRequest:
			return fmt.Errorf("%w: the remote session request was rejected; check the machine configuration", ErrInvalidArgument)
		}
	}
	switch {
	case errors.Is(err, ErrTargetNotFound):
		return fmt.Errorf("%w: remote node was not found; refresh the machine catalog", ErrTargetNotFound)
	case errors.Is(err, ErrTargetUnavailable):
		// Capability preflight errors are already operator-safe and carry the
		// capability id plus its recovery action. Preserve that detail so a
		// refused launch explains what the operator can do next. Transport
		// failures keep the deliberately generic message below.
		if strings.Contains(err.Error(), `capability "`) {
			return fmt.Errorf("%w: %s", ErrTargetUnavailable, strings.TrimPrefix(err.Error(), ErrTargetUnavailable.Error()+": "))
		}
		return fmt.Errorf("%w: the remote target is unavailable; refresh the machine catalog and try again", ErrTargetUnavailable)
	case errors.Is(err, ErrRemoteUnavailable):
		return fmt.Errorf("%w: remote session service is unavailable; reconnect the machine and try again", ErrRemoteUnavailable)
	case errors.Is(err, session.ErrSessionLimitReached):
		return fmt.Errorf("%w: %v", ErrResourceExhausted, err)
	case errors.Is(err, session.ErrBackendUnavailable):
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	case errors.Is(err, session.ErrBackendUnknown):
		return fmt.Errorf("%w: %v", ErrInvalidArgument, err)
	case errors.Is(err, session.ErrPTYSpawnFailed):
		return fmt.Errorf("%w: failed to start terminal process", ErrInternal)
	default:
		return fmt.Errorf("%w: %v", ErrInternal, err)
	}
}

func responseToHandlerSession(r intsessions.Response) Session {
	return Session{
		ID:              r.ID,
		Shell:           r.Shell,
		CreatedAt:       r.CreatedAt,
		Cols:            r.Cols,
		Rows:            r.Rows,
		Backend:         string(r.Backend),
		SurvivesRestart: r.SurvivesRestart,
		Policy:          Policy{Mode: string(r.Policy.Mode), Duration: r.Policy.Duration},
		Recovered:       r.Recovered,
		Origin:          r.Origin,
		Owner:           r.Owner,
		DisplayLabel:    r.DisplayLabel,
		Target:          r.Target,
	}
}

func handlerSessionToResponse(s Session) intsessions.Response {
	return intsessions.Response{
		ID:              s.ID,
		Shell:           s.Shell,
		CreatedAt:       s.CreatedAt,
		Cols:            s.Cols,
		Rows:            s.Rows,
		Backend:         backend.ID(s.Backend),
		SurvivesRestart: s.SurvivesRestart,
		Policy:          policy.Policy{Mode: policy.Mode(s.Policy.Mode), Duration: s.Policy.Duration},
		Recovered:       s.Recovered,
		Origin:          s.Origin,
		Owner:           s.Owner,
		DisplayLabel:    s.DisplayLabel,
		Target:          s.Target,
	}
}

func validateAgentRunIdentityCreate(ctx context.Context, in CreateInput) error {
	if in.AgentRunIdentityToken == "" {
		return nil
	}
	principal, ok := identity.PrincipalFromContext(ctx)
	if !ok || !verifiedAgentManager(principal) {
		return fmt.Errorf("%w: child identity requires the verified agent-manager service", ErrFailedPrecondition)
	}
	if len(in.AgentRunIdentityToken) > 16384 || strings.TrimSpace(in.AgentRunIdentityToken) != in.AgentRunIdentityToken || in.RequestedSessionID == "" || in.TargetID != "" && in.TargetID != "local" || intsessions.NormalizeOrigin(in.Origin) != sessionstore.OriginProgrammatic || in.ExecuteLaunchCommand {
		return fmt.Errorf("%w: child identity requires a bounded local reserved programmatic create", ErrFailedPrecondition)
	}
	if hasNativeLaunchIntent(in) && !reservedCodexIdentityCreate(in) {
		return fmt.Errorf("%w: child identity native launch requires a typed Codex app-server descriptor", ErrFailedPrecondition)
	}
	return nil
}

func hasNativeLaunchIntent(in CreateInput) bool {
	if in.LaunchMode != "" {
		return true
	}
	raw := strings.TrimSpace(in.LaunchDescriptorJSON)
	if raw == "" {
		return false
	}
	descriptor, err := sessionstore.ParseLaunchDescriptor(raw)
	return err == nil && descriptor.LaunchMode != string(sessionstore.LaunchModeTerminalPTY)
}

// reservedCodexIdentityCreate is the sole native-mode exception for reserved
// child-identity creation. The child token cannot authorize arbitrary native
// providers or a shell command: Web Console owns the Codex app-server launch
// from its typed descriptor, and the request must not execute a PTY command.
func reservedCodexIdentityCreate(in CreateInput) bool {
	if in.AgentRunIdentityToken == "" || in.RequestedSessionID == "" || in.ExecuteLaunchCommand || in.LaunchCommand != "" || in.Backend != "" && in.Backend != string(backend.Persistent) || in.TargetID != "" && in.TargetID != "local" || intsessions.NormalizeOrigin(in.Origin) != sessionstore.OriginProgrammatic || !strings.EqualFold(strings.TrimSpace(in.AgentType), string(sessionstore.AgentCodex)) || in.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) {
		return false
	}
	descriptor, err := sessionstore.ParseLaunchDescriptor(in.LaunchDescriptorJSON)
	if err != nil || !strings.EqualFold(descriptor.Agent, string(sessionstore.AgentCodex)) || descriptor.LaunchMode != string(sessionstore.LaunchModeCodexAppServer) {
		return false
	}
	_, identityInDescriptor := descriptor.Environment["VROOLI_AGENT_IDENTITY_TOKEN"]
	return !identityInDescriptor
}

func createFingerprint(in CreateInput) string {
	payload, _ := json.Marshal(struct {
		Shell                  string
		Cols                   int
		Rows                   int
		Backend                string
		Policy                 Policy
		HasPolicy              bool
		LaunchCommand          string
		ExecuteLaunchCommand   bool
		AgentType              string
		Origin                 string
		Owner                  string
		DisplayLabel           string
		TargetID               string
		WorkingDir             string
		TmuxMouseMode          bool
		LaunchMode             string
		LaunchDescriptorJSON   string
		ManagedToolProfile     string `json:",omitempty"`
		BusinessAccountID      string
		AgentRunIdentityDigest string
	}{
		Shell: in.Shell, Cols: in.Cols, Rows: in.Rows, Backend: in.Backend,
		Policy: in.Policy, HasPolicy: in.HasPolicy, LaunchCommand: in.LaunchCommand,
		ExecuteLaunchCommand: in.ExecuteLaunchCommand, AgentType: in.AgentType,
		Origin: in.Origin, Owner: in.Owner, DisplayLabel: in.DisplayLabel,
		TargetID: in.TargetID, WorkingDir: in.WorkingDir, TmuxMouseMode: in.TmuxMouseMode,
		LaunchMode: in.LaunchMode, LaunchDescriptorJSON: in.LaunchDescriptorJSON, ManagedToolProfile: in.ManagedToolProfile,
		BusinessAccountID: in.BusinessAccountID,
		AgentRunIdentityDigest: func() string {
			digest := sha256.Sum256([]byte(in.AgentRunIdentityToken))
			return hex.EncodeToString(digest[:])
		}(),
	})
	digest := sha256.Sum256(payload)
	return hex.EncodeToString(digest[:])
}

func (a *Adapter) toHandlerRecoverable(m sessionstore.Metadata, history *recoveryEvidence) RecoverableSession {
	out := RecoverableSession{
		ID:                      m.ID,
		Backend:                 string(m.Backend),
		Shell:                   m.Shell,
		Cols:                    int(m.Cols),
		Rows:                    int(m.Rows),
		CreatedAt:               m.Created.UTC().Format(time.RFC3339),
		OrphanedAt:              formatTimeOrEmpty(m.OrphanedAt),
		LastActivityAt:          formatTimeOrEmpty(m.LastActivityAt),
		AgentType:               string(m.AgentType),
		AgentSessionID:          m.AgentSessionID,
		LaunchCommand:           m.LaunchCommand,
		CWD:                     m.CWD,
		LastRolloutPath:         m.LastRolloutPath,
		LaunchMode:              string(m.LaunchMode),
		ControlMode:             string(m.ControlMode),
		NativeOwner:             m.NativeOwner,
		NativeTransport:         m.NativeTransport,
		ProviderVersion:         m.ProviderVersion,
		NativeThreadID:          m.NativeThreadID,
		LastVerifiedTurnID:      m.LastVerifiedTurnID,
		ForkedFromNativeSession: m.ForkedFromNativeSession,
	}
	out.Recoverable, out.NotRecoverable = a.interruptedEligibility(m, history)
	return out
}

func policyViewFor(sess *session.Session, pol policy.Policy) PolicyView {
	view := PolicyView{
		SessionID: sess.ID,
		Policy:    Policy{Mode: string(pol.Mode), Duration: pol.Duration},
	}
	ttl := policy.ResolveTTL(pol)
	if ttl > 0 {
		expiresAt := sess.CreatedAt.Add(ttl)
		view.ExpiresAt = expiresAt.UTC().Format(time.RFC3339)
		remaining := time.Until(expiresAt).Seconds()
		if remaining < 0 {
			remaining = 0
		}
		view.TTLSeconds = remaining
		view.HasExpiry = true
	}
	return view
}

func formatTimeOrEmpty(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func sanitizeID(id string) string {
	clean := strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, id)
	if len(clean) > 40 {
		clean = clean[:40] + "..."
	}
	return clean
}

// SupportsStableCreateIdentity advertises the actual durable runtime owner seam.
func (a *Adapter) SupportsStableCreateIdentity() bool {
	_, ok := a.Manager.(interface {
		CreateWithIdentity(context.Context, string, uint16, uint16, backend.ID, *policy.Policy, string, bool, sessionstore.Metadata) (*session.Session, error)
	})
	return ok && a.Store != nil
}

func (a *Adapter) ReadNativeUsage(ctx context.Context, req *sessionsv1.ReadNativeUsageRequest) (*sessionsv1.ReadNativeUsageResponse, error) {
	if a.NativeUsage == nil {
		return nil, ErrUnavailable
	}
	return a.NativeUsage(ctx, req)
}

func (a *Adapter) ReadNativeThreadState(ctx context.Context, req *sessionsv1.ReadNativeThreadStateRequest) (*sessionsv1.ReadNativeThreadStateResponse, error) {
	if a.NativeThreadState == nil {
		return nil, ErrUnavailable
	}
	return a.NativeThreadState(ctx, req)
}

func (a *Adapter) DeliverNativePrompt(ctx context.Context, req *sessionsv1.DeliverNativePromptRequest) (*sessionsv1.DeliverNativePromptResponse, error) {
	if a.ManagedCodex == nil {
		return nil, errors.New("managed native prompt delivery unavailable")
	}
	deliverer, ok := a.ManagedCodex.(interface {
		DeliverPrompt(context.Context, string, string, string, string, string) (string, string, error)
	})
	if !ok {
		return nil, errors.New("managed native prompt delivery unavailable")
	}
	turnID, delivery, err := deliverer.DeliverPrompt(ctx, req.GetSessionId(), req.GetExpectedNativeOwner(), req.GetExpectedThreadId(), req.GetExpectedTurnId(), req.GetText())
	if err != nil {
		return nil, err
	}
	return &sessionsv1.DeliverNativePromptResponse{ThreadId: req.GetExpectedThreadId(), TurnId: turnID, Delivery: delivery}, nil
}

func (a *Adapter) SetNativeGoal(ctx context.Context, req *sessionsv1.SetNativeGoalRequest) (*sessionsv1.SetNativeGoalResponse, error) {
	if a.ManagedCodex == nil {
		return nil, errors.New("managed native goal control unavailable")
	}
	controller, ok := a.ManagedCodex.(interface {
		SetGoal(context.Context, string, string, string, string, string, codex.GoalMutationOrigin, *int64) (codex.GoalResult, error)
	})
	if !ok {
		return nil, errors.New("managed native goal control unavailable")
	}
	var budget *int64
	if req.TokenBudget != nil {
		value := req.GetTokenBudget()
		budget = &value
	}
	var origin codex.GoalMutationOrigin
	switch req.GetOrigin() {
	case sessionsv1.NativeGoalMutationOrigin_NATIVE_GOAL_MUTATION_ORIGIN_USER_DIRECTED:
		origin = codex.GoalOriginUserDirected
	case sessionsv1.NativeGoalMutationOrigin_NATIVE_GOAL_MUTATION_ORIGIN_AUTOMATIC:
		origin = codex.GoalOriginAutomatic
	default:
		return nil, errors.New("native goal mutation origin is required")
	}
	goal, err := controller.SetGoal(ctx, req.GetSessionId(), req.GetExpectedNativeOwner(), req.GetExpectedThreadId(), req.GetObjective(), req.GetStatus(), origin, budget)
	if err != nil {
		return nil, err
	}
	return &sessionsv1.SetNativeGoalResponse{ThreadId: goal.ThreadID, Status: goal.Status, Objective: goal.Objective}, nil
}
