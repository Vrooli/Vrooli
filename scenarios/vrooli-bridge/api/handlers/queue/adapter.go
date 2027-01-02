package queue

import (
	"context"
	"fmt"
	"time"

	"vrooli-bridge/handlers/runaccess"
	"vrooli-bridge/internal/channelsign"
	internalCompanion "vrooli-bridge/internal/companion"
	"vrooli-bridge/internal/dispatch"
	internalInteractive "vrooli-bridge/internal/interactive"
	"vrooli-bridge/internal/presence"
	"vrooli-bridge/internal/queue"
	"vrooli-bridge/internal/relay"
	"vrooli-bridge/internal/runs"
	internalScenario "vrooli-bridge/internal/scenario"

	"github.com/google/uuid"
	"github.com/vrooli/api-core/nodecaller"
	"github.com/vrooli/api-core/nodereach/jobcase"
	"github.com/vrooli/platform-go/nodestate"
	"google.golang.org/protobuf/types/known/timestamppb"

	channelv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/channel"
	companionv1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/companion"
	interactivev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/interactive"
	queuev1 "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-bridge/v1/queue"
)

// This file is the single translation point between the proto-free queue
// scheduler (its Job/Entry DTOs + Pusher/Aborter seams) and the concrete channel
// push, the runs service, and the proto wire types. The queue scheduler never
// imports proto or a sibling domain; these adapters do.

// channelPusher delivers a scheduled job to the node's held dial-out channel by
// translating queue.Job → channel.JobPush ServerFrame → signed envelope →
// presence-hub push. It satisfies the queue.Pusher seam. Every frame is signed
// with the control-plane identity key so the node verifies it against the pinned
// key before acting (SECURITY.md boundary 2).
type channelPusher struct {
	nodes  dispatch.NodeReader
	hub    *presence.Hub
	signer channelsign.Signer
}

// NewChannelPusher constructs the queue.Pusher that pushes signed JobPush frames.
func NewChannelPusher(hub *presence.Hub, signer channelsign.Signer, nodes dispatch.NodeReader) queue.Pusher {
	return channelPusher{hub: hub, signer: signer, nodes: nodes}
}

var _ queue.Pusher = channelPusher{}

// Read current authority at the last handoff. A queued job only retains
// typed input and the original decision digest. The current manifest owns
// output declarations, including after a controller restart.
func (p channelPusher) review(ctx context.Context, job queue.Job) ([]dispatch.ArtifactOutput, error) {
	if p.nodes == nil || job.RequestFingerprint == "" {
		return nil, queue.ErrDeliveryRefused
	}
	node, err := p.nodes.GetTarget(ctx, job.NodeID)
	if err != nil || node.ID != job.NodeID || node.Kind != "agent" || node.EnrollmentKeyDigest == "" {
		return nil, queue.ErrDeliveryRefused
	}
	current := dispatch.Job{NodeID: job.NodeID, Scenario: job.Scenario, Verb: job.Verb, Args: job.Args, TimeoutSeconds: job.TimeoutSeconds, DeviceID: job.DeviceID}
	for _, injection := range job.CredentialInjections {
		current.CredentialInjections = append(current.CredentialInjections, dispatch.CredentialInjection{LogicalID: injection.LogicalID, Field: injection.Field, EnvName: injection.EnvName})
	}
	manifest, all, err := dispatch.BuildManifest()
	if err != nil || dispatch.Admit(current, node, manifest) != nil {
		return nil, queue.ErrDeliveryRefused
	}
	outputs := all[current.Verb]
	health, ok := p.hub.Health(job.NodeID)
	if runaccess.CheckWorker(health, node, current, outputs) != nil {
		return nil, queue.ErrDeliveryRefused
	}
	if claim := job.Approval; claim != nil {
		current.RequestID = claim.RequestID
		until, err := current.Case(node).Check(claim.Subject, claim.Scope)
		if err != nil || claim.Scope != job.RequestFingerprint || claim.EnrollmentGeneration != node.EnrollmentGeneration ||
			!until.Equal(job.CaseDeadline) || !ok || health.Details[jobcase.Capability] != jobcase.CapabilityVersion ||
			!allowsCase(health, job.Verb) || job.DeviceID != "" || len(job.CredentialInjections) != 0 {
			return nil, queue.ErrDeliveryRefused
		}
		if current.Verb == jobcase.Inventory {
			return nil, nil
		}
		out, ok := dispatch.CaseOutput(job.Verb, outputs)
		if !ok {
			return nil, queue.ErrDeliveryRefused
		}
		return []dispatch.ArtifactOutput{out}, nil
	}
	if !job.CaseDeadline.IsZero() || current.DeliveryFingerprint(node, outputs, job.TimeoutSeconds) != job.RequestFingerprint {
		return nil, queue.ErrDeliveryRefused
	}
	return outputs, nil
}

