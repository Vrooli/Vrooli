package releases

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/encoding/protojson"
)

func beginNextOrder(t *testing.T, repo *SQLRepository, allow bool) {
	t.Helper()
	req := acquireDeployRequest()
	req.ReleaseID = "replacement"
	req.IdempotencyKey = stagingOrderPrefix + ":review-new"
	req.ReadinessReviewKey = "review-new"
	req.CloudAcquireIdempotencyKey = "dm-acquire:" + operationIDForRelease(req.ReleaseID)
	req.CloudSpendQuoteIdempotencyKey = req.CloudAcquireIdempotencyKey
	req.CloudAcquirePlan = nil
	raw, err := snapshotForDeployRequest(req)
	if err != nil {
		t.Fatal(err)
	}
	release := &Release{ID: req.ReleaseID, ProfileID: req.ProfileID, IdempotencyKey: req.IdempotencyKey, Channel: "staging", GitCommitHash: "new-commit", ReleaseVersion: "1.0.1", ReadinessReviewKey: req.ReadinessReviewKey}
	op := &Operation{ID: operationIDForRelease(req.ReleaseID), ReleaseID: req.ReleaseID, ProfileID: req.ProfileID, IdempotencyKey: req.IdempotencyKey, RequestSnapshot: raw}
	err = repo.InsertWithOperation(context.Background(), release, op)
	if allow && err != nil {
		t.Fatalf("new staging order: %v", err)
	}
	if !allow && !errors.Is(err, ErrStagingOrderExists) && !errors.Is(err, errConcurrentStart) {
		t.Fatalf("unsettled order did not guard admission: %v", err)
	}
}

func TestStagingOrderAfterRefusal(t *testing.T) {
	for _, tc := range []struct {
		name  string
		allow bool
	}{
		{"exact", true}, {"error only", false}, {"foreign order", false}, {"instance allocated", false}, {"unsettled", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, repo := newAcquireSQLRepo(t)
			defer db.Close()
			ctx := context.Background()
			req := acquireDeployRequest()
			req.IdempotencyKey = stagingOrderPrefix
			seedAcquireOperation(t, ctx, repo, req)
			id := operationIDForRelease(req.ReleaseID)
			receipt := &instancev1.SpendReceipt{RequestState: "refused", IdempotencyKey: req.CloudAcquireIdempotencyKey, Provider: "hetzner", Size: "cx23", Region: "nbg1"}
			switch tc.name {
			case "foreign order":
				receipt.IdempotencyKey = "dm-acquire:someone-else"
			case "instance allocated":
				receipt.InstanceId = "an-instance"
			case "unsettled":
				receipt.RequestState = "open"
			}
			raw, err := protojson.Marshal(&instancev1.GetAcquireReceiptResponse{SpendReceipt: receipt, State: "blocked"})
			if err != nil {
				t.Fatal(err)
			}
			var refusal error = &CloudOrderRefusal{Receipt: raw, Reason: "cap reached"}
			if tc.name == "error only" {
				refusal = errors.New(refusal.Error())
			}
			owner := &acquireFixture{repo: repo, err: refusal}
			h := NewHandler(repo, nil, nil, &mockOrch{}, nil).WithCloudComputeAcquirer(owner)
			h.executeRelease(ctx, id, req.ReleaseID, "", req)
			op, err := repo.GetOperation(ctx, id)
			if err != nil || owner.calls != 1 {
				t.Fatalf("owner calls=%d err=%v", owner.calls, err)
			}
			if (op.ActiveStage == refusedStage) != tc.allow {
				t.Fatalf("stage %q: %s", op.ActiveStage, op.Error)
			}
			beginNextOrder(t, repo, tc.allow)
		})
	}
}

func TestStagingOrderAfterRetirement(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		allow        bool
	}{
		{"released", OperationComplete, true}, {"same approval under another key", OperationComplete, false}, {"canceled reservation", OperationCanceled, true}, {"missing owner", OperationComplete, false}, {"pending", OperationComplete, false}, {"foreign owner", OperationComplete, false}, {"wrong instance", OperationComplete, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, repo := newAcquireSQLRepo(t)
			defer db.Close()
			ctx := context.Background()
			req := teardownTestRequest(t, "hetzner")
			if tc.name == "same approval under another key" {
				req.ReadinessReviewKey = "review-new"
			}
			req.IdempotencyKey = stagingOrderPrefix
			id := operationIDForRelease(req.ReleaseID)
			snapshot, err := snapshotForDeployRequest(req)
			if err != nil {
				t.Fatal(err)
			}
			var durable durableDeployRequest
			if err := json.Unmarshal(snapshot, &durable); err != nil {
				t.Fatal(err)
			}
			release, err := pendingCloudTeardown(id, durable, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			owner := &instancev1.ReleaseReceipt{IdempotencyKey: release.TeardownKey, InstanceId: release.InstanceID, Owner: "deployment-manager", Provider: release.Provider, ProviderInstanceId: release.ProviderInstanceID, State: instancev1.ReleaseState_RELEASE_STATE_RELEASED, Action: "release"}
			release.State = "released"
			switch tc.name {
			case "wrong instance":
				owner.InstanceId = "another-server"
			case "foreign owner":
				owner.Owner = "someone-else"
			case "pending":
				owner.State = instancev1.ReleaseState_RELEASE_STATE_PENDING
				release.State = "pending"
			}
			if tc.name != "missing owner" {
				release.OwnerReceipt, err = protojson.Marshal(owner)
				if err != nil {
					t.Fatal(err)
				}
			}
			req.CloudTeardownReceipt = release
			seedAcquireOperation(t, ctx, repo, req)
			if _, err := db.Exec("UPDATE release_operations SET status=? WHERE id=?", tc.status, id); err != nil {
				t.Fatal(err)
			}
			beginNextOrder(t, repo, tc.allow)
		})
	}
}
