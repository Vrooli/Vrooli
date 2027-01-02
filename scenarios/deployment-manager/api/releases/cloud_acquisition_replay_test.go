package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Compute Manager returns the original approved spend alongside today's
// rental, including time left and the machine assigned during enrollment.
type rentalReadback struct {
	reads, enrollments, admissions atomic.Int32
	expiry                         time.Time
	wrongServer                    bool
}

func (r *rentalReadback) AcquireCloudCompute(_ context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	n := r.reads.Add(1)
	if req.ReceiptExpected != (n > 1) {
		return nil, fmt.Errorf("unexpected attempt to issue another order")
	}
	result := fixtureAcquireResult(DeployRequest{CloudAcquireIdempotencyKey: req.IdempotencyKey})
	source := new(instancev1.GetAcquireReceiptResponse)
	if err := protojson.Unmarshal(result.Receipt, source); err != nil {
		return nil, err
	}
	source.Instance.SpendIdempotencyKey = req.IdempotencyKey
	source.Instance.RemainingSeconds = 3601 - int64(n)
	source.Instance.ExpiresAt = timestamppb.New(r.expiry)
	source.Instance.Address = "198.51.100.1"
	source.Instance.State = instancev1.InstanceState_INSTANCE_STATE_RUNNING
	source.SpendReceipt.RequestState = "fulfilled"
	if n == 3 {
		source.Instance.BridgeMachineId = "machine-198.51.100.1"
	}
	if r.wrongServer && n > 1 {
		source.Instance.ProviderInstanceId = "unrelated-server"
	}
	encoded, err := protojson.Marshal(source)
	result.Receipt = encoded
	return result, err
}

func (r *rentalReadback) EnrollCloudCompute(_ context.Context, req CloudEnrollmentRequest) (*CloudEnrollmentResult, error) {
	n := r.enrollments.Add(1)
	expectedKey := "dm-enroll:" + strings.TrimPrefix(req.AcquisitionIdempotencyKey, "dm-acquire:")
	if req.ReceiptExpected != (n > 1) || req.InstanceID != "cm-fixture-1" || req.IdempotencyKey != expectedKey {
		return nil, fmt.Errorf("unbound enrollment")
	}
	receipt := &instancev1.EnrollmentReceipt{IdempotencyKey: req.IdempotencyKey, AcquisitionIdempotencyKey: req.AcquisitionIdempotencyKey, InstanceId: req.InstanceID, State: instancev1.EnrollmentState_ENROLLMENT_STATE_ENROLLING}
	result := &CloudEnrollmentResult{State: "enrolling", InstanceID: req.InstanceID}
	var outcome error = ErrCloudEnrollmentInProgress
	if n == 3 {
		result.State = "ready"
		receipt.State = instancev1.EnrollmentState_ENROLLMENT_STATE_READY
		receipt.BridgeMachineId, receipt.BridgeOperationId = "machine-198.51.100.1", "bridge-op"
		result.BridgeMachineID, result.BridgeOperationID = receipt.BridgeMachineId, receipt.BridgeOperationId
		outcome = nil
	}
	raw, err := protojson.Marshal(receipt)
	if err != nil {
		return nil, err
	}
	result.Receipt = raw
	return result, outcome
}

func (r *rentalReadback) VerifyCloudComputeAdmission(_ context.Context, quoteKey, instanceID string) error {
	if strings.HasPrefix(quoteKey, "dm-acquire:") && instanceID == "cm-fixture-1" {
		r.admissions.Add(1)
	}
	return fmt.Errorf("stop at deployment admission")
}

type stagingTestOwner interface {
	CloudComputeAcquirer
	CloudComputeEnroller
	CloudComputeAdmissionVerifier
}