func (p channelPusher) Push(ctx context.Context, job queue.Job) (int, error) {
	outputs, err := p.review(ctx, job)
	if err != nil {
		return 0, err
	}
	push := &channelv1.JobPush{
		RunId: job.RunID, Scenario: job.Scenario, Verb: job.Verb,
		Args: append([]string(nil), job.Args...), TimeoutSeconds: job.TimeoutSeconds,
		Outputs:              outputsToProto(outputs),
		CredentialInjections: injectionsToProto(job.CredentialInjections),
	}
	frame := &channelv1.ServerFrame{FrameId: uuid.NewString(), Payload: &channelv1.ServerFrame_Job{Job: push}}
	if claim := job.Approval; claim != nil {
		frame.Payload = &channelv1.ServerFrame_ReviewedJob{ReviewedJob: &channelv1.ReviewedJob{
			Job: push, Subject: claim.Subject, RequestId: claim.RequestID, Scope: claim.Scope, EnrollmentGeneration: claim.EnrollmentGeneration,
		}}
	}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return 0, fmt.Errorf("%w: sign job: %w", queue.ErrDeliveryRefused, err)
	}
	if ctx.Err() != nil || (!job.CaseDeadline.IsZero() && time.Until(job.CaseDeadline) < time.Duration(job.TimeoutSeconds)*time.Second) {
		return 0, nil
	}
	return p.hub.PushSingleFrame(job.NodeID, frame.GetFrameId(), payload), nil
}

func allowsCase(health presence.HealthSnapshot, verb string) bool {
	switch health.OwnLimit {
	case nodestate.LevelLook:
		return verb == jobcase.Inventory
	case nodestate.LevelOperate:
		if health.ReadingsOnly {
			return false
		}
		switch verb {
		case jobcase.Inventory, jobcase.Validate, jobcase.QualifyWindows:
			return true
		case jobcase.LifecycleQualify:
			return health.Details[jobcase.LabProfile] == jobcase.DisposableLab && health.Details[jobcase.Capability] == jobcase.CapabilityVersion
		default:
			return false
		}
	case "":
		return !health.ReadingsOnly && (verb == jobcase.Inventory || verb == jobcase.Validate || verb == jobcase.QualifyWindows)
	default:
		return false
	}
}

func injectionsToProto(in []queue.CredentialInjection) []*channelv1.CredentialInjection {
	if len(in) == 0 {
		return nil
	}
	out := make([]*channelv1.CredentialInjection, 0, len(in))
	for _, injection := range in {
		out = append(out, &channelv1.CredentialInjection{LogicalId: injection.LogicalID, Field: injection.Field, EnvName: injection.EnvName})
	}
	return out
}

func (p channelPusher) IsAvailable(nodeID string) bool { return p.hub.WorkReady(nodeID) }

func outputsToProto(outputs []dispatch.ArtifactOutput) []*channelv1.ArtifactOutput {
	if len(outputs) == 0 {
		return nil
	}
	out := make([]*channelv1.ArtifactOutput, 0, len(outputs))
	for _, output := range outputs {
		out = append(out, &channelv1.ArtifactOutput{
			Name: output.Name, MediaType: output.MediaType, OutputFlag: output.OutputFlag, MaxBytes: output.MaxBytes,
		})
	}
	return out
}

// channelCanceller pushes a signed AbortJob frame to a node so it STOPS an
// in-flight run (OT-P1-004 node-side cancel). It satisfies the runs.Canceller
// seam.
type channelCanceller struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

// NewChannelCanceller constructs the runs.Canceller that pushes signed AbortJob
// frames.
func NewChannelCanceller(hub *presence.Hub, signer channelsign.Signer) runs.Canceller {
	return channelCanceller{hub: hub, signer: signer}
}

var _ runs.Canceller = channelCanceller{}

