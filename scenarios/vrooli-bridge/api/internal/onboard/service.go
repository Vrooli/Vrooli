package onboard

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"vrooli-bridge/internal/onboarding"

	"github.com/vrooli/api-core/schedule"
)

// DefaultVerifyTimeout bounds the orchestrator's post-bootstrap ONLINE
// confirmation when a request passes verify_timeout_seconds <= 0.
const DefaultVerifyTimeout = 2 * time.Minute

// DefaultWaitTimeout bounds a Wait call that passes timeout <= 0, so a
// block-once wait can never hang forever even if the orchestrator vanishes.
const DefaultWaitTimeout = 30 * time.Minute

// subscriberBuffer bounds a live event subscriber's channel. A slow streaming
// client that fills its buffer drops the overflow rather than blocking ingest.
const subscriberBuffer = 256

// Service is the application-layer surface the onboard handler depends on. It
// owns the durable op lifecycle, the server-side orchestration (SSH → SCP →
// remote bootstrap → verify), the block-once Wait + live Subscribe coordination,
// and the startup reconciliation of ops orphaned by a control-plane restart.
type Service interface {
	// Start validates the request, and (unless a dry-run) creates a durable op
	// and launches the detached orchestration goroutine that drives it. Returns
	// the created op id; the caller then blocks on Wait.
	Start(ctx context.Context, in StartInput) (Decision, error)

	// StartMachineEnrollment creates immutable Machine intent before any SSH
	// contact, then launches its correlated orchestration operation.
	StartMachineEnrollment(ctx context.Context, machineID string, in StartInput) (MachineEnrollmentDecision, error)

	// RetryMachineEnrollment creates a new immutable attempt linked to a
	// terminal predecessor, then launches a fresh orchestration. It never
	// reopens or mutates the failed attempt.
	RetryMachineEnrollment(ctx context.Context, machineID, priorAttemptID string, in StartInput) (MachineEnrollmentDecision, error)

	// GetOp returns an op and its full persisted step-event history.
	GetOp(ctx context.Context, id string) (Op, []StepEvent, error)

	// ListOps returns ops newest-first, narrowed by filter.
	ListOps(ctx context.Context, filter ListFilter) ([]Op, error)

	// Wait blocks until the op reaches a terminal state or the timeout elapses,
	// returning exactly once. timedOut is true when the deadline elapsed first.
	Wait(ctx context.Context, id string, timeout time.Duration) (op Op, timedOut bool, err error)

	// Cancel requests cancellation of a non-terminal op; the orchestrator drives
	// it to CANCELLED at the next boundary. A terminal op is returned unchanged.
	Cancel(ctx context.Context, id string) (Op, error)

	// RemoveFailed permanently removes a failed attempt's local operation
	// history. It never contacts the target machine or removes a fleet node.
	RemoveFailed(ctx context.Context, id string) error

	// Subscribe registers a live step-event subscriber for the op, returning a
	// channel and an unsubscribe func the caller MUST invoke.
	Subscribe(id string) (<-chan StepEvent, func())

	// ResumeInterrupted marks orphaned ops failed and reconciles their correlated
	// Machine attempts. It also repairs attempt writes missed after an op already
	// became terminal. Returns the count of newly interrupted ops.
	ResumeInterrupted(ctx context.Context) (int, error)

	// Protect records the post-pairing target-bound protection step after the
	// cleanup domain has completed its typed helper operation.
	Protect(ctx context.Context, in ProtectionInput) (ProtectionDecision, error)
}

type MachineEnrollmentDecision struct {
	Attempt  EnrollmentAttempt
	Decision Decision
}

type service struct {
	repo        Repository
	driver      SSHDriver
	issuer      CodeIssuer
	resolver    EnrollmentResolver
	linker      MachineLinker
	desktopLink func(context.Context, string, string) error
	returnPath  ReturnPath
	packager    AppPackager
	confirmer   OnlineConfirmer
	clock       schedule.Clock
	coord       *coordinator

	defaultControlPlaneURL string
	endpointResolver       EndpointResolver
	revResolver            RevisionResolver
	worktree               WorkingTreeSource
	artifacts              ArtifactBuilder
	nodeRev                NodeRevisionRecorder
	handoff                onboarding.HandoffClient
	firewallAdmitter       FirewallAdmitter
	protection             ProtectionProvisioner
	storeEscrow            CredentialStoreEscrow
	storeGrant             NodeStoreGrantEnsurer

	wg sync.WaitGroup // tracks in-flight orchestration goroutines (for tests)
}

