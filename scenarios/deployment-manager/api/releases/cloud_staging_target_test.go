package releases

import (
	"context"
	"errors"
	"testing"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	releasesv1 "github.com/vrooli/vrooli/packages/proto/gen/go/deployment-manager/v1/releases"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

// Stop a real, leased staging worker at the exact point the cloud owner
// checks its destination. The callback has no worker context or lease.
type stagingProbe struct {
	admittedRental
	repo    *SQLRepository
	h       *Handler
	waiting chan error
	finish  chan struct{}
	live    *instancev1.GetEnrollmentReceiptResponse
	request *releasesv1.ResolveStagingTargetRequest
	changes func(*instancev1.GetEnrollmentReceiptResponse)
	reads   int
}

func (p *stagingProbe) RunDeploy(ctx context.Context, req DeployRequest) (*DeployResult, error) {
	p.waiting <- p.prepare(ctx, req)
	<-p.finish
	return nil, errors.New("stop at the owner handoff")
}

func (p *stagingProbe) prepare(ctx context.Context, req DeployRequest) error {
	if err := p.repo.UpdateStatus(ctx, req.ReleaseID, StatusPublishing); err != nil {
		return err
	}
	step := CloudStep{OperationID: req.OperationID, RequestKey: "dm-cloud:" + req.OperationID, RequestDigest: "approved", State: "intent"}
	if err := p.repo.RecordCloudStep(ctx, step); err != nil {
		return err
	}
	order, err := req.acquisitionSnapshot().acquisitionSource(req.OperationID)
	if err != nil {
		return err
	}
	enrollment := new(instancev1.EnrollmentReceipt)
	if err := protojson.Unmarshal(req.CloudEnrollmentReceipt, enrollment); err != nil {
		return err
	}
	order.Instance.BridgeMachineId = enrollment.BridgeMachineId
	order.Instance.RemainingSeconds -= 10
	p.live = &instancev1.GetEnrollmentReceiptResponse{Instance: order.Instance, Receipt: enrollment}
	p.request = &releasesv1.ResolveStagingTargetRequest{OperationId: req.OperationID, InstanceId: req.CloudComputeManagerInstanceID,
		TargetId: req.CloudTargetID, ManifestSha256: acquisitionManifestDigest(req.CloudManifest),
		CandidateReleaseDigest: req.CloudCandidateReleaseDigest, CandidateSourceRevision: req.CloudCandidateSourceRevision, BundleSha256: req.CloudBundleSHA256}
	return nil
}

func (p *stagingProbe) ReadStagingTarget(ctx context.Context, key, id string) (*instancev1.GetEnrollmentReceiptResponse, error) {
	if _, ok := operationLeaseFromContext(ctx); ok || key != p.live.Receipt.IdempotencyKey || id != p.live.Instance.Id {
		return nil, errors.New("unexpected lease or enrollment lookup")
	}
	p.reads++
	current := proto.CloneOf(p.live)
	if p.changes != nil {
		p.changes(current)
	}
	return current, nil
}

func pausedStagingTarget(t *testing.T) *stagingProbe {
	t.Helper()
	p := &stagingProbe{admittedRental: admittedRental{&rentalReadback{expiry: time.Now().UTC().Add(time.Hour)}}, waiting: make(chan error, 1), finish: make(chan struct{})}
	repo, h, id := startRentalReadback(t, p)
	rentalReadbackSnapshot(t, repo, id, "enrolling")
	p.repo, p.h = repo, h
	h.orch = p
	h.WithOperationProfileVisibility(func(_ context.Context, id string) (bool, error) { return id == CloudA2ProfileID, nil })
	resumeRentalReadback(t, h, id)
	rentalReadbackSnapshot(t, repo, id, "enrolling")
	resumeRentalReadback(t, h, id)
	t.Cleanup(func() { close(p.finish); settledOrder(t, repo, id, "orchestrate") })
	select {
	case err := <-p.waiting:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("owner handoff was not reached")
	}
	return p
}

func TestManagedStagingTargetRequiresExactIntent(t *testing.T) {
	p := pausedStagingTarget(t)
	p.assertExactServer(t)
	for name, change := range map[string]func(*releasesv1.ResolveStagingTargetRequest){
		"operation": func(r *releasesv1.ResolveStagingTargetRequest) { r.OperationId += "x" },
		"server":    func(r *releasesv1.ResolveStagingTargetRequest) { r.InstanceId += "x" },
		"machine":   func(r *releasesv1.ResolveStagingTargetRequest) { r.TargetId += "x" },
		"manifest":  func(r *releasesv1.ResolveStagingTargetRequest) { r.ManifestSha256 += "x" },
		"candidate": func(r *releasesv1.ResolveStagingTargetRequest) { r.CandidateReleaseDigest += "x" },
		"commit":    func(r *releasesv1.ResolveStagingTargetRequest) { r.CandidateSourceRevision += "x" },
		"bundle":    func(r *releasesv1.ResolveStagingTargetRequest) { r.BundleSha256 += "x" },
	} {
		t.Run(name, func(t *testing.T) {
			req := proto.CloneOf(p.request)
			change(req)
			if result, err := p.h.ResolveStagingTarget(t.Context(), req); err == nil || result != nil || p.reads != 1 {
				t.Fatal("unbound request reached owner")
			}
		})
	}
}

func TestManagedStagingTargetRequiresCurrentOwner(t *testing.T) {
	p := pausedStagingTarget(t)
	for name, change := range map[string]func(*instancev1.GetEnrollmentReceiptResponse){
		"enrollment": func(r *instancev1.GetEnrollmentReceiptResponse) { r.Receipt.BridgeOperationId += "x" },
		"state": func(r *instancev1.GetEnrollmentReceiptResponse) {
			r.Instance.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
		},
		"clock":    func(r *instancev1.GetEnrollmentReceiptResponse) { r.Instance.RemainingSeconds = 0 },
		"provider": func(r *instancev1.GetEnrollmentReceiptResponse) { r.Instance.ProviderInstanceId += "x" },
		"machine":  func(r *instancev1.GetEnrollmentReceiptResponse) { r.Instance.BridgeMachineId += "x" },
		"address":  func(r *instancev1.GetEnrollmentReceiptResponse) { r.Instance.Address = "192.0.2.3" },
	} {
		t.Run(name, func(t *testing.T) {
			p.changes = change
			if result, err := p.h.ResolveStagingTarget(t.Context(), p.request); err == nil || result != nil {
				t.Fatal("changed owner facts accepted")
			}
		})
	}
	original := p.h.readiness
	p.changes = func(*instancev1.GetEnrollmentReceiptResponse) {
		p.h.readiness = func(context.Context, string) (*ReadinessApproval, error) { return nil, errors.New("revoked") }
	}
	if result, err := p.h.ResolveStagingTarget(t.Context(), p.request); err == nil || result != nil {
		t.Fatal("revoked readiness accepted")
	}
	p.h.readiness = original
	p.changes = func(*instancev1.GetEnrollmentReceiptResponse) {
		if _, err := p.repo.db.ExecContext(t.Context(), "UPDATE release_operation_cloud_steps SET state='deployment_ready',deployment_id='assigned' WHERE operation_id=?", p.request.OperationId); err != nil {
			t.Fatal(err)
		}
	}
	if result, err := p.h.ResolveStagingTarget(t.Context(), p.request); err == nil || result != nil {
		t.Fatal("completed handoff accepted")
	}
}

func (p *stagingProbe) assertExactServer(t *testing.T) {
	t.Helper()
	target, err := p.h.ResolveStagingTarget(t.Context(), p.request)
	if err != nil {
		t.Fatal(err)
	}
	if target.OperationId != p.request.OperationId || target.Instance.Id != p.request.InstanceId || target.Instance.BridgeMachineId != p.live.Receipt.BridgeMachineId {
		t.Fatal("unexpected staging target")
	}
	if target.Instance.SpendIdempotencyKey != "" || target.Instance.RemainingSeconds != 0 || target.Instance.Tenant != "" {
		t.Fatal("private purchase details leaked")
	}
}

func TestManagedStagingRejectsLeaseChangeDuringLookup(t *testing.T) {
	p := pausedStagingTarget(t)
	p.changes = func(*instancev1.GetEnrollmentReceiptResponse) {
		// Model transfer to a new worker while Compute Manager is reading.
		// Restore the local test lease so the paused worker can close normally.
		if _, err := p.repo.db.ExecContext(t.Context(), "UPDATE release_operation_leases SET fence=fence+1 WHERE operation_id=?", p.request.OperationId); err != nil {
			t.Fatal(err)
		}
		deferRestore := func() {
			if _, err := p.repo.db.ExecContext(context.Background(), "UPDATE release_operation_leases SET fence=fence-1 WHERE operation_id=?", p.request.OperationId); err != nil {
				t.Error(err)
			}
		}
		t.Cleanup(deferRestore)
	}
	if result, err := p.h.ResolveStagingTarget(t.Context(), p.request); err == nil || result != nil || p.reads != 1 {
		t.Fatal("handed off a target after losing its lease")
	}
}
