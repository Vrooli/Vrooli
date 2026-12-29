package dispatch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/vrooli/api-core/nodereach/jobcase"
)

// isDeviceScoped reports whether a verb reaches an attached device and so must
// carry a device_id and a held Bridge lease. Every "device-control ..." verb is
// device-scoped by default — a new device-control verb can never silently run
// against hardware without a lease. Verbs that read the node's device inventory
// without targeting one device are declared node-scoped in the dispatch
// manifest and are exempt; they are still gated by the manifest allowlist and
// the node's granted scopes.
func isDeviceScoped(verb string, nodeScoped map[string]bool) bool {
	verb = strings.TrimSpace(verb)
	if !strings.HasPrefix(verb, "device-control ") {
		return false
	}
	return !nodeScoped[verb]
}

// defaultDeviceLeaseTTL bounds a Bridge-held device lease when the caller does
// not supply one, so a reach record can never be held indefinitely by omission.
const defaultDeviceLeaseTTL = 30 * time.Minute

// DefaultTimeoutSeconds is applied when a dispatch passes timeout_seconds <= 0,
// so a job always carries a finite wall-clock budget the node aborts on.
const DefaultTimeoutSeconds int64 = 1800 // 30 minutes

// Service is the application-layer surface the dispatch handler depends on. It
// orchestrates the full safety sequence: resolve the node, enforce the
// allowlist + scopes, audit, create the durable run, and push the typed job.
type Service interface {
	// Dispatch validates and (unless a dry-run) dispatches the job. It returns
	// a Decision on success, or a typed sentinel naming the rejection reason. A
	// rejection is audited before the error is returned.
	Dispatch(ctx context.Context, in DispatchInput) (Decision, error)

	// HoldDeviceLease records the short-lived reach record that authorizes a
	// device-scoped dispatch for a device while the presented token is held.
	// Device-control owns the lease's lifecycle; Bridge only answers whether a
	// presented token is currently held.
	HoldDeviceLease(ctx context.Context, in HoldDeviceLeaseInput) (DeviceLease, error)

	// ReleaseDeviceLease drops the reach record for a device. Release is
	// idempotent so a control plane can always release on teardown.
	ReleaseDeviceLease(ctx context.Context, in ReleaseDeviceLeaseInput) (DeviceLease, error)

	// GetDeviceLease answers whether a token is currently held for a device, so
	// a node can authorize a dispatched actuation against Bridge's reach record
	// rather than a session it holds.
	GetDeviceLease(ctx context.Context, in GetDeviceLeaseInput) (DeviceLease, error)
}

type service struct {
	nodes          NodeReader
	presence       Presence
	runs           RunController
	audit          AuditSink
	pusher         JobPusher
	manifest       []string
	outputs        map[string][]ArtifactOutput
	catalogErr     error
	defaultTimeout int64
	leases         DeviceLeaseStore
	grants         CredentialGrantReader
	checkWorker    func(TargetNode, Job, []ArtifactOutput) error
	// nodeScoped lists the device-control verbs that read the node's device
	// inventory without targeting one device; they are exempt from the lease
	// gate. Every other device-control verb is device-scoped.
	nodeScoped map[string]bool
}

// Option customises the service (manifest override, default timeout).
type Option func(*service)

// WithManifest overrides the encoded manifest-derived admission entries.
func WithManifest(manifest []string) Option {
	return func(s *service) {
		s.manifest = append([]string(nil), manifest...)
		s.catalogErr = nil
	}
}

func WithManifestOutputs(outputs map[string][]ArtifactOutput) Option {
	return func(s *service) { s.outputs = outputs }
}

// WithCatalogError forces the service into the same typed degraded state used
// when the startup catalog build fails. It keeps the negative path directly
// testable without mutating a real scenario manifest.
func WithCatalogError(err error) Option {
	return func(s *service) {
		s.catalogErr = catalogUnavailable(err)
		s.manifest = nil
		s.outputs = nil
	}
}

// WithDefaultTimeout overrides the timeout applied when a job passes <= 0.
func WithDefaultTimeout(seconds int64) Option {
	return func(s *service) {
		if seconds > 0 {
			s.defaultTimeout = seconds
		}
	}
}

// WithDeviceLeaseStore supplies the bridge-owned short-lived lease record.
func WithDeviceLeaseStore(store DeviceLeaseStore) Option {
	return func(s *service) {
		if store != nil {
			s.leases = store
		}
	}
}