// Option customises the service.
type Option func(*service)

// WithReturnPath enables ssh reachability mode.
func WithReturnPath(path ReturnPath) Option { return func(s *service) { s.returnPath = path } }

// WithDefaultControlPlaneURL sets the control-plane URL used when a request
// omits one (phase 6 wires the real @cp default; phase 5 leaves it empty).
func WithDefaultControlPlaneURL(url string) Option {
	return func(s *service) { s.defaultControlPlaneURL = url }
}

// WithEnrollmentResolver supplies typed pairing outcomes for the orchestration
// path. Production wires pairing.Service; unit tests may inject a deterministic
// fake without parsing bootstrap diagnostics.
func WithEnrollmentResolver(resolver EnrollmentResolver) Option {
	return func(s *service) { s.resolver = resolver }
}

// WithDesktopLink accepts the freshly paired machine and correlation after the
// enrollment result has been resolved independently of the SSH transcript.
func WithDesktopLink(start func(ctx context.Context, machineID, correlationID string) error) Option {
	return func(s *service) { s.desktopLink = start }
}

func WithMachineLinker(linker MachineLinker) Option { return func(s *service) { s.linker = linker } }

// EndpointResolver supplies the persisted host-level endpoint selection for a
// request that did not explicitly name an endpoint. Its result is still
// validated below and copied into the immutable onboarding operation.
type EndpointResolver func(context.Context) (url, mode string, err error)

// WithEndpointResolver makes durable host configuration the default for new
// onboarding attempts. An explicit request URL or mode always wins.
func WithEndpointResolver(resolver EndpointResolver) Option {
	return func(s *service) { s.endpointResolver = resolver }
}

// WithRevisionResolver wires the control-plane revision resolver. It defaults
// the target revision (empty/"@cp" → the control plane's commit),
// metacharacter-validates it, and preflights it against the clone remote.
func WithRevisionResolver(r RevisionResolver) Option {
	return func(s *service) { s.revResolver = r }
}

// WithWorkingTreeSource wires the control-plane tree source used for
// working-tree snapshots and, when it also implements PinnedTreeSource, for
// clean-tree materialization of pinned revisions. Unset (the default), a
// working-tree StartOnboarding is refused at Start with a clear error rather
// than silently degrading to pinned.
func WithWorkingTreeSource(w WorkingTreeSource) Option {
	return func(s *service) { s.worktree = w }
}

// WithAppPackager lets a preset's apps be sent finished.
func WithAppPackager(p AppPackager) Option { return func(s *service) { s.packager = p } }

// WithArtifactBuilder wires the control-plane cross-builder used to transfer
// prebuilt node executables for both working-tree and pinned onboarding. It is
// deliberately separate from SSH transport. A pinned build failure falls back to
// node-side source build unless the selected low-resource setup profile requires
// prebuilt artifacts.
func WithArtifactBuilder(b ArtifactBuilder) Option {
	return func(s *service) { s.artifacts = b }
}

// WithNodeRevisionRecorder wires the seam that stamps a node's provenance revision
// after it verifies ONLINE. Unset, provenance is recorded on the op only (the node
// record keeps whatever revision pairing left).
func WithNodeRevisionRecorder(r NodeRevisionRecorder) Option {
	return func(s *service) { s.nodeRev = r }
}

// WithOnboardingHandoff wires the cross-scenario selection handoff. A requested
// configuration fails closed when production composition has not supplied it;
// isolated pairing-only tests may omit it.
func WithOnboardingHandoff(client onboarding.HandoffClient) Option {
	return func(s *service) { s.handoff = client }
}

// WithFirewallAdmitter enables automatic, scoped UFW admission recovery for a
// LAN candidate whose first reachability probe identifies a valid source IP.
// It is intentionally opt-in at composition time: production wires the local
// setup-managed broker, while isolated tests and other deployments remain inert.
func WithFirewallAdmitter(admitter FirewallAdmitter) Option {
	return func(s *service) { s.firewallAdmitter = admitter }
}

