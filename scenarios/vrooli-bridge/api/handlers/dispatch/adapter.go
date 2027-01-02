package dispatch

import (
	"context"
	"errors"

	"vrooli-bridge/internal/audit"
	"vrooli-bridge/internal/dispatch"
	"vrooli-bridge/internal/queue"
	"vrooli-bridge/internal/registry"
	"vrooli-bridge/internal/runs"
)

// This file is the single translation point between the proto-free dispatch
// domain seams and the concrete registry / runs / audit / presence services and
// the channel push. The dispatch domain never imports a sibling domain or proto;
// these adapters do.

// nodeReaderAdapter projects a registry node down to the dispatch TargetNode.
type nodeReaderAdapter struct {
	svc registry.Service
}

// NodeReader shares the same projection at submission and case readback.
func NodeReader(svc registry.Service) dispatch.NodeReader {
	return nodeReaderAdapter{svc: svc}
}

func (a nodeReaderAdapter) GetTarget(ctx context.Context, id string) (dispatch.TargetNode, error) {
	n, err := a.svc.Get(ctx, id)
	if err != nil {
		var notFound registry.ErrNodeNotFound
		if errors.As(err, &notFound) {
			return dispatch.TargetNode{}, dispatch.ErrNodeNotFound{ID: id}
		}
		return dispatch.TargetNode{}, err
	}
	return dispatch.TargetNode{
		ID:                   n.ID,
		EnrollmentKeyDigest:  n.EnrollmentKeyDigest,
		EnrollmentGeneration: n.EnrollmentGeneration,
		Kind:                 n.Kind,
		Revision:             n.Revision,
		OS:                   n.OS,
		Arch:                 n.Arch,
		Scopes:               append([]string(nil), n.Scopes...),
		Revoked:              n.Revoked(),
		DeploymentTier:       n.DeploymentTier,
	}, nil
}

// runControllerAdapter wraps runs.Service for the dispatch RunController seam.
type runControllerAdapter struct {
	svc runs.Service
}

func (a runControllerAdapter) CreateRun(ctx context.Context, in dispatch.CreateRunInput) (dispatch.CreateRunResult, error) {
	run, err := a.svc.Create(ctx, runs.CreateInput{
		OwnerID:            in.OwnerID,
		RequestID:          in.RequestID,
		RequestFingerprint: in.RequestFingerprint,
		NodeID:             in.NodeID,
		Scenario:           in.Scenario,
		Verb:               in.Verb,
		Args:               in.Args,
		TimeoutSeconds:     in.TimeoutSeconds,
	})
	if err != nil {
		var conflict runs.ErrIdempotencyConflict
		if errors.As(err, &conflict) {
			return dispatch.CreateRunResult{}, dispatch.ErrIdempotencyConflict{RequestID: in.RequestID}
		}
		return dispatch.CreateRunResult{}, err
	}
	return dispatch.CreateRunResult{RunID: run.ID, Replayed: run.IdempotentReplay}, nil
}

func (a runControllerAdapter) AbortRun(ctx context.Context, runID, reason string) error {
	_, err := a.svc.Abort(ctx, runID, reason)
	return err
}

// auditSinkAdapter wraps the audit Sink for the dispatch AuditSink seam,
// translating the dispatch Entry DTO into an immutable audit.Record.
type auditSinkAdapter struct {
	sink audit.Sink
}

func (a auditSinkAdapter) Record(ctx context.Context, e dispatch.Entry) error {
	outcome := audit.OutcomeRejected
	if e.Accepted {
		outcome = audit.OutcomeAccepted
	}
	_, err := a.sink.Append(ctx, audit.Record{
		Action:   audit.ActionDispatch,
		Actor:    e.Actor,
		NodeID:   e.NodeID,
		Scenario: e.Scenario,
		Verb:     e.Verb,
		Args:     e.Args,
		Outcome:  outcome,
		Detail:   e.Detail,
		RunID:    e.RunID,
	})
	return err
}

// jobPusherAdapter routes a dispatch PushedJob through the per-node job
// scheduler (queue domain) instead of pushing to the channel directly. The
// scheduler enforces bounded concurrency: a node with a free slot is pushed
// immediately; a busy node holds the job queued (its durable run stays QUEUED
// until a slot frees). It satisfies dispatch's existing JobPusher seam — the
// (delivered, err) contract is unchanged, so a queued job reports delivered=1
// (accepted) and a node that dropped reports delivered=0 (dispatch aborts the
// run), exactly as the old direct push did.
type jobPusherAdapter struct {
	scheduler *queue.Scheduler
}

func (a jobPusherAdapter) PushJob(ctx context.Context, nodeID string, job dispatch.PushedJob) (int, error) {
	delivered, _, err := a.PushJobOutcome(ctx, nodeID, job)
	return delivered, err
}

func (a jobPusherAdapter) PushJobOutcome(ctx context.Context, nodeID string, job dispatch.PushedJob) (int, bool, error) {
	outcome, delivered, err := a.scheduler.Submit(ctx, queue.Job{
		RunID:              job.RunID,
		CaseDeadline:       job.CaseDeadline,
		Approval:           job.Approval,
		NodeID:             nodeID,
		Scenario:           job.Scenario,
		Verb:               job.Verb,
		Args:               append([]string(nil), job.Args...),
		TimeoutSeconds:     job.TimeoutSeconds,
		RequestFingerprint: job.RequestFingerprint, DeviceID: job.DeviceID,
		CredentialInjections: injectionsToQueue(job.CredentialInjections),
	})
	if errors.Is(err, queue.ErrDeliveryRefused) {
		if job.Approval != nil {
			return 0, false, dispatch.ErrCaseDenied
		}
		return 0, false, dispatch.ErrDeliveryFailed{NodeID: nodeID}
	}
	return delivered, outcome == queue.OutcomeQueued, err
}

func injectionsToQueue(in []dispatch.CredentialInjection) []queue.CredentialInjection {
	if len(in) == 0 {
		return nil
	}
	out := make([]queue.CredentialInjection, 0, len(in))
	for _, injection := range in {
		out = append(out, queue.CredentialInjection{LogicalID: injection.LogicalID, Field: injection.Field, EnvName: injection.EnvName})
	}
	return out
}