// WithCredentialGrantReader binds the metadata-only grant policy used by
// typed ephemeral job injections.
func WithCredentialGrantReader(reader CredentialGrantReader) Option {
	return func(s *service) { s.grants = reader }
}

// WithWorkerAdmission checks the current connection's own restrictions
// before preview or submission. Delivery must still recheck after waiting.
func WithWorkerAdmission(check func(TargetNode, Job, []ArtifactOutput) error) Option {
	return func(s *service) { s.checkWorker = check }
}

// WithNodeScopedVerbs declares the device-control verbs that are exempt from the
// device-lease gate because they read the node's inventory rather than a
// targeted device. Passing nil keeps the manifest-declared default.
func WithNodeScopedVerbs(verbs map[string]bool) Option {
	return func(s *service) { s.nodeScoped = verbs }
}

// NewService constructs the production Service.
func NewService(nodes NodeReader, presence Presence, runsCtl RunController, sink AuditSink, pusher JobPusher, opts ...Option) Service {
	manifest, outputs, catalogErr := BuildManifest()
	s := &service{
		nodes:          nodes,
		presence:       presence,
		runs:           runsCtl,
		audit:          sink,
		pusher:         pusher,
		manifest:       manifest,
		outputs:        outputs,
		catalogErr:     catalogUnavailable(catalogErr),
		defaultTimeout: DefaultTimeoutSeconds,
		leases:         NewMemoryDeviceLeaseStore(),
		nodeScoped:     BuildNodeScoped(),
	}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Compile-time guarantee.
var _ Service = (*service)(nil)

func (s *service) Dispatch(ctx context.Context, in DispatchInput) (Decision, error) {
	// Compare a reviewed request exactly as received. The ordinary owner's
	// input cleanup would drop empty arguments and change a signed attempt.
	if in.CaseScope == "" {
		in.Job = in.Job.trimmed()
	}
	job := in.Job
	if len(job.RequestID) > 128 {
		s.auditReject(ctx, in, "request_id exceeds 128 characters")
		return Decision{}, ErrInvalidJob{Field: "request_id", Reason: "must be at most 128 characters"}
	}
	if s.catalogErr != nil {
		s.auditReject(ctx, in, s.catalogErr.Error())
		return Decision{}, s.catalogErr
	}

	if in.CaseScope != "" && (job.DeviceID != "" || job.LeaseToken != "" || len(job.CredentialInjections) != 0 || job.DeploymentTier != "" || isDeviceScoped(job.Verb, s.nodeScoped)) {
		s.auditReject(ctx, in, ErrCaseDenied.Error())
		return Decision{}, ErrCaseDenied
	}
	if isDeviceScoped(job.Verb, s.nodeScoped) {
		if job.DeviceID == "" || job.LeaseToken == "" {
			s.auditReject(ctx, in, "device-scoped dispatch requires a device_id and held lease_token")
			return Decision{}, ErrDeviceLeaseRequired{DeviceID: job.DeviceID}
		}
		if !s.leases.Held(job.DeviceID, job.LeaseToken, time.Now().UTC()) {
			s.auditReject(ctx, in, "device-scoped dispatch requires a held lease")
			return Decision{}, ErrDeviceLeaseNotHeld{DeviceID: job.DeviceID}
		}
	}

	// 1. Resolve the target node.
	node, err := s.nodes.GetTarget(ctx, job.NodeID)
	if err != nil {
		if in.CaseScope != "" {
			return Decision{}, ErrCaseDenied
		}
		var notFound ErrNodeNotFound
		if errors.As(err, &notFound) {
			return Decision{}, notFound
		}
		return Decision{}, err
	}

	var caseDeadline time.Time
	outputs := append([]ArtifactOutput(nil), s.outputs[job.Verb]...)
	if in.CaseScope != "" {
		// The node's actual platform, never caller-supplied metadata, must
		// match the approved case. Do this before reporting any node facts.
		reviewed := job.Case(node)
		caseDeadline, err = reviewed.Check(in.Actor, in.CaseScope)
		if err != nil || node.ID != job.NodeID || node.Kind != "agent" ||
			!jobcase.AllowsStart(time.Now(), caseDeadline, job.TimeoutSeconds) {
			s.auditReject(ctx, in, ErrCaseDenied.Error())
			return Decision{}, ErrCaseDenied
		}
		if !s.presence.IsOnline(node.ID) {
			s.auditReject(ctx, in, "case requires an online node")
			return Decision{}, ErrNodeOffline{ID: node.ID}
		}
		if job.Verb == jobcase.Inventory {
			outputs = nil // Inventory returns bounded JSON through the event path.
		} else {
			output, ok := CaseOutput(job.Verb, outputs)
			if !ok {
				s.auditReject(ctx, in, ErrCaseDenied.Error())
				return Decision{}, ErrCaseDenied
			}
			outputs = []ArtifactOutput{output}
		}
	}

	// 2. The shared admission gate — used by both durable dispatch and the
	// short-lived channel relay so their decisions cannot drift.
	if err := Admit(job, node, s.manifest); err != nil {
		s.auditReject(ctx, in, err.Error())
		return Decision{}, err
	}
	if s.checkWorker != nil {
		if err := s.checkWorker(node, job, outputs); err != nil {
			s.auditReject(ctx, in, err.Error())
			return Decision{}, err
		}
	}
	// 3. Check any ephemeral credential grants for this job.
	if err := s.validateCredentialInjections(ctx, job); err != nil {
		s.auditReject(ctx, in, err.Error())
		return Decision{}, err
	}

	// 4. Dry-run: the job validated and would be dispatched, but we create no
	//    run, write no audit, and push nothing.
	if in.DryRun {
		return Decision{DryRun: true, Job: job}, nil
	}

	// 5. Protocol-compatibility gate (OT-P1-001): an online node whose agent
	//     protocol version is flagged (needs-update / incompatible) is excluded
	//     from work rather than mis-driven. Provisioning is exempt — bringing
	//     the node to a new revision is how the agent is updated.
	if s.presence.IsOnline(job.NodeID) && !s.presence.Dispatchable(job.NodeID) {
		s.auditReject(ctx, in, "node needs update (protocol incompatible)")
		return Decision{}, ErrNodeNeedsUpdate{ID: job.NodeID}
	}

	// 6. Create the durable run.
	timeout := job.TimeoutSeconds
	if timeout <= 0 {
		timeout = s.defaultTimeout
	}
	fingerprint := job.DeliveryFingerprint(node, outputs, timeout)
	if in.CaseScope != "" {
		// The versioned case fingerprint also binds caller, platform,
		// request ID and expiry. Legacy fingerprints can never match it.
		fingerprint = in.CaseScope
	}
	created, err := s.runs.CreateRun(ctx, CreateRunInput{
		OwnerID:            in.Actor,
		RequestID:          job.RequestID,
		RequestFingerprint: fingerprint,
		NodeID:             job.NodeID,
		Scenario:           job.Scenario,
		Verb:               job.Verb,
		Args:               job.Args,
		TimeoutSeconds:     timeout,
	})
	if err != nil {
		var conflict ErrIdempotencyConflict
		if errors.As(err, &conflict) {
			s.auditReject(ctx, in, err.Error())
		}
		return Decision{}, err
	}
	if created.Replayed {
		return Decision{RunID: created.RunID, Replayed: true, Job: job}, nil
	}
	runID := created.RunID

	// 7. Audit the accepted dispatch. This is FAIL-CLOSED: remote code execution
	//    must be accountable, so if we cannot record the dispatch we abort the
	//    run and refuse rather than run un-audited.
	if err := s.audit.Record(ctx, Entry{
		Actor: in.Actor, NodeID: job.NodeID, Scenario: job.Scenario, Verb: job.Verb,
		Args: job.Args, Accepted: true, Detail: "dispatched", RunID: runID,
	}); err != nil {
		_ = s.runs.AbortRun(ctx, runID, "audit write failed")
		return Decision{}, err
	}

	// 8. Push the typed job to the node. If it does not land (the node dropped
	//    between the online check and the push), abort the run and fail; Phase 5
	//    adds a durable per-node queue that redelivers instead.
	pushed := PushedJob{
		RequestFingerprint: fingerprint, DeviceID: job.DeviceID,
		RunID: runID, Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: timeout,
		CaseDeadline:         caseDeadline,
		Outputs:              outputs,
		CredentialInjections: append([]CredentialInjection(nil), job.CredentialInjections...),
	}
	if in.CaseScope != "" {
		pushed.Approval = &jobcase.Approval{Subject: in.Actor, RequestID: job.RequestID, Scope: in.CaseScope, EnrollmentGeneration: node.EnrollmentGeneration}
	}
	queued := false
	var delivered int
	if aware, ok := s.pusher.(QueueAwarePusher); ok {
		delivered, queued, err = aware.PushJobOutcome(ctx, job.NodeID, pushed)
	} else {
		delivered, err = s.pusher.PushJob(ctx, job.NodeID, pushed)
	}
	if err != nil || delivered == 0 {
		_ = s.runs.AbortRun(ctx, runID, "job delivery failed")
		if err != nil {
			return Decision{}, err
		}
		return Decision{}, ErrDeliveryFailed{NodeID: job.NodeID}
	}

	return Decision{RunID: runID, Job: job, Queued: queued}, nil
}

// Case projects a typed job against the registry's actual platform.
func (job Job) Case(node TargetNode) jobcase.Job {
	return jobcase.Job{NodeID: job.NodeID, OS: node.OS, Arch: node.Arch, RequestID: job.RequestID,
		EnrollmentKeyDigest: node.EnrollmentKeyDigest, EnrollmentGeneration: node.EnrollmentGeneration,
		Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: job.TimeoutSeconds}
}

// CaseOutput narrows the current manifest for a reviewed bundle-producing
// verb. Any additional output or change of output flag needs a new approval
// contract.
func CaseOutput(verb string, outputs []ArtifactOutput) (ArtifactOutput, bool) {
	if len(outputs) != 1 {
		return ArtifactOutput{}, false
	}
	out := outputs[0]
	var ok bool
	out.MaxBytes, ok = jobcase.CaseOutputLimit(verb, out.Name, out.MediaType, out.OutputFlag, out.MaxBytes)
	return out, ok
}

// DeliveryFingerprint binds the durable decision to the actual software,
// enrollment and output contract. Recompute it at delivery, including on
// wake. Neither a lease token nor a credential value is persisted. Device
// and credential mappings deliberately cannot be recreated from a bare run.
func (job Job) DeliveryFingerprint(node TargetNode, outputs []ArtifactOutput, timeout int64) string {
	job = job.trimmed()
	payload, _ := json.Marshal(struct {
		Node, Key, OS, Arch, Revision, Tier string
		Generation                          int64
		Scenario, Verb                      string
		Args                                []string
		Timeout                             int64
		Device                              string
		Injections                          []CredentialInjection
		Outputs                             []ArtifactOutput
	}{
		job.NodeID, node.EnrollmentKeyDigest, node.OS, node.Arch, node.Revision, node.DeploymentTier, node.EnrollmentGeneration,
		job.Scenario, job.Verb, job.Args, timeout, job.DeviceID, job.CredentialInjections, outputs,
	})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}

func (s *service) validateCredentialInjections(ctx context.Context, job Job) error {
	if len(job.CredentialInjections) == 0 {
		return nil
	}
	if s.grants == nil {
		return ErrCredentialGrantRequired{NodeID: job.NodeID, Reason: "credential grant policy is unavailable"}
	}
	for _, injection := range job.CredentialInjections {
		if strings.TrimSpace(injection.LogicalID) == "" || strings.TrimSpace(injection.Field) == "" || strings.TrimSpace(injection.EnvName) == "" {
			return ErrCredentialGrantRequired{NodeID: job.NodeID, LogicalID: injection.LogicalID, Field: injection.Field, Reason: "logical_id, field, and env_name are required"}
		}
		_, retention, found, err := s.grants.ActiveGrant(ctx, job.NodeID, injection.LogicalID, injection.Field)
		if err != nil {
			return ErrCredentialGrantRequired{NodeID: job.NodeID, LogicalID: injection.LogicalID, Field: injection.Field, Reason: "grant lookup failed"}
		}
		if !found {
			return ErrCredentialGrantRequired{NodeID: job.NodeID, LogicalID: injection.LogicalID, Field: injection.Field, Reason: "address is not actively granted to this node"}
		}
		if retention != "ephemeral" {
			return ErrCredentialGrantRequired{NodeID: job.NodeID, LogicalID: injection.LogicalID, Field: injection.Field, Reason: "job injection requires an ephemeral grant"}
		}
	}
	return nil
}

// Admit applies the complete node/job authorization decision without causing
// side effects. Durable dispatch and channel relay both call this function so
// a command receives the same typed refusal before either path can reach a
// node. The manifest is explicit to keep tests and future manifest versions
// deterministic.
func Admit(job Job, node TargetNode, manifest []string) error {
	job = job.trimmed()
	if node.Revoked {
		return ErrNodeRevoked{ID: job.NodeID}
	}
	if node.Kind != "" && node.Kind != "agent" {
		return ErrUnsupportedNodeKind{ID: job.NodeID, Kind: node.Kind}
	}
	if job.DeploymentTier != "" && (node.DeploymentTier == "" || job.DeploymentTier != node.DeploymentTier) {
		return ErrDeploymentTierMismatch{ID: job.NodeID, Requested: job.DeploymentTier, Registered: node.DeploymentTier}
	}
	return Allow(job, node.Scopes, manifest)
}

// auditReject records a denied dispatch. It is best-effort: a rejection stands
// even if the audit write fails (the dispatch is denied regardless), but the
// record is the accountability default, so the call is always made.
func (s *service) auditReject(ctx context.Context, in DispatchInput, reason string) {
	_ = s.audit.Record(ctx, Entry{
		Actor: in.Actor, NodeID: in.Job.NodeID, Scenario: in.Job.Scenario, Verb: in.Job.Verb,
		Args: in.Job.Args, Accepted: false, Detail: reason,
	})
}

// HoldDeviceLease records the reach record a device-scoped dispatch is checked
// against. Device-control owns the lease's lifecycle; Bridge stores only the
// token and its expiry, so a released or expired token can never authorize a
// later dispatch.
func (s *service) HoldDeviceLease(_ context.Context, in HoldDeviceLeaseInput) (DeviceLease, error) {
	deviceID := strings.TrimSpace(in.DeviceID)
	token := strings.TrimSpace(in.LeaseToken)
	if deviceID == "" || token == "" {
		return DeviceLease{}, ErrDeviceLeaseInvalid{DeviceID: deviceID, Reason: "device_id and lease_token are required"}
	}
	ttl := time.Duration(in.TTLSeconds) * time.Second
	if ttl <= 0 {
		ttl = defaultDeviceLeaseTTL
	}
	expires := time.Now().UTC().Add(ttl)
	if err := s.leases.Hold(deviceID, token, strings.TrimSpace(in.Actor), expires); err != nil {
		return DeviceLease{}, ErrDeviceLeaseInvalid{DeviceID: deviceID, Reason: err.Error()}
	}
	return DeviceLease{DeviceID: deviceID, Held: true, ExpiresAt: expires}, nil
}

// ReleaseDeviceLease drops a device's reach record. It is idempotent: a token
// that does not match the held record (or no record at all) is a no-op, so a
// control plane can always release on teardown.
func (s *service) ReleaseDeviceLease(_ context.Context, in ReleaseDeviceLeaseInput) (DeviceLease, error) {
	deviceID := strings.TrimSpace(in.DeviceID)
	if deviceID == "" {
		return DeviceLease{}, ErrDeviceLeaseInvalid{Reason: "device_id is required"}
	}
	s.leases.Release(deviceID, strings.TrimSpace(in.LeaseToken))
	expires, held := s.leases.Expiry(deviceID, time.Now().UTC())
	return DeviceLease{DeviceID: deviceID, Held: held, ExpiresAt: expires}, nil
}

// GetDeviceLease answers whether a token is currently held for a device. It is
// the read a node uses to authorize a dispatched actuation against Bridge's
// reach record, so the node never trusts an unverifiable assertion (D-034).
// An empty or non-matching token, or an expired record, is reported as not held.
func (s *service) GetDeviceLease(_ context.Context, in GetDeviceLeaseInput) (DeviceLease, error) {
	deviceID := strings.TrimSpace(in.DeviceID)
	if deviceID == "" {
		return DeviceLease{}, ErrDeviceLeaseInvalid{Reason: "device_id is required"}
	}
	now := time.Now().UTC()
	held := s.leases.Held(deviceID, strings.TrimSpace(in.LeaseToken), now)
	expires, _ := s.leases.Expiry(deviceID, now)
	return DeviceLease{DeviceID: deviceID, Held: held, ExpiresAt: expires}, nil
}