// WithProtectionProvisioner wires the cleanup domain's typed protection
// operation into the named onboarding step. Production always supplies it;
// isolated tests may omit it, and Protect fails closed if it is unset.
func WithProtectionProvisioner(provisioner ProtectionProvisioner) Option {
	return func(s *service) { s.protection = provisioner }
}

// NewService constructs the production Service.
func NewService(repo Repository, driver SSHDriver, issuer CodeIssuer, confirmer OnlineConfirmer, clk schedule.Clock, opts ...Option) Service {
	s := &service{
		repo:      repo,
		driver:    driver,
		issuer:    issuer,
		confirmer: confirmer,
		clock:     clk,
		coord:     newCoordinator(),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) Start(ctx context.Context, in StartInput) (Decision, error) {
	if len(in.SetupPassphrase) > 0 {
		zeroBytes(in.SetupPassphrase)
		return Decision{}, ErrInvalid{Field: "setup_passphrase", Reason: "credential-store protection is resolved by vrooli-onboarding on the target after bootstrap"}
	}
	host := trimField(in.Host)
	if host == "" {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "host", Reason: "required"}
	}
	user := trimField(in.User)
	if user == "" {
		user = "root"
	}
	port := in.Port
	if port == 0 {
		port = 22
	}
	cpURL := trimField(in.ControlPlaneURL)
	configuredMode := ""
	if strings.EqualFold(trimField(in.ReachabilityMode), string(ReachabilitySSH)) {
		reason := ""
		switch {
		case cpURL != "":
			reason = "leave it empty in ssh mode: Bridge sets the address"
		case s.returnPath == nil || in.MachineID == "":
			reason = "ssh mode needs an enrolled machine on a Bridge that can hold the way back"
		}
		if reason != "" {
			zeroBytes(in.Password)
			return Decision{}, ErrInvalid{Field: "control_plane_url", Reason: reason}
		}
		cpURL = SSHReturnURL
	}
	if cpURL == "" {
		if s.endpointResolver != nil {
			var resolveErr error
			cpURL, configuredMode, resolveErr = s.endpointResolver(ctx)
			if resolveErr != nil {
				zeroBytes(in.Password)
				return Decision{}, ErrInvalid{Field: "control_plane_url", Reason: resolveErr.Error()}
			}
		} else {
			cpURL = s.defaultControlPlaneURL
		}
	}
	requestedMode := in.ReachabilityMode
	if trimField(requestedMode) == "" {
		requestedMode = configuredMode
	}
	mode, err := normalizeReachabilityMode(requestedMode)
	if err != nil {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "reachability_mode", Reason: err.Error()}
	}
	cpURL, err = ValidateControlPlaneURL(cpURL, mode)
	if err != nil {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "control_plane_url", Reason: err.Error()}
	}
	if cpURL == "" {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "control_plane_url", Reason: "required"}
	}
	// Working-tree mode ships the control plane's local tree over SSH; it requires
	// the snapshotter to be wired (production always does). Refuse loudly rather
	// than silently falling back to a pinned clone the operator did not ask for.
	if in.WorkingTree() && s.worktree == nil {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "source_mode", Reason: "working-tree onboarding is not available on this control plane (no working-tree source configured)"}
	}
	if in.WorkingTree() && s.artifacts == nil {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "source_mode", Reason: "working-tree onboarding is not available on this control plane (no prebuilt artifact builder configured)"}
	}

	if s.revResolver == nil {
		zeroBytes(in.Password)
		return Decision{}, ErrInvalid{Field: "target_revision", Reason: "revision resolution is unavailable on this control plane"}
	}
	revision := trimField(in.TargetRevision)
	// Default (empty/"@cp" → the control plane's commit) and validate. Pinned
	// mode ALSO preflights the commit against the clone remote (an unpushed
	// commit hard-fails here); working-tree mode skips that preflight because the
	// tree is shipped over SSH, not fetched — an unpushed base is expected.
	var resolved string
	var rerr error
	if in.WorkingTree() {
		resolved, rerr = s.revResolver.ResolveWorkingTree(ctx, revision)
	} else {
		resolved, rerr = s.revResolver.Resolve(ctx, revision)
	}
	if rerr != nil {
		zeroBytes(in.Password)
		return Decision{}, rerr
	}
	revision = resolved

	// Validate the operator-chosen setup preset before any host is touched, so
	// an unregistered value fails here, loudly, rather than deep in the node-side
	// bootstrap.
	if err := validateSetupProfile(in); err != nil {
		zeroBytes(in.Password)
		return Decision{}, err
	}

	// Normalise the resolved values back onto the input the goroutine consumes.
	// in.TargetRevision carries the BASE commit (the bootstrap `--revision`); in
	// working-tree mode BaseRevision holds it too so the op provenance is complete.
	in.Host, in.User, in.Port, in.ControlPlaneURL, in.TargetRevision, in.ReachabilityMode = host, user, port, cpURL, revision, string(mode)
	if in.WorkingTree() {
		in.BaseRevision = revision
	}

	// The op's persisted TargetRevision is what renders in `nodes`/`onboard`
	// output: the pinned commit, or a "<base>+dirty" marker for a working-tree op
	// so a dirty op is visibly not a pinned one. The content digest is filled in by
	// the orchestrator once the tree is shipped.
	opRevision := revision
	if in.WorkingTree() {
		opRevision = workingTreeRevision(revision)
	}

	// Dry-run: the request validated and would be dispatched, but we create no
	// op and touch no host. The transient password is not needed — zero it.
	if in.DryRun {
		zeroBytes(in.Password)
		if err := s.packagesReady(ctx, in); err != nil {
			return Decision{}, ErrInvalid{Field: "setup_preset", Reason: err.Error()}
		}
		return Decision{DryRun: true, Host: host, Port: port, User: user}, nil
	}

	op, err := s.repo.Create(ctx, Op{
		Host:             host,
		Port:             port,
		User:             user,
		NodeName:         trimField(in.NodeName),
		TargetRevision:   opRevision,
		RepoURL:          trimField(in.RepoURL),
		State:            StatePending,
		SourceMode:       in.SourceMode,
		BaseRevision:     in.BaseRevision,
		ControlPlaneURL:  cpURL,
		ReachabilityMode: string(mode),
		CorrelationID:    trimField(in.EnrollmentCorrelationID),
	})
	if err != nil {
		zeroBytes(in.Password)
		return Decision{}, err
	}

	// Launch the orchestration on a DETACHED context (not the request ctx) so it
	// survives the client disconnecting right after Start returns. The op-scoped
	// context is cancelable for CancelOnboarding.
	runCtx, cancel := context.WithCancel(context.Background())
	s.coord.registerOp(op.ID, cancel)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.runOnboarding(runCtx, op.ID, in)
	}()

	return Decision{OpID: op.ID, Host: host, Port: port, User: user}, nil
}

