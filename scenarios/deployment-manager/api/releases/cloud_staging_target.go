package releases

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// StagingTargetReader only re-reads the enrollment and its current server.
type StagingTargetReader interface {
	ReadStagingTarget(ctx context.Context, enrollmentKey, instanceID string) (*instancev1.GetEnrollmentReceiptResponse, error)
}

type stagingIntentRepository interface {
	stagingFence(context.Context, *Operation) (uint64, error)
}

var errStagingTarget = errors.New("no matching active staging handoff")

// ResolveStagingTarget is the read-back used by Scenario to Cloud around
// its Bridge check. The operator is authenticated again at the RPC boundary.
// Only durable owner evidence supplies the keys used with Compute Manager.
func (h *Handler) ResolveStagingTarget(ctx context.Context, req *releasesv1.ResolveStagingTargetRequest) (*releasesv1.ResolveStagingTargetResponse, error) {
	reader, ok := h.cloudComputeEnroller.(StagingTargetReader)
	store, fenced := h.repo.(stagingIntentRepository)
	if !ok || !fenced || req == nil {
		return nil, errStagingTarget
	}
	intent, err := h.stagingHandoff(ctx, req)
	if err != nil {
		return nil, err
	}
	op := intent.op
	fence, err := store.stagingFence(ctx, op)
	if err != nil {
		return nil, errStagingTarget
	}
	server, err := intent.server(ctx, reader)
	if err != nil {
		return nil, err
	}
	if !h.approvedStagingRelease(ctx, op) {
		return nil, errStagingTarget
	}
	if current, err := store.stagingFence(ctx, op); err != nil || current != fence {
		return nil, errStagingTarget
	}
	return &releasesv1.ResolveStagingTargetResponse{OperationId: op.ID, Instance: server}, nil
}

type stagingIntent struct {
	op         *Operation
	order      *instancev1.Instance
	enrollment *instancev1.EnrollmentReceipt
	target     string
}

func (h *Handler) stagingHandoff(ctx context.Context, req *releasesv1.ResolveStagingTargetRequest) (*stagingIntent, error) {
	op, err := h.repo.GetOperation(ctx, req.GetOperationId())
	if err != nil || op == nil || op.ID != req.GetOperationId() || !op.isStagingOrder() {
		return nil, errStagingTarget
	}
	if !h.approvedStagingRelease(ctx, op) {
		return nil, errStagingTarget
	}
	return op.stagingOrderForTarget(req)
}

func (op *Operation) stagingOrderForTarget(req *releasesv1.ResolveStagingTargetRequest) (*stagingIntent, error) {
	var saved durableDeployRequest
	if json.Unmarshal(op.RequestSnapshot, &saved) != nil || !op.stagingReservationTarget(saved) || !op.matchesOrderKeys(saved) {
		return nil, errStagingTarget
	}
	if !saved.matchesStagingTarget(req) {
		return nil, errStagingTarget
	}
	source, err := saved.acquisitionSource(op.ID)
	if err != nil {
		return nil, errStagingTarget
	}
	join := &instancev1.EnrollmentReceipt{}
	if protojson.Unmarshal(saved.CloudEnrollmentReceipt, join) != nil || !saved.enrolledForStaging(join) {
		return nil, errStagingTarget
	}
	return &stagingIntent{op, source.GetInstance(), join, saved.CloudTargetID}, nil
}

func (h *Handler) approvedStagingRelease(ctx context.Context, op *Operation) bool {
	if h.identity == nil || h.readiness == nil || h.operationProfileVisible == nil {
		return false
	}
	if visible, err := h.operationProfileVisible(ctx, op.ProfileID); err != nil || !visible {
		return false
	}
	release, err := h.repo.Get(ctx, op.ReleaseID)
	if err != nil || !op.belongsToRelease(release) || release.IdempotencyKey != op.IdempotencyKey {
		return false
	}
	return op.matchesStagingSnapshot(release) && h.releaseAuthorizationCheck(op.ReleaseID)(ctx) == nil
}

