package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
)

type lostPurchase struct {
	rentalReadback
	t                        *testing.T
	h                        *Handler
	repo                     *SQLRepository
	id                       string
	changed                  atomic.Bool
	orders, lookups, resumes atomic.Int32
	answer                   func(context.Context, CloudAcquireRequest) (*CloudAcquireResult, error)
	retirement               releaseConsumerFixture
}

func (p *lostPurchase) AcquireCloudCompute(ctx context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	if !req.ReceiptExpected {
		p.orders.Add(1)
		return nil, ErrCloudAcquireAmbiguous
	}
	if req.ObserveOnly {
		p.lookups.Add(1)
		lease, ok := operationLeaseFromContext(ctx)
		if !ok || lease.OperationID != p.id || req.AuthorizationCheck != nil || req.IdempotencyKey != "dm-acquire:"+p.id {
			p.t.Error("unfenced read or new authority on a lost order")
			return nil, ErrCloudAcquireAmbiguous
		}
		if p.answer != nil {
			return p.answer(ctx, req)
		}
	} else {
		p.resumes.Add(1)
		if err := req.AuthorizationCheck.Check(ctx); err != nil {
			return nil, err
		}
	}
	return fixtureAcquireResult(DeployRequest{CloudAcquireIdempotencyKey: req.IdempotencyKey}), nil
}

func losePurchase(t *testing.T) *lostPurchase {
	t.Helper()
	p := &lostPurchase{t: t}
	p.repo, p.h, p.id = startRentalReadback(t, p)
	settledOrder(t, p.repo, p.id, "acquire-reconcile")
	approval := p.h.readiness
	p.changed.Store(true)
	p.h.WithCloudComputeReleaser(&p.retirement).WithReadinessLookup(func(ctx context.Context, key string) (*ReadinessApproval, error) {
		result, err := approval(ctx, key)
		if p.changed.Load() {
			result.EvidenceSetDigest = "sha256:refreshed"
		}
		return result, err
	})
	return p
}

func (p *lostPurchase) call(fn http.HandlerFunc, status int) *Operation {
	p.t.Helper()
	w := httptest.NewRecorder()
	fn(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": p.id}))
	if w.Code != status {
		p.t.Fatalf("status=%d want %d %s", w.Code, status, w.Body)
	}
	if status != 200 {
		return nil
	}
	var result Operation
	if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
		p.t.Fatal(err)
	}
	return &result
}

func (p *lostPurchase) onlyLookups(n int32) {
	p.t.Helper()
	if p.lookups.Load() != n || p.orders.Load() != 1 || p.resumes.Load() != 0 || p.enrollments.Load() != 0 || p.retirement.calls != 0 || p.h.orch.(*mockOrch).called != 0 {
		p.t.Fatalf("lookups=%d purchases=%d resumes=%d enrollments=%d retirements=%d", p.lookups.Load(), p.orders.Load(), p.resumes.Load(), p.enrollments.Load(), p.retirement.calls)
	}
}

func TestCheckStagingOrderAfterReadinessChanged(t *testing.T) {
	p := losePurchase(t)
	p.call(p.h.ResumeCloudOperation, 412)
	retirementCall(t, p.h, p.id, "?intent=cancel-reservation", 409)
	p.call(p.h.CheckStagingOrder, 200)
	// Simulate losing the response after commit. The saved order remains
	// available even when Compute Manager goes offline before the retry.
	p.h.WithCloudComputeAcquirer(nil)
	got := p.call(p.h.CheckStagingOrder, 200)
	p.h.WithCloudComputeAcquirer(p)
	if got.ActiveStage != reservationConfirmed || got.CloudComputeManagerInstanceID != "cm-fixture-1" || got.CloudAcquireReceipt == nil {
		t.Fatalf("lost order: %+v", got)
	}
	p.call(p.h.ResumeCloudOperation, 412)
	p.onlyLookups(1)
	beginNextOrder(t, p.repo, false)
	p.retirement.result = retirementResponse(t, p.id, instancev1.ReleaseState_RELEASE_STATE_RELEASED)
	retirementCall(t, p.h, p.id, "?intent=cancel-reservation", 200)
	if p.retirement.calls != 1 || p.retirement.request.InstanceID != "cm-fixture-1" {
		t.Fatal("retired the wrong reservation")
	}
	beginNextOrder(t, p.repo, true)
}

func TestCheckStagingOrderRequiresExplicitAuthorizedResume(t *testing.T) {
	p := losePurchase(t)
	p.changed.Store(false)
	p.call(p.h.CheckStagingOrder, 200)
	p.onlyLookups(1)
	p.call(p.h.ResumeCloudOperation, 202)
	settledOrder(t, p.repo, p.id, "enrolling")
	if p.orders.Load() != 1 || p.resumes.Load() != 1 || p.enrollments.Load() != 1 {
		t.Fatal("resume did not reuse the original purchase")
	}
}