func (s *service) Protect(ctx context.Context, in ProtectionInput) (ProtectionDecision, error) {
	in.OnboardingOpID = trimField(in.OnboardingOpID)
	in.MachineID = trimField(in.MachineID)
	in.NodeID = trimField(in.NodeID)
	in.Target = trimField(in.Target)
	in.Scope = trimField(in.Scope)
	in.CleanupOperationID = trimField(in.CleanupOperationID)
	in.OperatorID = trimField(in.OperatorID)
	if in.OnboardingOpID == "" || in.NodeID == "" || in.Target == "" {
		return ProtectionDecision{}, ErrInvalid{Field: "protection_target", Reason: "onboarding operation, node, and target are required"}
	}
	if !in.Declined && in.CleanupOperationID == "" {
		return ProtectionDecision{}, ErrInvalid{Field: "cleanup_operation_id", Reason: "required unless the operator declined protection"}
	}
	if !in.Declined && len(in.SealedPassphrase) == 0 {
		return ProtectionDecision{}, ErrInvalid{Field: "sealed_passphrase", Reason: "required"}
	}
	op, err := s.repo.Get(ctx, in.OnboardingOpID)
	if err != nil {
		return ProtectionDecision{}, err
	}
	if op.State != StateSucceeded && op.State != StatePaired {
		return ProtectionDecision{}, ErrConflict{Field: "onboarding_state", Reason: "protection requires a succeeded onboarding operation"}
	}
	if op.NodeID != in.NodeID {
		return ProtectionDecision{}, ErrConflict{Field: "node_id", Reason: "protection node does not match the onboarding result"}
	}
	if op.Host != in.Target {
		return ProtectionDecision{}, ErrConflict{Field: "target", Reason: "protection target does not match the onboarding result"}
	}
	if in.Declined {
		detail := "operator declined the break-glass passphrase; target-bound break-glass remains missing"
		s.appendEvent(ctx, op.ID, StepProtect, StepStatusSkipped, detail)
		return ProtectionDecision{Op: op, Status: "declined", Detail: detail}, nil
	}
	if s.protection == nil {
		return ProtectionDecision{}, ErrInvalid{Field: "protection", Reason: "onboarding protection is not configured"}
	}
	status, operationID, detail, err := s.protection.ProvisionProtection(ctx, in)
	if err != nil {
		s.appendEvent(ctx, op.ID, StepProtect, StepStatusFailed, detailOrError(detail, err))
		return ProtectionDecision{}, err
	}
	statusValue := StepStatusOK
	if status != "completed" {
		statusValue = StepStatusFailed
	}
	s.appendEvent(ctx, op.ID, StepProtect, statusValue, detail)
	return ProtectionDecision{Op: op, Status: status, OperationID: operationID, Detail: detail}, nil
}

