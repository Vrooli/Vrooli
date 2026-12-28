package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
)

type reservedServer struct{}

func (reservedServer) AcquireCloudCompute(_ context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	return fixtureAcquireResult(DeployRequest{CloudAcquireIdempotencyKey: req.IdempotencyKey}), nil
}

func retirementResponse(t *testing.T, id string, state instancev1.ReleaseState) *CloudReleaseResult {
	t.Helper()
	raw, err := protojson.Marshal(&instancev1.ReleaseReceipt{IdempotencyKey: "dm-release:" + id, Owner: "deployment-manager", InstanceId: "cm-fixture-1", Provider: "hetzner", ProviderInstanceId: "hetzner-server-fixture-1", Action: "release", State: state})
	if err != nil {
		t.Fatal(err)
	}
	return &CloudReleaseResult{Receipt: raw}
}

func retirementCall(t *testing.T, h *Handler, id, query string, want int) *Operation {
	t.Helper()
	w := httptest.NewRecorder()
	h.RequestCloudTeardown(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/"+query, nil), map[string]string{"operation_id": id}))
	if w.Code != want {
		t.Fatalf("retirement %s: status %d want %d, %s", query, w.Code, want, w.Body)
	}
	if want != 200 {
		return nil
	}
	var op Operation
	if err := json.Unmarshal(w.Body.Bytes(), &op); err != nil {
		t.Fatal(err)
	}
	return &op
}

// Stop the actual staging worker after the order and before enrollment. The
// saved review remains valid as history, but new evidence prevents resume.
func stoppedReservation(t *testing.T, cm *releaseConsumerFixture) (*Handler, *SQLRepository, string) {
	t.Helper()
	repo, body, qualification, _, _ := stagingQualification(t)
	body.Platforms = []string{"linux-x64"}
	body.ReleaseVersion = "1.0.0"
	body.ReadinessReviewKey = "review-a"
	var reads atomic.Int32
	approved := time.Now().UTC()
	lookup := func(_ context.Context, key string) (*ReadinessApproval, error) {
		digest := "sha256:evidence"
		if n := reads.Add(1); n == 5 {
			return nil, nil
		} else if n > 5 {
			digest = "sha256:refreshed"
		}
		return &ReadinessApproval{Key: key, ProfileID: CloudA2ProfileID, CandidateCommit: body.GitCommitHash, ArtifactDigest: body.ArtifactDigest,
			CandidateID: body.CandidateID, DestinationRevisionID: body.DestinationRevisionID, AuthorizationEpoch: 1, Channel: "staging", Targets: body.Platforms,
			PolicyVersion: 4, PolicyDigest: "sha256:policy", EvidenceSetDigest: digest, Status: "approved", ApprovedAt: &approved}, nil
	}
	allow := func(context.Context) error { return nil }
	h := NewHandler(repo, newMockLPBSConfig(), nil, &mockOrch{}, nil).WithAuthorization(allow).WithReadAuthorization(allow).WithExecutionAuthorization(allow).
		WithReadinessLookup(lookup).WithIdentityRepository(repo).WithCloudQualification(cloudQualificationStub{qualification}).WithDurableOperations(true).
		WithCloudComputeAcquirer(reservedServer{}).WithCloudComputeEnroller(&enrollFixture{}).WithCloudComputeReleaser(cm)
	raw, _ := json.Marshal(body)
	w := httptest.NewRecorder()
	h.Start(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw)), map[string]string{"id": CloudA2ProfileID}))
	var out Operation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &out) != nil {
		t.Fatalf("start: %d %s", w.Code, w.Body)
	}
	op := settledOrder(t, repo, out.ID, "cloud_admission")
	hydrateOperationCloudComputeRefs(op)
	if op.CloudAcquireReceipt == nil {
		t.Fatal("missing acquisition receipt")
	}
	return h, repo, out.ID
}