func refusedPurchase(req CloudAcquireRequest) *CloudOrderRefusal {
	raw, _ := protojson.Marshal(&instancev1.GetAcquireReceiptResponse{State: "blocked", SpendReceipt: &instancev1.SpendReceipt{RequestState: "refused", IdempotencyKey: req.IdempotencyKey, Provider: req.Provider, Size: req.Size, Region: req.Region}})
	return &CloudOrderRefusal{Receipt: raw, Reason: "the provider declined this purchase"}
}

func TestCheckStagingOrderUncertainThenRefused(t *testing.T) {
	p := losePurchase(t)
	p.answer = func(_ context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
		ordered := fixtureAcquireResult(DeployRequest{CloudAcquireIdempotencyKey: req.IdempotencyKey})
		switch p.lookups.Load() {
		case 1:
			return nil, ErrCloudAcquireAmbiguous
		case 2:
			return nil, nil
		case 3:
			return ordered, refusedPurchase(req)
		case 4:
			ordered.InstanceID = "another-server"
			return ordered, nil
		case 5:
			req.IdempotencyKey = "another-order"
		}
		return nil, refusedPurchase(req)
	}
	before := settledOrder(t, p.repo, p.id, "acquire-reconcile")
	for i := 0; i < 5; i++ {
		p.call(p.h.CheckStagingOrder, 409)
		after := settledOrder(t, p.repo, p.id, "acquire-reconcile")
		if !bytes.Equal(before.RequestSnapshot, after.RequestSnapshot) {
			t.Fatal("uncertain reply changed order")
		}
		beginNextOrder(t, p.repo, false)
	}
	p.call(p.h.CheckStagingOrder, 200)
	result := p.call(p.h.CheckStagingOrder, 200)
	if result.ActiveStage != refusedStage || result.Status != OperationFailed {
		t.Fatalf("refused order still active %+v", result)
	}
	p.onlyLookups(6)
	beginNextOrder(t, p.repo, true)
}

func TestCheckStagingOrderFencedAndAuthorized(t *testing.T) {
	p := losePurchase(t)
	p.h.WithExecutionAuthorization(func(context.Context) error { return errors.New("denied") })
	w := httptest.NewRecorder()
	p.h.CheckStagingOrder(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": p.id}))
	if w.Code != 401 && w.Code != 403 {
		t.Fatalf("execution denied status=%d", w.Code)
	}
	p.h.WithExecutionAuthorization(func(context.Context) error { return nil })
	lease, ok, err := p.repo.AcquireOperationLease(t.Context(), p.id, "another-worker", time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	p.call(p.h.CheckStagingOrder, 409)
	p.onlyLookups(0)
	if err := p.repo.ReleaseOperationLease(t.Context(), lease); err != nil {
		t.Fatal(err)
	}
	p.answer = func(ctx context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
		_, err := p.repo.db.ExecContext(ctx, "UPDATE release_operation_leases SET lease_until=CURRENT_TIMESTAMP WHERE operation_id=?", p.id)
		if err != nil {
			t.Fatal(err)
		}
		return fixtureAcquireResult(DeployRequest{CloudAcquireIdempotencyKey: req.IdempotencyKey}), nil
	}
	p.call(p.h.CheckStagingOrder, 409)
	p.onlyLookups(1)
	op := settledOrder(t, p.repo, p.id, "acquire-reconcile")
	hydrateOperationCloudComputeRefs(op)
	if op.CloudAcquireReceipt != nil {
		t.Fatal("stale worker saved a reservation")
	}
	beginNextOrder(t, p.repo, false)
}

func TestCheckStagingOrderRequiresOriginalIntent(t *testing.T) {
	for label, sql := range map[string]string{
		"wrong enrollment":    `UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_enrollment_idempotency_key','dm-enroll:elsewhere') WHERE id=?`,
		"wrong key":           `UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.cloud_acquire_idempotency_key','other-key') WHERE id=?`,
		"other review":        `UPDATE release_operations SET request_snapshot=json_set(request_snapshot,'$.readiness_review_key','other-review') WHERE id=?`,
		"assigned deployment": `UPDATE releases SET deployment_id='assigned' WHERE id=(SELECT release_id FROM release_operations WHERE id=?)`,
		"confirmed unsent":    `UPDATE release_operations SET active_stage='acquire-unsent' WHERE id=?`,
	} {
		t.Run(label, func(t *testing.T) {
			p := losePurchase(t)
			if _, err := p.repo.db.ExecContext(t.Context(), sql, p.id); err != nil {
				t.Fatal(err)
			}
			p.call(p.h.CheckStagingOrder, 409)
			p.onlyLookups(0)
		})
	}
}