func startRentalReadback(t *testing.T, owner stagingTestOwner) (*SQLRepository, *Handler, string) {
	t.Helper()
	repo, body, receipt, _, _ := stagingQualification(t)
	body.Platforms = []string{"linux-x64"}
	body.ReleaseVersion, body.ReadinessReviewKey = "1.0.0", "review-a"
	approved := time.Now().UTC()
	approval := func(_ context.Context, key string) (*ReadinessApproval, error) {
		return &ReadinessApproval{Key: key, ProfileID: CloudA2ProfileID, CandidateCommit: body.GitCommitHash, ArtifactDigest: body.ArtifactDigest,
			CandidateID: body.CandidateID, DestinationRevisionID: body.DestinationRevisionID, AuthorizationEpoch: 1, Channel: "staging", Targets: body.Platforms,
			PolicyVersion: 4, PolicyDigest: "sha256:policy", EvidenceSetDigest: "sha256:evidence", Status: "approved", ApprovedAt: &approved}, nil
	}
	allow := func(context.Context) error { return nil }
	// The verifier records and refuses deployment admission before dispatch.
	h := NewHandler(repo, newMockLPBSConfig(), nil, &mockOrch{}, nil).WithAuthorization(allow).WithExecutionAuthorization(allow).
		WithReadinessLookup(approval).WithIdentityRepository(repo).WithCloudQualification(cloudQualificationStub{receipt}).WithDurableOperations(true).
		WithCloudComputeAcquirer(owner).WithCloudComputeEnroller(owner).WithCloudComputeAdmissionVerifier(owner)
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	h.Start(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw)), map[string]string{"id": CloudA2ProfileID}))
	var out struct {
		ID string `json:"operation_id"`
	}
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &out) != nil || out.ID == "" {
		t.Fatalf("start %d %s", w.Code, w.Body)
	}
	return repo, h, out.ID
}

func resumeRentalReadback(t *testing.T, h *Handler, id string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ResumeCloudOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
	if w.Code != http.StatusAccepted {
		t.Fatalf("resume status=%d %s", w.Code, w.Body)
	}
}

func rentalReadbackSnapshot(t *testing.T, repo *SQLRepository, id, stage string) durableDeployRequest {
	t.Helper()
	op := settledOrder(t, repo, id, stage)
	var saved durableDeployRequest
	if err := json.Unmarshal(op.RequestSnapshot, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.CloudAcquireReceipt == nil || validateCloudAcquireReceipt(id, saved) != nil {
		t.Fatal("stored acquisition proof unavailable")
	}
	return saved
}

func TestStagingAcquisitionReplaysLiveRental(t *testing.T) {
	owner := &rentalReadback{expiry: time.Now().UTC().Add(time.Hour)}
	repo, h, id := startRentalReadback(t, owner)
	first := rentalReadbackSnapshot(t, repo, id, "enrolling")
	for _, stage := range []string{"enrolling", "cloud_admission"} {
		resumeRentalReadback(t, h, id)
		next := rentalReadbackSnapshot(t, repo, id, stage)
		if !reflect.DeepEqual(first.CloudAcquireReceipt, next.CloudAcquireReceipt) {
			t.Fatal("a live observation replaced the original acquisition receipt")
		}
		if stage == "cloud_admission" && next.CloudTargetID != "machine:machine-198.51.100.1" {
			t.Fatal("ready receipt did not bind the enrolled machine")
		}
	}
	if owner.reads.Load() != 3 || owner.enrollments.Load() != 3 || owner.admissions.Load() != 1 {
		t.Fatalf("acquisition reads=%d enrollments=%d admissions=%d", owner.reads.Load(), owner.enrollments.Load(), owner.admissions.Load())
	}
}

func TestStagingAcquisitionRejectsProviderInstanceChange(t *testing.T) {
	owner := &rentalReadback{expiry: time.Now().UTC().Add(time.Hour), wrongServer: true}
	repo, h, id := startRentalReadback(t, owner)
	first := rentalReadbackSnapshot(t, repo, id, "enrolling")
	resumeRentalReadback(t, h, id)
	next := rentalReadbackSnapshot(t, repo, id, "acquire-reconcile")
	if owner.enrollments.Load() != 1 || owner.admissions.Load() != 0 || !reflect.DeepEqual(first.CloudAcquireReceipt, next.CloudAcquireReceipt) {
		t.Fatal("another provider server inherited the approved enrollment")
	}
}

func savedReservation(t *testing.T) (DeployRequest, *instancev1.GetAcquireReceiptResponse, time.Time) {
	t.Helper()
	req := acquireDeployRequest()
	req.OperationID = operationIDForRelease(req.ReleaseID)
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	owner := rentalReadback{expiry: now.Add(time.Hour)}
	result, err := owner.AcquireCloudCompute(t.Context(), CloudAcquireRequest{IdempotencyKey: req.CloudAcquireIdempotencyKey})
	if err != nil {
		t.Fatal(err)
	}
	req.CloudComputeManagerInstanceID = result.InstanceID
	req.CloudManifest, err = bindCloudManifestInstance(req.CloudManifest, result.InstanceID)
	if err != nil {
		t.Fatal(err)
	}
	req.CloudAcquireReceipt, err = newCloudAcquireReceipt(req.OperationID, req, result.Receipt, now)
	if err != nil {
		t.Fatal(err)
	}
	live := new(instancev1.GetAcquireReceiptResponse)
	if err := protojson.Unmarshal(result.Receipt, live); err != nil {
		t.Fatal(err)
	}
	live.Instance.RemainingSeconds--
	live.Instance.BridgeMachineId = "bridge-1"
	return req, live, now.Add(time.Second)
}

func TestAcquisitionReplayRequiresExactOrderAndLiveServer(t *testing.T) {
	for label, change := range map[string]func(*DeployRequest, *instancev1.GetAcquireReceiptResponse){
		"changed quote": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) {
			v.SpendReceipt.IdempotencyKey = "other-key"
		},
		"changed charge": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) { v.SpendReceipt.TotalMinorPerMonth++ },
		"changed price source": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) {
			v.SpendReceipt.PriceProvenanceFingerprint = "other-source"
		},
		"different CM target": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) {
			v.Instance.Id = "cm-other"
			v.SpendReceipt.InstanceId = v.Instance.Id
		},
		"different owner":  func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) { v.Instance.Tenant = "other-owner" },
		"changed address":  func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) { v.Instance.Address = "198.51.100.2" },
		"changed SSH port": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) { v.Instance.SshPort = 23 },
		"terminal state": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) {
			v.Instance.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
		},
		"lease exhausted": func(_ *DeployRequest, v *instancev1.GetAcquireReceiptResponse) { v.Instance.RemainingSeconds = 0 },
		"different enrolled machine": func(req *DeployRequest, _ *instancev1.GetAcquireReceiptResponse) {
			req.CloudTargetID = "machine:bridge-2"
		},
		"changed operation": func(req *DeployRequest, _ *instancev1.GetAcquireReceiptResponse) { req.OperationID = "another-order" },
		"changed manifest": func(req *DeployRequest, _ *instancev1.GetAcquireReceiptResponse) {
			req.CloudManifest = json.RawMessage("{}")
		},
	} {
		t.Run(label, func(t *testing.T) {
			req, source, now := savedReservation(t)
			change(&req, source)
			raw, err := protojson.Marshal(source)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := newCloudAcquireReceipt(req.OperationID, req, raw, now); err == nil {
				t.Fatal("accepted changed reservation")
			}
		})
	}
}