func (op *Operation) matchesStagingSnapshot(release *Release) bool {
	req, err := op.cloudObservationRequest()
	return err == nil && req.matchesReleaseSnapshot(release) && req.CloudRunPreflight && req.CloudCandidateSourceRevision == release.GitCommitHash
}

func (d durableDeployRequest) matchesStagingTarget(req *releasesv1.ResolveStagingTargetRequest) bool {
	return d.CloudTeardownReceipt == nil && d.CloudComputeManagerInstanceID == req.InstanceId &&
		d.CloudTargetID == req.TargetId && acquisitionManifestDigest(d.CloudManifest) == req.ManifestSha256 &&
		d.CloudCandidateReleaseDigest != "" && d.CloudCandidateReleaseDigest == req.CandidateReleaseDigest &&
		d.CloudCandidateSourceRevision != "" && d.CloudCandidateSourceRevision == req.CandidateSourceRevision &&
		d.CloudBundleSHA256 != "" && d.CloudBundleSHA256 == req.BundleSha256
}

func (d durableDeployRequest) enrolledForStaging(join *instancev1.EnrollmentReceipt) bool {
	return join.State == instancev1.EnrollmentState_ENROLLMENT_STATE_READY && join.IdempotencyKey != "" &&
		join.IdempotencyKey == d.CloudEnrollmentIdempotencyKey && join.AcquisitionIdempotencyKey == d.CloudAcquireIdempotencyKey &&
		join.InstanceId == d.CloudComputeManagerInstanceID && join.BridgeMachineId != "" &&
		join.BridgeOperationId != "" && d.CloudTargetID == "machine:"+join.BridgeMachineId
}

func (intent *stagingIntent) server(ctx context.Context, reader StagingTargetReader) (*instancev1.Instance, error) {
	current, err := reader.ReadStagingTarget(ctx, intent.enrollment.IdempotencyKey, intent.order.GetId())
	if err != nil || !proto.Equal(intent.enrollment, current.GetReceipt()) {
		return nil, errStagingTarget
	}
	live := current.GetInstance()
	if !SameProviderReservation(intent.order, live) || validateRentalBridge(intent.order, live, intent.target) != nil {
		return nil, errStagingTarget
	}
	if live.Address == "" || live.ProviderInstanceId == "" || live.State != instancev1.InstanceState_INSTANCE_STATE_RUNNING || !live.ExpiresAt.IsValid() || validateRentalLease(intent.order, live, time.Now()) != nil {
		return nil, errStagingTarget
	}
	// Do not forward a spend receipt, a tenant, owner keys or the service credential.
	return &instancev1.Instance{
		Id: live.Id, Provider: live.Provider, ProviderInstanceId: live.ProviderInstanceId, BridgeMachineId: live.BridgeMachineId,
		State: live.State, ExpiresAt: live.ExpiresAt, Address: live.Address, SshUser: live.SshUser, SshPort: live.SshPort,
	}, nil
}

// A retry may inherit a prior intent under a new worker lease. Require the
// same active lease and unchanged snapshot across each remote owner read.
func (r *SQLRepository) stagingFence(ctx context.Context, op *Operation) (uint64, error) {
	var fence uint64
	err := r.db.QueryRowContext(ctx, `
		SELECT l.fence FROM release_operations o
		JOIN release_operation_leases l ON l.operation_id=o.id
		JOIN release_operation_cloud_steps c ON c.operation_id=o.id
		JOIN releases r ON r.id=o.release_id
		WHERE o.id=$1 AND o.request_snapshot=$2 AND o.status='running' AND o.active_stage='orchestrate'
		  AND l.lease_until>CURRENT_TIMESTAMP AND c.fence>0 AND c.fence<=l.fence
		  AND c.state='intent' AND c.request_key=$3 AND c.request_digest<>''
		  AND COALESCE(c.deployment_id,'')='' AND COALESCE(c.owner_operation_id,'')=''
		  AND r.status='publishing' AND COALESCE(r.deployment_id,'')='' AND r.published_at IS NULL`,
		op.ID, string(op.RequestSnapshot), "dm-cloud:"+op.ID).Scan(&fence)
	return fence, err
}