func detailOrError(detail string, err error) string {
	if strings.TrimSpace(detail) != "" {
		return detail
	}
	if err == nil {
		return "protection failed"
	}
	return err.Error()
}

func (s *service) StartMachineEnrollment(ctx context.Context, machineID string, in StartInput) (MachineEnrollmentDecision, error) {
	return s.startMachineEnrollment(ctx, machineID, "", in)
}

func (s *service) RetryMachineEnrollment(ctx context.Context, machineID, priorAttemptID string, in StartInput) (MachineEnrollmentDecision, error) {
	store, ok := s.repo.(AttemptStore)
	if !ok {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, fmt.Errorf("machine enrollment requires attempt-capable repository")
	}
	prior, err := store.GetAttempt(ctx, priorAttemptID)
	if err != nil {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, err
	}
	if prior.MachineID != machineID {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, ErrInvalid{Field: "prior_attempt_id", Reason: "does not belong to machine"}
	}
	if !prior.State.Terminal() {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, ErrInvalid{Field: "prior_attempt_id", Reason: "must be terminal before retry"}
	}
	return s.startMachineEnrollment(ctx, machineID, prior.ID, in)
}

func (s *service) startMachineEnrollment(ctx context.Context, machineID, retryOfAttemptID string, in StartInput) (MachineEnrollmentDecision, error) {
	store, ok := s.repo.(AttemptStore)
	if !ok {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, fmt.Errorf("machine enrollment requires attempt-capable repository")
	}
	if in.MachineID != "" && in.MachineID != machineID {
		zeroBytes(in.Password)
		zeroBytes(in.SetupPassphrase)
		return MachineEnrollmentDecision{}, ErrInvalid{Field: "machine_id", Reason: "does not match the selected machine"}
	}
	in.MachineID = machineID
	attempt, err := NewAttempt(machineID, map[string]string{
		"desktop_link": fmt.Sprint(in.DesktopLink), "desktop_companion": fmt.Sprint(in.DesktopCompanion),
		"host": in.Host, "port": fmt.Sprintf("%d", in.Port), "user": in.User,
		"node_name": in.NodeName, "target_revision": in.TargetRevision,
		"control_plane_url":      in.ControlPlaneURL,
		"provision_service_user": in.ProvisionServiceUser,
	})
	if err != nil {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, err
	}
	attempt.RetryOfAttemptID = retryOfAttemptID
	attempt, err = store.CreateAttempt(ctx, attempt)
	if err != nil {
		zeroBytes(in.Password)
		return MachineEnrollmentDecision{}, err
	}
	in.EnrollmentCorrelationID = attempt.CorrelationID
	in.SSHKeyName = "machine-" + machineID
	decision, err := s.Start(ctx, in)
	if err != nil {
		_, _ = store.CompleteAttempt(ctx, attempt.ID, AttemptFailed, "start_rejected", err.Error())
		return MachineEnrollmentDecision{Attempt: attempt}, err
	}
	return MachineEnrollmentDecision{Attempt: attempt, Decision: decision}, nil
}

