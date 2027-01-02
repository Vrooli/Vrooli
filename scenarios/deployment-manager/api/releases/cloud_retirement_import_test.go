package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const importQuery = "?intent=import-retirement"

type terminalWorker struct {
	*mockOrch
	repo  *SQLRepository
	state string
}

func (worker terminalWorker) RunDeploy(ctx context.Context, req DeployRequest) (*DeployResult, error) {
	step := CloudStep{
		OperationID: req.OperationID, RequestKey: "dm-cloud:" + req.OperationID, RequestDigest: "request",
		State: worker.state, OwnerOperationID: "owner-op", DeploymentID: "pending-server", ManagedDNSState: "not_reached",
		Reason: "Check for provider changes before preparing another release.",
	}
	if worker.state == "intent" || worker.state == "deployment_ready" {
		step.OwnerOperationID = ""
	}
	if worker.state == "intent" {
		step.DeploymentID = ""
	}
	err := worker.repo.RecordCloudStep(ctx, step)
	return &DeployResult{Status: "failed", ReleaseID: req.ReleaseID, Steps: []Step{{Status: "failed", Name: "Deploy cloud target", Error: "cloud operation ended " + worker.state}}}, err
}

type endedOrder struct {
	id       string
	reads    int
	original *instancev1.GetAcquireReceiptResponse
	release  *instancev1.ReleaseReceipt
	callback func(context.Context)
	h        *Handler
	repo     *SQLRepository
	cm       *releaseConsumerFixture
}

func (o *endedOrder) AcquireCloudCompute(ctx context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	o.reads++
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || lease.OperationID != o.id || !req.ObserveOnly || !req.ReceiptExpected || req.AuthorizationCheck != nil || req.IdempotencyKey != "dm-acquire:"+o.id {
		return nil, errors.New("unexpected acquisition authority or target")
	}
	if o.callback != nil {
		o.callback(ctx)
	}
	receipt, err := protojson.Marshal(o.original)
	if err != nil {
		return nil, err
	}
	result := &CloudAcquireResult{QuoteIdempotencyKey: req.IdempotencyKey, InstanceID: "cm-fixture-1", Receipt: receipt}
	if o.release != nil {
		result.InstanceRelease, err = protojson.Marshal(o.release)
	}
	return result, err
}

func terminalOrder(t *testing.T, state string) *endedOrder {
	t.Helper()
	active := admittedRental{&rentalReadback{expiry: time.Now().UTC().Add(time.Hour)}}
	repo, h, id := startRentalReadback(t, active)
	rentalReadbackSnapshot(t, repo, id, "enrolling")
	resumeRentalReadback(t, h, id)
	rentalReadbackSnapshot(t, repo, id, "enrolling")
	h.orch = terminalWorker{&mockOrch{}, repo, state}
	resumeRentalReadback(t, h, id)
	saved := rentalReadbackSnapshot(t, repo, id, "orchestrate")
	original, err := saved.acquisitionSource(id)
	if err != nil {
		t.Fatal(err)
	}
	original.Instance.BridgeMachineId = "machine-198.51.100.1"
	original.Instance.RemainingSeconds = 0
	original.Instance.State = instancev1.InstanceState_INSTANCE_STATE_DESTROYED
	original.Instance.DestroyedAt = timestamppb.Now()
	original.Instance.ExpiresAt = original.Instance.DestroyedAt
	release := &instancev1.ReleaseReceipt{InstanceId: "cm-fixture-1", Owner: "deployment-manager", Action: "release", Provider: "hetzner", ProviderInstanceId: "hetzner-server-fixture-1", State: instancev1.ReleaseState_RELEASE_STATE_RELEASED}
	// A destroy adapter is available, but must never be called.
	cm := &releaseConsumerFixture{result: retirementResponse(t, id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)}
	owner := &endedOrder{id: id, original: original, release: release, h: h, repo: repo, cm: cm}
	h.WithCloudComputeAcquirer(owner).WithCloudComputeReleaser(cm).WithRecoveryAuthorization(func(context.Context) error { return nil }).WithReadAuthorization(func(context.Context) error { return nil })
	changeOrderEvidence(h)
	return owner
}