func (c channelCanceller) CancelJob(_ context.Context, nodeID, runID, reason string) (int, error) {
	frame := &channelv1.ServerFrame{
		FrameId: uuid.NewString(),
		Payload: &channelv1.ServerFrame_Abort{
			Abort: &channelv1.AbortJob{RunId: runID, Reason: reason},
		},
	}
	payload, err := channelsign.Marshal(c.signer, frame)
	if err != nil {
		return 0, err
	}
	return c.hub.PushFrame(nodeID, frame.GetFrameId(), payload), nil
}

// channelRelayPusher carries the short-lived relay request over the same
// signed, node-owned SSE channel as durable jobs. Keeping this adapter beside
// the job pusher makes the wire translation single-purpose and ensures relay
// frames are covered by the control-plane signature before they leave Bridge.
type channelRelayPusher struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

// interactiveSignalPusher carries opaque browser/companion signals over the
// same signed SSE channel as relay and session frames.
type interactiveSignalPusher struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

func NewInteractiveSignalPusher(hub *presence.Hub, signer channelsign.Signer) internalInteractive.SignalPusher {
	return interactiveSignalPusher{hub: hub, signer: signer}
}

func NewInteractiveRevokePusher(hub *presence.Hub, signer channelsign.Signer) internalInteractive.RevokePusher {
	return interactiveRevokePusher{hub: hub, signer: signer}
}

type interactiveRevokePusher struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

func (p interactiveRevokePusher) PushInteractiveRevoke(ctx context.Context, grant *interactivev1.ChannelGrant, reason string) error {
	if grant == nil || grant.GetChannelId() == "" || grant.GetNodeId() == "" || grant.GetSurface().GetTarget() == nil {
		return fmt.Errorf("invalid interactive revoke grant")
	}
	revocation := &channelv1.InteractiveRevoke{
		ChannelId: grant.GetChannelId(), NodeId: grant.GetNodeId(), Surface: grant.GetSurface(),
		SessionId: grant.GetSessionId(), LeaseId: grant.GetLeaseId(), LeaseEpoch: grant.GetLeaseEpoch(),
		Reason: reason,
	}
	frame := &channelv1.ServerFrame{FrameId: uuid.NewString(), Payload: &channelv1.ServerFrame_InteractiveRevoke{InteractiveRevoke: revocation}}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return err
	}
	if p.hub.PushFrame(grant.GetNodeId(), frame.GetFrameId(), payload) == 0 {
		return fmt.Errorf("node %q is not accepting interactive revocation", grant.GetNodeId())
	}
	return nil
}

func (p interactiveSignalPusher) PushInteractiveSignal(_ context.Context, nodeID string, signal *channelv1.InteractiveSignal) error {
	frame := &channelv1.ServerFrame{FrameId: uuid.NewString(), Payload: &channelv1.ServerFrame_InteractiveSignal{InteractiveSignal: signal}}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return err
	}
	if p.hub.PushFrame(nodeID, frame.GetFrameId(), payload) == 0 {
		return fmt.Errorf("node %q is not accepting interactive signals", nodeID)
	}
	return nil
}

type companionCommandPusher struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

func NewCompanionCommandPusher(hub *presence.Hub, signer channelsign.Signer) internalCompanion.CommandPusher {
	return companionCommandPusher{hub: hub, signer: signer}
}

func (p companionCommandPusher) PushCompanionCommand(_ context.Context, nodeID string, command *companionv1.CompanionCommand) error {
	if command == nil || command.GetNodeId() != nodeID || command.GetOperationId() == "" {
		return fmt.Errorf("invalid companion command")
	}
	frame := &channelv1.ServerFrame{FrameId: uuid.NewString(), Payload: &channelv1.ServerFrame_CompanionCommand{CompanionCommand: command}}
	if command.GetServiceId() != "" {
		// An agent that knows only the desktop companion ignores this frame. It
		// would act on the other one as if the desktop were meant.
		frame.Payload = &channelv1.ServerFrame_ServiceCommand{ServiceCommand: command}
	}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return err
	}
	if p.hub.PushFrame(nodeID, frame.GetFrameId(), payload) == 0 {
		return fmt.Errorf("node %q is not accepting companion commands", nodeID)
	}
	return nil
}

func NewChannelRelayPusher(hub *presence.Hub, signer channelsign.Signer) relay.Pusher {
	return channelRelayPusher{hub: hub, signer: signer}
}

type channelScenarioPusher struct {
	hub    *presence.Hub
	signer channelsign.Signer
}

