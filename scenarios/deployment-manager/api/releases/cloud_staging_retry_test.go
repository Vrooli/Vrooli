package releases

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/mux"
)

type stagingOrderProbe struct {
	sent   chan CloudAcquireRequest
	outage atomic.Bool
}

func (p *stagingOrderProbe) AcquireCloudCompute(_ context.Context, req CloudAcquireRequest) (*CloudAcquireResult, error) {
	if p.outage.Swap(false) {
		return nil, fmt.Errorf("%w: failed to discover Compute Manager", ErrCloudAcquireUnsent)
	}
	p.sent <- req
	return nil, ErrCloudAcquireAmbiguous
}

// A fresh worker can lose approval after the HTTP handler has committed
// an order. A second client can then authorize retry or a new review.
func TestStagingOrderRetryAndReplacement(t *testing.T) {
	for _, tc := range []struct{ replace, outage bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		t.Run(fmt.Sprintf("replace=%t/outage=%t", tc.replace, tc.outage), func(t *testing.T) {
			ctx := context.Background()
			repo, body, receipt, _, _ := stagingQualification(t)
			body.Platforms = []string{"linux-x64"}
			body.ReleaseVersion = "1.0.0"
			body.ReadinessReviewKey = "review-a"
			var reads atomic.Int32
			approved := time.Now().UTC()
			approval := func(_ context.Context, key string) (*ReadinessApproval, error) {
				if reads.Add(1) == 3 && !tc.outage {
					return nil, nil
				}
				return &ReadinessApproval{Key: key, ProfileID: CloudA2ProfileID, CandidateCommit: body.GitCommitHash, ArtifactDigest: body.ArtifactDigest,
					CandidateID: body.CandidateID, DestinationRevisionID: body.DestinationRevisionID, AuthorizationEpoch: 1, Channel: "staging", Targets: body.Platforms,
					PolicyVersion: 4, PolicyDigest: "sha256:policy", EvidenceSetDigest: "sha256:evidence", Status: "approved", ApprovedAt: &approved}, nil
			}
			owner := &stagingOrderProbe{sent: make(chan CloudAcquireRequest, 4)}
			owner.outage.Store(tc.outage)
			allow := func(context.Context) error { return nil }
			h := NewHandler(repo, newMockLPBSConfig(), nil, &mockOrch{}, nil).WithAuthorization(allow).WithExecutionAuthorization(allow).
				WithReadinessLookup(approval).WithIdentityRepository(repo).WithCloudQualification(cloudQualificationStub{receipt}).WithDurableOperations(true).WithCloudComputeAcquirer(owner)
			start := func(b StartRequest, want int) string {
				t.Helper()
				raw, _ := json.Marshal(b)
				w := httptest.NewRecorder()
				h.Start(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(raw)), map[string]string{"id": CloudA2ProfileID}))
				if w.Code != want {
					t.Fatalf("start status=%d want=%d %s", w.Code, want, w.Body)
				}
				var out struct {
					ID string `json:"operation_id"`
				}
				json.Unmarshal(w.Body.Bytes(), &out)
				return out.ID
			}
			resume := func(id string, want int) {
				t.Helper()
				w := httptest.NewRecorder()
				h.ResumeCloudOperation(w, mux.SetURLVars(httptest.NewRequest(http.MethodPost, "/", nil), map[string]string{"operation_id": id}))
				if w.Code != want {
					t.Fatalf("resume status=%d want=%d %s", w.Code, want, w.Body)
				}
			}
			next := body
			next.ReadinessReviewKey = "review-b"
			next.IdempotencyKey = stagingOrderPrefix + ":" + next.ReadinessReviewKey
			id := start(body, http.StatusOK)
			old := settledOrder(t, repo, id, unsentStage)
			if len(owner.sent) != 0 || start(body, http.StatusOK) != id {
				t.Fatal("unsent order dispatched or lost its replay key")
			}
			if tc.replace {
				lease, ok, err := repo.AcquireOperationLease(ctx, id, "delayed-retry", time.Minute)
				if err != nil || !ok {
					t.Fatal("retry lease", err)
				}
				start(next, http.StatusConflict)
				if err := repo.ReleaseOperationLease(ctx, lease); err != nil {
					t.Fatal(err)
				}
				fresh := start(next, http.StatusOK)
				if fresh == id || fresh == "" {
					t.Fatal("missing replacement order")
				}
				if h.retryStillCurrent(httptest.NewRecorder(), ctx, old) {
					t.Fatal("late retry accepted after replacement")
				}
				resume(id, http.StatusConflict)
				if start(body, http.StatusOK) != id {
					t.Fatal("replaced order lost its historic replay key")
				}
				id = fresh
			} else {
				receipt.ReceiptId = "other-order"
				resume(id, http.StatusPreconditionFailed)
				receipt.ReceiptId = body.CloudQualificationReceiptID
				resume(id, http.StatusAccepted)
			}
			settledOrder(t, repo, id, "acquire-reconcile")
			if len(owner.sent) != 1 {
				t.Fatalf("%d acquire attempts", len(owner.sent))
			}
			order := <-owner.sent
			if order.IdempotencyKey != "dm-acquire:"+id || order.ReceiptExpected {
				t.Fatalf("unexpected initial order %q", order.IdempotencyKey)
			}
			// Lost reply. A second build cannot replace the uncertain order, and
			// the only permitted dispatch to CM is a lookup on the original key.
			third := body
			third.ReadinessReviewKey = "review-c"
			third.IdempotencyKey = stagingOrderPrefix + ":" + third.ReadinessReviewKey
			start(third, http.StatusConflict)
			// Even an adapter returning an unsent error during a lookup cannot
			// clear the uncertainty from an earlier dispatch.
			owner.outage.Store(true)
			resume(id, http.StatusAccepted)
			settledOrder(t, repo, id, "acquire-reconcile")
			start(third, http.StatusConflict)
			resume(id, http.StatusAccepted)
			settledOrder(t, repo, id, "acquire-reconcile")
			if len(owner.sent) != 1 {
				t.Fatal("missing receipt lookup")
			}
			lookup := <-owner.sent
			if lookup.IdempotencyKey != order.IdempotencyKey || !lookup.ReceiptExpected {
				t.Fatal("lost reply allowed a new order")
			}
		})
	}
}

func settledOrder(t *testing.T, repo *SQLRepository, id, stage string) *Operation {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		op, err := repo.GetOperation(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		var active int
		if err := repo.db.QueryRowContext(context.Background(), "SELECT count(*) FROM release_operation_leases WHERE operation_id=? AND lease_until>CURRENT_TIMESTAMP", id).Scan(&active); err != nil {
			t.Fatal(err)
		}
		if active == 0 && op.Status != OperationRunning && op.Status != OperationQueued {
			if op.ActiveStage != stage {
				t.Fatalf("order %s: stage %s, want %s: %s", id, op.ActiveStage, stage, strings.TrimSpace(op.Error))
			}
			t.Logf("%s %s", op.Status, op.ActiveStage)
			return op
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("order did not settle")
	return nil
}