func TestAcquisitionReplayPreservesOriginalFingerprint(t *testing.T) {
	req, source, now := savedReservation(t)
	live, err := protojson.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	req.CloudTargetID = "machine:bridge-1"
	if _, err := newCloudAcquireReceipt(req.OperationID, req, live, now.Add(time.Hour)); err == nil {
		t.Fatal("an expired lease permitted enrollment")
	}
	restored := readLegacyAcquisition(t, req)
	original, err := newCloudAcquireReceipt(req.OperationID, restored, live, now)
	if err != nil || !sameCloudAcquireReceipt(original, req.CloudAcquireReceipt) {
		t.Fatalf("legacy receipt was lost on readback: %v", err)
	}
	// Replacing even volatile fields in the original response must be detected.
	restored.CloudAcquireReceipt.SourceReceipt = live
	if _, err := newCloudAcquireReceipt(req.OperationID, restored, live, now); err == nil {
		t.Fatal("accepted tampering with the original acquisition snapshot")
	}
}

func readLegacyAcquisition(t *testing.T, req DeployRequest) DeployRequest {
	t.Helper()
	raw, err := snapshotForDeployRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	var snapshot durableDeployRequest
	if err := json.Unmarshal(raw, &snapshot); err != nil {
		t.Fatal(err)
	}
	if err := validateCloudAcquireReceipt(req.OperationID, snapshot); err != nil {
		t.Fatalf("historical receipt can no longer be verified: %v", err)
	}
	// Snapshots written before explicit plans are restored by the release owner.
	snapshot.CloudAcquirePlan = nil
	raw, err = json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := deployRequestFromSnapshot(raw, nil)
	if err != nil {
		t.Fatal(err)
	}
	return restored
}

func TestAcquisitionReplayCannotReplaceArchivedObservation(t *testing.T) {
	req, source, now := savedReservation(t)
	previous := req.acquisitionSnapshot()
	live, err := protojson.Marshal(source)
	if err != nil {
		t.Fatal(err)
	}
	// Even a valid, newly fingerprinted observation cannot replace the original.
	req.CloudAcquireReceipt = nil
	req.CloudAcquireReceipt, err = newCloudAcquireReceipt(req.OperationID, req, live, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := validateReceiptAdvance(previous, req.acquisitionSnapshot()); err == nil {
		t.Fatal("a fresh observation replaced the archived order")
	}
}