func (s *service) GetOp(ctx context.Context, id string) (Op, []StepEvent, error) {
	op, err := s.repo.Get(ctx, id)
	if err != nil {
		return Op{}, nil, err
	}
	events, err := s.repo.ListEvents(ctx, id)
	if err != nil {
		return Op{}, nil, err
	}
	return op, events, nil
}

func (s *service) ListOps(ctx context.Context, filter ListFilter) ([]Op, error) {
	return s.repo.List(ctx, filter)
}

func (s *service) Wait(ctx context.Context, id string, timeout time.Duration) (Op, bool, error) {
	if timeout <= 0 {
		timeout = DefaultWaitTimeout
	}

	// Register the waiter BEFORE the terminal recheck so a terminal transition
	// racing this call cannot be missed.
	wait, cancel := s.coord.registerWaiter(id)
	defer cancel()

	op, err := s.repo.Get(ctx, id)
	if err != nil {
		return Op{}, false, err
	}
	if op.State.Terminal() {
		return op, false, nil
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return Op{}, false, ctx.Err()
	case <-timer.C:
		op, err = s.repo.Get(ctx, id)
		if err != nil {
			return Op{}, false, err
		}
		return op, !op.State.Terminal(), nil
	case <-wait:
		op, err = s.repo.Get(ctx, id)
		if err != nil {
			return Op{}, false, err
		}
		return op, false, nil
	}
}

func (s *service) Cancel(ctx context.Context, id string) (Op, error) {
	op, err := s.repo.Get(ctx, id)
	if err != nil {
		return Op{}, err
	}
	if op.State.Terminal() {
		return op, nil
	}
	// Signal the orchestration goroutine; it observes ctx cancellation at the
	// next phase boundary and drives the op to CANCELLED (single-writer, so no
	// racing terminal transition here). The caller then blocks on Wait for the
	// terminal CANCELLED state.
	s.coord.cancelOp(id)
	return op, nil
}

func (s *service) RemoveFailed(ctx context.Context, id string) error {
	if trimField(id) == "" {
		return ErrInvalid{Field: "id", Reason: "required"}
	}
	return s.repo.DeleteFailed(ctx, id)
}

func (s *service) Subscribe(id string) (<-chan StepEvent, func()) {
	return s.coord.subscribe(id)
}