// NewChannelScenarioPusher delivers opaque request bytes over the signed
// scenario-request frame. The proxy service performs admission and bounds
// checks before this adapter is reached.
func NewChannelScenarioPusher(hub *presence.Hub, signer channelsign.Signer) internalScenario.Pusher {
	return channelScenarioPusher{hub: hub, signer: signer}
}

func (p channelScenarioPusher) Push(_ context.Context, nodeID string, request internalScenario.Request) (int, error) {
	var caller *channelv1.SignedCaller
	if request.Subject != "" {
		procedure := request.HTTPPath
		if procedure == "" {
			procedure = request.Service + "/" + request.Method
		}
		sign := nodecaller.Sign
		if request.App {
			sign = nodecaller.SignApp
		}
		var err error
		if caller, err = sign(p.signer, nodeID, request.Scenario, procedure, request.Subject, request.Body, time.Now()); err != nil {
			return 0, err
		}
	}
	frame := &channelv1.ServerFrame{
		FrameId: uuid.NewString(),
		Payload: &channelv1.ServerFrame_ScenarioRequest{ScenarioRequest: &channelv1.ScenarioRequest{
			CorrelationId: request.CorrelationID, Scenario: request.Scenario, Service: request.Service,
			Method: request.Method, Request: append([]byte(nil), request.Body...), TimeoutSeconds: request.TimeoutSeconds,
			MaxResponseBytes: request.MaxResponseBytes, HttpMethod: request.HTTPMethod, HttpPath: request.HTTPPath,
			Caller: caller,
		}},
	}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return 0, err
	}
	return p.hub.PushFrame(nodeID, frame.GetFrameId(), payload), nil
}

var _ relay.Pusher = channelRelayPusher{}

func (p channelRelayPusher) Push(_ context.Context, nodeID string, request relay.Request) (int, error) {
	frame := &channelv1.ServerFrame{
		FrameId: uuid.NewString(),
		Payload: &channelv1.ServerFrame_Relay{Relay: &channelv1.RelayRequest{
			CorrelationId:    request.CorrelationID,
			Scenario:         request.Scenario,
			Command:          request.Command,
			Args:             append([]string(nil), request.Args...),
			TimeoutSeconds:   request.TimeoutSeconds,
			MaxResponseBytes: request.MaxResponseBytes,
		}},
	}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return 0, err
	}
	return p.hub.PushFrame(nodeID, frame.GetFrameId(), payload), nil
}

// Route reports the constrained-network fallback used by this adapter. The
// cost unit is one signed relay frame; callers also receive measured latency
// from the relay service, so no network estimate is presented as fact.
func (channelRelayPusher) Route(context.Context, string, relay.Request) (string, uint64) {
	return "bridge-channel", 1
}

func (p channelRelayPusher) Cancel(_ context.Context, nodeID, correlationID, reason string) (int, error) {
	frame := &channelv1.ServerFrame{
		FrameId: uuid.NewString(),
		Payload: &channelv1.ServerFrame_RelayCancel{RelayCancel: &channelv1.RelayCancel{
			CorrelationId: correlationID,
			Reason:        reason,
		}},
	}
	payload, err := channelsign.Marshal(p.signer, frame)
	if err != nil {
		return 0, err
	}
	return p.hub.PushFrame(nodeID, frame.GetFrameId(), payload), nil
}

// runsAborter wraps the runs service for the queue.Aborter seam (abort a run
// whose queued promotion could not be delivered).
type runsAborter struct {
	svc runs.Service
}

// NewAborter constructs the queue.Aborter that aborts undeliverable queued runs.
func NewAborter(svc runs.Service) queue.Aborter {
	return runsAborter{svc: svc}
}

var _ queue.Aborter = runsAborter{}

func (a runsAborter) Abort(ctx context.Context, runID, reason string) error {
	_, err := a.svc.Abort(ctx, runID, reason)
	return err
}

type durableRunStore struct{ svc runs.Service }

// NewDurableStore projects the runs domain into the queue's persistence seam.
// The scheduler remains proto-free and can be tested with an in-memory store,
// while production reconstructs its queue from the same SQLite-backed runs.
func NewDurableStore(svc runs.Service) queue.DurableStore { return durableRunStore{svc: svc} }