func TestCancelStagingReservation(t *testing.T) {
	cm := &releaseConsumerFixture{}
	h, repo, id := stoppedReservation(t, cm)
	resume := func(want int) {
		w := httptest.NewRecorder()
		h.ResumeCloudOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
		if w.Code != want {
			t.Fatalf("resume status %d want %d: %s", w.Code, want, w.Body)
		}
	}
	resume(412)
	retirementCall(t, h, id, "", 409)
	retirementCall(t, h, id, "?intent=check", 409)
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_PENDING)
	op := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if op.Status != OperationCanceled || op.ActiveStage != reservationCanceled || op.CloudTeardownReceipt.State != "pending" {
		t.Fatalf("reservation still active or receipt missing: %+v", op)
	}
	if cm.calls != 1 || !cm.request.AllowRelease || cm.request.IdempotencyKey != "dm-release:"+id {
		t.Fatalf("unexpected dispatch %+v", cm)
	}
	var events int
	if err := repo.db.QueryRowContext(context.Background(), "SELECT count(*) FROM release_operation_events WHERE operation_id=? AND active_stage='reservation-canceled'", id).Scan(&events); err != nil || events != 1 {
		t.Fatalf("cancellation events=%d, err=%v", events, err)
	}
	resume(409)
	verifyRetirementLookup(t, h, id, cm)
}

func verifyRetirementLookup(t *testing.T, h *Handler, id string, cm *releaseConsumerFixture) {
	t.Helper()
	cm.err = context.DeadlineExceeded
	retirementCall(t, h, id, "?intent=check", 503)
	if cm.request.AllowRelease {
		t.Fatal("lost lookup authorized another retirement")
	}
	cm.err = nil
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
	w := httptest.NewRecorder()
	h.GetOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/", nil), map[string]string{"operation_id": id}))
	var local Operation
	if json.Unmarshal(w.Body.Bytes(), &local) != nil || local.CloudTeardownReceipt.State != "pending" || cm.calls != 2 {
		t.Fatal("passive refresh changed the saved receipt or contacted Compute Manager")
	}
	updated := retirementCall(t, h, id, "?intent=check", 200)
	if updated.CloudTeardownReceipt.State != "released" || cm.calls != 3 || cm.request.AllowRelease || cm.request.IdempotencyKey != "dm-release:"+id {
		t.Fatalf("readback %+v owner %+v", updated, cm)
	}
	retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if cm.calls != 3 {
		t.Fatal("terminal replay contacted owner")
	}
}

func TestCancelStagingReservationGuards(t *testing.T) {
	for _, tc := range []struct{ name, sql string }{
		{"deployment intent", `INSERT INTO release_operation_cloud_steps (operation_id,fence,request_key,request_digest,state) VALUES (?,1,'step','digest','intent')`},
		{"deployed release", `UPDATE releases SET deployment_id='active' WHERE id=(SELECT release_id FROM release_operations WHERE id=?)`},
		{"past orchestration", `INSERT INTO release_operation_events(event_id,operation_id,fence,status,active_stage) VALUES ('started',?,1,'running','orchestrate')`},
		{"changed receipt", `UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_acquire_receipt.source_receipt_fingerprint','other') WHERE id=?`},
		{"preexisting server", `UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_existing_deployment_id','production') WHERE id=?`},
		{"uncertain deployment", `UPDATE release_operations SET status='ambiguous',active_stage='reconcile' WHERE id=?`},
		{"canceled managed server", `UPDATE release_operations SET status='canceled',active_stage='other' WHERE id=?`},
		{"event write failed", `INSERT INTO release_operation_events(event_id,operation_id,fence,status,active_stage) SELECT 'cancel:'||id,id,1,'failed','conflict' FROM release_operations WHERE id=?`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cm := &releaseConsumerFixture{}
			h, repo, id := stoppedReservation(t, cm)
			ctx := context.Background()
			if _, err := repo.db.ExecContext(ctx, tc.sql, id); err != nil {
				t.Fatal(err)
			}
			before, err := repo.GetOperation(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			retirementCall(t, h, id, "?intent=cancel-reservation", 409)
			retirementCall(t, h, id, "", 409)
			after, err := repo.GetOperation(ctx, id)
			if err != nil || cm.calls != 0 || after.Status != before.Status || !bytes.Equal(after.RequestSnapshot, before.RequestSnapshot) {
				t.Fatalf("unsafe cancellation, calls=%d, %v", cm.calls, err)
			}
		})
	}
}