func (s *service) ResumeInterrupted(ctx context.Context) (int, error) {
	ops, err := s.repo.ListNonTerminal(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, op := range ops {
		now := s.clock.Now().UTC()
		if op.StartedAt.IsZero() {
			op.StartedAt = now
		}
		op.State = StateFailed
		op.FailureReason = FailureInterrupted
		op.FinishedAt = now
		if _, uerr := s.repo.Update(ctx, op); uerr != nil {
			return n, uerr
		}
		s.appendEvent(ctx, op.ID, StepRun, StepStatusFailed, "control plane restarted during onboarding; op is safe to retry (idempotent)")
		s.coord.signalTerminal(op.ID)
		n++
	}
	terminalOps, err := s.repo.List(ctx, ListFilter{})
	if err != nil {
		return n, fmt.Errorf("list onboarding ops for enrollment recovery: %w", err)
	}
	for _, op := range terminalOps {
		if !op.State.Terminal() || op.CorrelationID == "" {
			continue
		}
		if err := s.completeEnrollmentAttemptForOp(ctx, op); err != nil {
			return n, fmt.Errorf("complete enrollment attempt for onboarding op %s: %w", op.ID, err)
		}
	}
	return n, nil
}

// completeEnrollmentAttemptForOp is shared by runtime completion and startup
// recovery so both paths apply the same operation-to-attempt terminal mapping.
func (s *service) completeEnrollmentAttemptForOp(ctx context.Context, op Op) error {
	attempts, ok := s.repo.(AttemptStore)
	if !ok || op.CorrelationID == "" {
		return nil
	}
	attempt, err := attempts.GetAttemptByCorrelation(ctx, op.CorrelationID)
	if err != nil {
		var missing ErrOpNotFound
		if errors.As(err, &missing) {
			return nil // ordinary onboarding ops have no Machine attempt
		}
		return fmt.Errorf("load correlated attempt: %w", err)
	}
	state, result := AttemptFailed, string(op.FailureReason)
	switch {
	case op.State == StateFailed && op.FailureReason == FailureInterrupted:
		state, result = AttemptInterrupted, "control_plane_restart"
	case op.State == StateSucceeded:
		state, result = AttemptSucceeded, "enrolled"
	case op.State == StatePaired:
		state, result = AttemptSucceeded, "paired"
	case op.State == StateCancelled:
		state = AttemptInterrupted
	}
	if _, err := attempts.CompleteAttempt(ctx, attempt.ID, state, result, op.FailureDetail); err != nil {
		return fmt.Errorf("persist terminal attempt: %w", err)
	}
	return nil
}

// WaitIdle blocks until every in-flight orchestration goroutine has finished.
// Test-only convenience; production never needs it.
func (s *service) WaitIdle() { s.wg.Wait() }

// ----------------------------------------------------------------------------
// coordinator — the in-memory block-once waiter registry, live event fan-out,
// and per-op cancellation registry. Mirrors the provision domain's coordinator.
// ----------------------------------------------------------------------------

type coordinator struct {
	mu      sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
	subs    map[string]map[chan StepEvent]struct{}
	cancels map[string]context.CancelFunc
}

func newCoordinator() *coordinator {
	return &coordinator{
		waiters: make(map[string]map[chan struct{}]struct{}),
		subs:    make(map[string]map[chan StepEvent]struct{}),
		cancels: make(map[string]context.CancelFunc),
	}
}

func (c *coordinator) registerOp(id string, cancel context.CancelFunc) {
	c.mu.Lock()
	c.cancels[id] = cancel
	c.mu.Unlock()
}

func (c *coordinator) cancelOp(id string) {
	c.mu.Lock()
	cancel := c.cancels[id]
	c.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (c *coordinator) releaseOp(id string) {
	c.mu.Lock()
	if cancel := c.cancels[id]; cancel != nil {
		cancel()
	}
	delete(c.cancels, id)
	c.mu.Unlock()
}

func (c *coordinator) registerWaiter(id string) (<-chan struct{}, func()) {
	return registerChannel(&c.mu, c.waiters, id, 0)
}

func (c *coordinator) signalTerminal(id string) {
	c.mu.Lock()
	set := c.waiters[id]
	delete(c.waiters, id)
	c.mu.Unlock()
	for ch := range set {
		close(ch)
	}
}

func (c *coordinator) subscribe(id string) (<-chan StepEvent, func()) {
	return registerChannel(&c.mu, c.subs, id, subscriberBuffer)
}

// registerChannel owns the shared lifecycle of waiter and subscriber channels:
// register under the coordinator lock, and return an idempotent removal that
// deletes the per-operation entry once its last channel leaves.
func registerChannel[T any](mu *sync.Mutex, groups map[string]map[chan T]struct{}, id string, capacity int) (<-chan T, func()) {
	ch := make(chan T, capacity)
	mu.Lock()
	set := groups[id]
	if set == nil {
		set = make(map[chan T]struct{})
		groups[id] = set
	}
	set[ch] = struct{}{}
	mu.Unlock()

	var once sync.Once
	remove := func() {
		once.Do(func() {
			mu.Lock()
			if set := groups[id]; set != nil {
				delete(set, ch)
				if len(set) == 0 {
					delete(groups, id)
				}
			}
			mu.Unlock()
		})
	}
	return ch, remove
}

func (c *coordinator) publish(ev StepEvent) {
	c.mu.Lock()
	set := c.subs[ev.OpID]
	chans := make([]chan StepEvent, 0, len(set))
	for ch := range set {
		chans = append(chans, ch)
	}
	c.mu.Unlock()
	for _, ch := range chans {
		select {
		case ch <- ev:
		default:
		}
	}
}

// zeroBytes overwrites b with zeros (best-effort credential wipe).
func zeroBytes(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