func TestTerminalRetirementImport(t *testing.T) {
	for _, state := range []string{"cancelled", "failed", "failed_recovery"} {
		t.Run(state, func(t *testing.T) {
			f := terminalOrder(t, state)
			before := settledOrder(t, f.repo, f.id, "orchestrate")
			for _, query := range []string{"", "?intent=cancel-reservation", "?intent=check", "?intent=retry"} {
				retirementCall(t, f.h, f.id, query, 409)
			}
			serverOrderCall(t, f.h.CheckStagingOrder, f.id, 409)
			serverOrderCall(t, f.h.ResumeCloudOperation, f.id, 409)
			beginNextOrder(t, f.repo, false)
			got := retirementCall(t, f.h, f.id, importQuery, 200)
			if got.Status != OperationFailed || got.Error != before.Error || got.CloudStep.State != state || got.CloudStep.DeploymentID != "pending-server" {
				t.Fatal("failed deployment history changed")
			}
			assertImported(t, f, got)
			beginNextOrder(t, f.repo, true)
		})
	}
}

func assertImported(t *testing.T, f *endedOrder, op *Operation) {
	t.Helper()
	receipt := op.CloudTeardownReceipt
	if receipt.State != "released" || receipt.TeardownKey != "dm-observed-retirement:"+f.id || !bytes.Contains(receipt.OwnerReceipt, []byte("RELEASE_STATE_RELEASED")) {
		t.Fatal("missing separate retirement import proof")
	}
	f.h.repo = NewSQLRepository(f.repo.db)
	f.h.WithCloudComputeAcquirer(nil)
	retirementCall(t, f.h, f.id, importQuery, 200)
	retirementCall(t, f.h, f.id, "?intent=check", 200)
	if f.cm.calls != 0 || f.reads != 1 {
		t.Fatal("repeated lookup or destructive dispatch")
	}
	var events int
	if err := f.repo.db.QueryRowContext(t.Context(), "SELECT count(*) FROM release_operation_events WHERE operation_id=? AND active_stage='retirement-imported'", f.id).Scan(&events); err != nil || events != 1 {
		t.Fatalf("audit events %d: %v", events, err)
	}
}

func TestTerminalRetirementDamagedEvidence(t *testing.T) {
	f := terminalOrder(t, "cancelled")
	retirementCall(t, f.h, f.id, importQuery, 200)
	op := settledOrder(t, f.repo, f.id, "orchestrate")
	var saved durableDeployRequest
	if err := json.Unmarshal(op.RequestSnapshot, &saved); err != nil {
		t.Fatal(err)
	}
	if !saved.observedRetirement(op) {
		t.Fatal("invalid imported evidence")
	}
	if _, err := f.repo.db.ExecContext(t.Context(), "UPDATE release_operations SET request_snapshot=json_remove(request_snapshot,'$.cloud_retirement_observation') WHERE id=?", f.id); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	f.h.GetOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodGet, "/", nil), map[string]string{"operation_id": f.id}))
	if w.Code != 409 {
		t.Fatalf("reported retirement on missing evidence: %d", w.Code)
	}
	beginNextOrder(t, f.repo, false)
}
func TestTerminalRetirementRejectsConflicts(t *testing.T) {
	for label, change := range map[string]func(*endedOrder){
		"unconfirmed":        func(o *endedOrder) { o.release = nil },
		"pending":            func(o *endedOrder) { o.release.State = instancev1.ReleaseState_RELEASE_STATE_PENDING },
		"wrong owner":        func(o *endedOrder) { o.release.Owner = "someone-else" },
		"another operation":  func(o *endedOrder) { o.release.IdempotencyKey = "dm-release:somewhere-else" },
		"another server":     func(o *endedOrder) { o.release.ProviderInstanceId = "other" },
		"changed server":     func(o *endedOrder) { o.original.Instance.ProviderInstanceId = "other" },
		"changed enrollment": func(o *endedOrder) { o.original.Instance.BridgeMachineId = "other" },
		"changed cost":       func(o *endedOrder) { o.original.SpendReceipt.TotalMinorPerMonth++ },
		"changed order":      func(o *endedOrder) { o.original.Instance.SpendIdempotencyKey = "other" },
		"still running":      func(o *endedOrder) { o.original.Instance.State = instancev1.InstanceState_INSTANCE_STATE_RUNNING },
		"missing end":        func(o *endedOrder) { o.original.Instance.DestroyedAt = nil },
		"premature":          func(o *endedOrder) { o.original.Instance.DestroyedAt = timestamppb.New(time.Now().Add(time.Hour)) },
		"time left":          func(o *endedOrder) { o.original.Instance.RemainingSeconds = 60 },
	} {
		t.Run(label, func(t *testing.T) {
			f := terminalOrder(t, "cancelled")
			before := settledOrder(t, f.repo, f.id, "orchestrate")
			change(f)
			retirementCall(t, f.h, f.id, importQuery, 409)
			after := settledOrder(t, f.repo, f.id, "orchestrate")
			if !bytes.Equal(before.RequestSnapshot, after.RequestSnapshot) || f.cm.calls != 0 || f.reads != 1 {
				t.Fatal("conflict changed the saved order")
			}
			beginNextOrder(t, f.repo, false)
		})
	}
}