func TestCancelStagingReservationRequiresDecisionAndLease(t *testing.T) {
	cm := &releaseConsumerFixture{}
	h, repo, id := stoppedReservation(t, cm)
	ctx := context.Background()
	lease, ok, err := repo.AcquireOperationLease(ctx, id, "resuming", time.Minute)
	if !ok || err != nil {
		t.Fatal(err)
	}
	retirementCall(t, h, id, "?intent=cancel-reservation", 409)
	if err := repo.ReleaseOperationLease(ctx, lease); err != nil {
		t.Fatal(err)
	}
	h.WithRecoveryAuthorization(func(context.Context) error { return context.Canceled })
	retirementCall(t, h, id, "?intent=cancel-reservation", 401)
	for _, query := range []string{"?intent=other", "?intent=check&intent=cancel-reservation", "?intent=", "?intent=%"} {
		retirementCall(t, h, id, query, 400)
	}
	if cm.calls != 0 {
		t.Fatalf("unauthorized dispatch, calls=%d", cm.calls)
	}
}

func TestRetirementUncertainReceipt(t *testing.T) {
	cm := &releaseConsumerFixture{err: context.DeadlineExceeded}
	h, repo, id := stoppedReservation(t, cm)
	ctx := context.Background()
	if _, err := repo.db.ExecContext(ctx, "UPDATE release_operations SET status='ambiguous',active_stage='enrolling' WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.db.ExecContext(ctx, "UPDATE releases SET status='ambiguous'"); err != nil {
		t.Fatal(err)
	}
	first := retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if !cm.request.AllowRelease || first.CloudTeardownReceipt.State != "ambiguous" {
		t.Fatal("lost reply not retained")
	}
	cm.err = nil
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_PENDING)
	for _, query := range []string{"", "?intent=check", "?intent=cancel-reservation"} {
		op := retirementCall(t, h, id, query, 200)
		if cm.request.AllowRelease || op.CloudTeardownReceipt.State != "pending" {
			t.Fatal("unsafe retirement replay")
		}
	}
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_REFUSED)
	op := retirementCall(t, h, id, "?intent=check", 200)
	if cm.request.AllowRelease || op.CloudTeardownReceipt.State != "refused" {
		t.Fatal("owner refusal not retained")
	}
}

func TestRetirementProtectsLeaseReview(t *testing.T) {
	cm := &releaseConsumerFixture{}
	h, _, id := stoppedReservation(t, cm)
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
	retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	w := httptest.NewRecorder()
	h.RequestCloudLeaseRenewal(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
	if w.Code != http.StatusConflict {
		t.Fatalf("lease review on retired server: %d %s", w.Code, w.Body)
	}
}

func TestRetirementReadRejectsMissingOwnerProof(t *testing.T) {
	cm := &releaseConsumerFixture{}
	h, repo, id := stoppedReservation(t, cm)
	cm.result = retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
	retirementCall(t, h, id, "?intent=cancel-reservation", 200)
	if _, err := repo.db.ExecContext(context.Background(), `UPDATE release_operations SET request_snapshot=json_remove(request_snapshot,'$.cloud_teardown_receipt.owner_receipt') WHERE id=?`, id); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.GetOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/", nil), map[string]string{"operation_id": id}))
	if w.Code != http.StatusConflict {
		t.Fatalf("reported retirement without an exact receipt: %d", w.Code)
	}
	retirementCall(t, h, id, "?intent=check", 409)
	if cm.calls != 1 {
		t.Fatal("malformed intent contacted Compute Manager")
	}
}