func (s durableRunStore) Load(ctx context.Context) ([]queue.DurableEntry, error) {
	all, err := s.svc.List(ctx, runs.ListFilter{
		Statuses: []runs.RunStatus{runs.StatusQueued, runs.StatusRunning, runs.StatusPushed, runs.StatusAcked, runs.StatusCancelRequested, runs.StatusUncertain},
		Limit:    1000,
	})
	if err != nil {
		return nil, err
	}
	out := make([]queue.DurableEntry, 0, len(all))
	for _, run := range all {
		var deadline time.Time
		if run.HasCaseFingerprint() {
			deadline, err = jobcase.Deadline(run.RequestFingerprint)
			if err != nil {
				return nil, fmt.Errorf("invalid case deadline on run %q: %w", run.ID, err)
			}
		}
		state := queue.StateRunning
		if run.Status == runs.StatusQueued {
			state = queue.StateQueued
		}
		out = append(out, queue.DurableEntry{
			Job:   queue.Job{RunID: run.ID, RequestFingerprint: run.RequestFingerprint, CaseDeadline: deadline, NodeID: run.NodeID, Scenario: run.Scenario, Verb: run.Verb, Args: append([]string(nil), run.Args...), TimeoutSeconds: run.TimeoutSeconds},
			State: state, EnqueuedAt: run.QueuedSince, StartedAt: run.StartedAt,
			PushedAt: run.PushedAt, AckedAt: run.AckedAt, LeaseExpiresAt: run.DeliveryLeaseExpiresAt,
			DeliveryAttempts: run.DeliveryAttempts, Acked: !run.AckedAt.IsZero(),
			CancelRequestedAt: run.CancelRequestedAt, CancellationConfirmed: run.CancellationConfirmed,
			Uncertain: run.Status == runs.StatusUncertain, CancelReason: run.StatusReason,
		})
	}
	return out, nil
}

func (s durableRunStore) MarkQueued(ctx context.Context, runID string, at time.Time, detail ...string) error {
	reason := ""
	if len(detail) > 0 {
		reason = detail[0]
	}
	return s.svc.MarkDeliveryState(ctx, runID, runs.StatusQueued, reason, at)
}

func (s durableRunStore) MarkPushed(ctx context.Context, runID string, at, leaseExpiresAt time.Time) error {
	return s.svc.MarkDeliveryState(ctx, runID, runs.StatusPushed, "", at, leaseExpiresAt)
}

func (s durableRunStore) MarkFailedDelivery(ctx context.Context, runID, reason string, at time.Time) error {
	return s.svc.MarkDeliveryState(ctx, runID, runs.StatusFailedDelivery, reason, at)
}

func (s durableRunStore) MarkUncertain(ctx context.Context, runID, reason string, at time.Time) error {
	return s.svc.MarkDeliveryState(ctx, runID, runs.StatusUncertain, reason, at)
}

// ---- snapshot -> proto translations (api-steer §7) ----

func nodeQueueToProto(nq queue.NodeQueue) *queuev1.NodeQueue {
	out := &queuev1.NodeQueue{
		NodeId:           nq.NodeID,
		ConcurrencyLimit: int32(nq.ConcurrencyLimit),
		Running:          int32(nq.Running),
		Queued:           int32(nq.Queued),
		Entries:          make([]*queuev1.QueueEntry, 0, len(nq.Entries)),
	}
	for _, e := range nq.Entries {
		out.Entries = append(out.Entries, entryToProto(e))
	}
	return out
}

func entryToProto(e queue.Entry) *queuev1.QueueEntry {
	out := &queuev1.QueueEntry{
		RunId:    e.Job.RunID,
		NodeId:   e.Job.NodeID,
		Scenario: e.Job.Scenario,
		Verb:     e.Job.Verb,
		Args:     append([]string(nil), e.Job.Args...),
		State:    stateToProto(e.State),
		Position: int32(e.Position),
	}
	if !e.EnqueuedAt.IsZero() {
		out.EnqueuedAt = timestamppb.New(e.EnqueuedAt)
	}
	if !e.StartedAt.IsZero() {
		out.StartedAt = timestamppb.New(e.StartedAt)
	}
	return out
}

func stateToProto(s queue.State) queuev1.QueueState {
	switch s {
	case queue.StateQueued:
		return queuev1.QueueState_QUEUE_STATE_QUEUED
	case queue.StateRunning:
		return queuev1.QueueState_QUEUE_STATE_RUNNING
	default:
		return queuev1.QueueState_QUEUE_STATE_UNSPECIFIED
	}
}