func TestTerminalRetirementProtectsActiveWork(t *testing.T) {
	for label, statement := range map[string]string{
		"unresolved":       "UPDATE release_operation_cloud_steps SET state='reconciliation_required' WHERE operation_id=?",
		"waiting":          "UPDATE release_operation_cloud_steps SET state='waiting_input' WHERE operation_id=?",
		"live deployment":  "UPDATE releases SET status='published',published_at=CURRENT_TIMESTAMP WHERE id=(SELECT release_id FROM release_operations WHERE id=?)",
		"another release":  "UPDATE releases SET deployment_id='other' WHERE id=(SELECT release_id FROM release_operations WHERE id=?)",
		"missing owner":    "UPDATE release_operation_cloud_steps SET owner_operation_id=NULL WHERE operation_id=?",
		"another key":      "UPDATE release_operation_cloud_steps SET request_key='other' WHERE operation_id=?",
		"release verified": "UPDATE release_operation_cloud_steps SET verification_state='passed' WHERE operation_id=?",
		"active recovery":  "UPDATE release_operation_cloud_steps SET recovery_state='running' WHERE operation_id=?",
	} {
		t.Run(label, func(t *testing.T) {
			f := terminalOrder(t, "cancelled")
			if _, err := f.repo.db.ExecContext(t.Context(), statement, f.id); err != nil {
				t.Fatal(err)
			}
			retirementCall(t, f.h, f.id, importQuery, 409)
			if f.cm.calls != 0 || f.reads != 0 {
				t.Fatal("unconfirmed deployment consulted an owner")
			}
			beginNextOrder(t, f.repo, false)
		})
	}
}

func TestTerminalRetirementRequiresActorAndFence(t *testing.T) {
	f := terminalOrder(t, "cancelled")
	f.h.WithRecoveryAuthorization(func(context.Context) error { return errors.New("requires decision") })
	retirementCall(t, f.h, f.id, importQuery, 401)
	f.h.WithRecoveryAuthorization(func(context.Context) error { return nil })
	f.callback = func(ctx context.Context) {
		if _, err := f.repo.db.ExecContext(ctx, "UPDATE release_operation_leases SET lease_until=CURRENT_TIMESTAMP WHERE operation_id=?", f.id); err != nil {
			t.Fatal(err)
		}
	}
	retirementCall(t, f.h, f.id, importQuery, 409)
	if f.reads != 1 || f.cm.calls != 0 {
		t.Fatal("unexpected owner call")
	}
	beginNextOrder(t, f.repo, false)
}
