package deployments

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"deployment-manager/releases"

	"github.com/gorilla/mux"
	ops "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/operations/operationsv1connect"
)

// The mutable deployment can still say pending after the operation ends.
// Exhausting a scripted sequence fails immediately instead of hanging a test.
type waitOwner struct {
	states                                      []string
	replay                                      bool
	deployment                                  string
	reads, lists, starts, projections, receipts atomic.Int32
}

const waitKey = "dm-cloud:release-op-wait"

func (o *waitOwner) client() *HTTPCloudHealthClient {
	c := NewHTTPCloudHealthClientAt("http://cloud.test", nil)
	c.httpClient.Transport = o
	c.pollInterval = time.Millisecond
	return c
}

func (o *waitOwner) RoundTrip(r *http.Request) (*http.Response, error) {
	w := httptest.NewRecorder()
	switch r.URL.Path {
	case ops.OperationsServiceListDeploymentOperationsProcedure:
		o.lists.Add(1)
		if o.replay {
			fmt.Fprintf(w, `{"operations":[{"operationId":"op","deploymentId":"east","requestKey":"%s"}]}`, waitKey)
		} else {
			fmt.Fprint(w, "{}")
		}
	case "/api/v1/deployments/east/execute":
		o.starts.Add(1)
		var body struct {
			Key string `json:"request_key"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Key != waitKey {
			return nil, errors.New("wrong request key")
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprint(w, `{"operation_id":"op"}`)
	case ops.OperationsServiceGetOperationProcedure:
		return o.observe(r)
	case "/api/v1/deployments/east":
		o.projections.Add(1)
		fmt.Fprintf(w, `{"deployment":{"id":"east","status":"%s"}}`, o.deployment)
	case "/api/v1/deployments/east/receipt":
		o.receipts.Add(1)
		fmt.Fprint(w, `{"receipt":{}}`)
	default:
		return nil, fmt.Errorf("unexpected effect or lookup %s", r.URL.Path)
	}
	return w.Result(), nil
}

func (o *waitOwner) observe(r *http.Request) (*http.Response, error) {
	var body struct {
		ID string `json:"operation_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID != "op" {
		return nil, errors.New("wrong operation")
	}
	i := int(o.reads.Add(1)) - 1
	if i >= len(o.states) {
		return nil, errors.New("unexpected poll")
	}
	s := cloudOperationStanding{State: o.states[i], OperationID: "op", DeploymentID: "east", RequestKey: waitKey}
	switch s.State {
	case "wrong-key":
		s.State, s.RequestKey = "succeeded", "foreign"
	case "wrong-deployment":
		s.State, s.DeploymentID = "cancelled", "elsewhere"
	case "wrong-operation":
		s.State, s.OperationID = "waiting_input", "other"
	case "offline":
		return nil, errors.New("unavailable")
	}
	w := httptest.NewRecorder()
	_ = json.NewEncoder(w).Encode(s)
	return w.Result(), nil
}

func (o *waitOwner) run(t *testing.T, path string) (CloudStepProgress, error) {
	t.Helper()
	var saved CloudStepProgress
	req := CloudDeploymentRequest{
		ExistingDeploymentID: "east", DeploymentCreatedForThisRelease: true, RequestKey: waitKey,
		Manifest:   json.RawMessage(`{"edge":{"managed_dns_profile":"staging"}}`),
		OnProgress: func(p CloudStepProgress) error { saved = p; return nil },
	}
	switch path {
	case "saved":
		req.ExistingOperationID = "op"
		req.Manifest = json.RawMessage(`{}`)
	case "replayed":
		o.replay = true
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	got, err := o.client().DeployCloud(ctx, &req)
	if got != nil || err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected prompt stop without a receipt, got %+v, %v", got, err)
	}
	if saved.DeploymentID != "east" || saved.OwnerOperationID != "op" || req.RequestKey != waitKey {
		t.Fatalf("changed identity %+v", saved)
	}
	want := map[string][2]int32{"fresh": {1, 1}, "saved": {0, 0}, "replayed": {0, 1}}
	if got := [2]int32{o.starts.Load(), o.lists.Load()}; got != want[path] {
		t.Fatalf("%d starts and %d lookups on %s", got[0], got[1], path)
	}
	return saved, err
}

func (o *waitOwner) assertOperationOnly(t *testing.T, reads int32) {
	t.Helper()
	if o.reads.Load() != reads || o.projections.Load()+o.receipts.Load() != 0 {
		t.Fatalf("operation reads %d, deployment reads %d, receipts %d", o.reads.Load(), o.projections.Load(), o.receipts.Load())
	}
}

func TestCloudWaitStopsBeforeReadingMutableDeployment(t *testing.T) {
	for _, path := range []string{"fresh", "saved", "replayed"} {
		for _, state := range []string{"cancelled", "waiting_input", "failed", "failed_recovery"} {
			t.Run(path+"/"+state, func(t *testing.T) {
				owner := &waitOwner{states: []string{state}, deployment: "pending"}
				step, err := owner.run(t, path)
				if step.State != state || step.Reason == "" || errors.Is(err, ErrCloudOperationAmbiguous) != (state == "waiting_input") {
					t.Fatalf("wrong owner disposition %+v, err %v", step, err)
				}
				owner.assertOperationOnly(t, 1)
				if path != "saved" && state == "cancelled" && step.ManagedDNSState != "not_reached" {
					t.Fatal("lost terminal DNS observation")
				}
			})
		}
	}
}

func TestCloudWaitChecksEveryOwnerRead(t *testing.T) {
	for _, path := range []string{"fresh", "saved", "replayed"} {
		for _, state := range []string{"wrong-operation", "wrong-key", "wrong-deployment", "unknown", "offline"} {
			t.Run(path+"/"+state, func(t *testing.T) {
				o := &waitOwner{states: []string{"running", state}, deployment: "deployed"}
				step, err := o.run(t, path)
				if !errors.Is(err, ErrCloudOperationAmbiguous) || step.State != "reconciliation_required" || step.Reason == "" {
					t.Fatalf("unconfirmed standing %+v err=%v", step, err)
				}
				o.assertOperationOnly(t, 2)
			})
		}
	}
}

func TestCloudWaitRequiresSuccessBeforeDeploymentAndReceipt(t *testing.T) {
	for _, path := range []string{"fresh", "saved", "replayed"} {
		t.Run(path, func(t *testing.T) {
			o := &waitOwner{states: []string{"admitted", "running", "reconciling", "recovering", "cancel_requested", "verifying", "succeeded"}, deployment: "deployed"}
			_, err := o.run(t, path)
			if !strings.Contains(err.Error(), "incomplete or unhealthy receipt") || int(o.reads.Load()) != len(o.states) || o.projections.Load() != 1 || o.receipts.Load() != 1 {
				t.Fatalf("premature or missing receipt check %d reads %d statuses %d receipts: %v", o.reads.Load(), o.projections.Load(), o.receipts.Load(), err)
			}
		})
	}
}

func TestCloudWaitReturnsWorkerLeaseForInputAndCancellation(t *testing.T) {
	ctx := t.Context()
	db, repo := publicationLedger(t)
	orch, journey, req := cloudPublicationFixture(t, repo, "wait", "east", false)
	owner := &waitOwner{replay: true, states: []string{"waiting_input", "waiting_input", "cancelled"}}
	orch.cloudClient = owner.client()
	result, err := orch.RunDeploy(ctx, req)
	if err != nil || result.Status != releases.StatusAmbiguous {
		t.Fatalf("first read %+v, %v", result, err)
	}
	if err := repo.UpdateOperation(ctx, req.OperationID, releases.OperationAmbiguous, "reconcile", "waiting"); err != nil {
		t.Fatal(err)
	}
	handler := releases.NewHandler(repo, nil, nil, orch, nil).WithExecutionAuthorization(func(context.Context) error { return nil })
	resume := func(expected int) {
		t.Helper()
		w := httptest.NewRecorder()
		handler.ResumeCloudOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": req.OperationID}))
		if w.Code != expected {
			t.Fatalf("resume %d: %s", w.Code, w.Body)
		}
	}
	for _, state := range []string{"waiting_input", "cancelled"} {
		resume(http.StatusAccepted)
		awaitWorkerRelease(t, db, req.OperationID)
		assertStoppedCloudWorker(t, repo, req.OperationID, state)
	}
	resume(http.StatusConflict)
	owner.assertOperationOnly(t, 3)
	if owner.starts.Load() != 0 || owner.lists.Load() != 1 || len(journey.created) != 0 {
		t.Fatal("owner input or cancellation repeated admission or reached a journey")
	}
}

func awaitWorkerRelease(t *testing.T, db *sql.DB, id string) {
	t.Helper()
	done := time.Now().Add(2 * time.Second)
	var held int
	for {
		if err := db.QueryRow("SELECT COUNT(*) FROM release_operation_leases WHERE operation_id=? AND lease_until>CURRENT_TIMESTAMP", id).Scan(&held); err != nil {
			t.Fatal(err)
		}
		if held == 0 {
			break
		}
		if time.Now().After(done) {
			t.Fatal("worker retained the lease")
		}
		time.Sleep(time.Millisecond)
	}
}

func assertStoppedCloudWorker(t *testing.T, repo *releases.SQLRepository, id, state string) {
	t.Helper()
	op, err := repo.GetOperation(t.Context(), id)
	if err != nil || op.Status == releases.OperationRunning || op.CompletedAt == nil {
		t.Fatalf("unfinished %+v, err=%v", op, err)
	}
	step, err := repo.GetCloudStep(t.Context(), id)
	if err != nil || step.State != state || step.RequestKey != waitKey || step.OwnerOperationID != "op" || step.Reason == "" {
		t.Fatalf("worker %s step %+v after %v, err=%v", op.Error, step, state, err)
	}
}
