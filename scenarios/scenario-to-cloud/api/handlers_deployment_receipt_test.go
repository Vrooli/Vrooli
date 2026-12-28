package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/evidence"
	"scenario-to-cloud/execplan"
	"scenario-to-cloud/operations"
	"scenario-to-cloud/persistence"
)

func receiptActivationPlan(dep *domain.Deployment, bundle, release string) *execplan.Plan {
	return &execplan.Plan{
		SchemaVersion: execplan.SchemaVersion, DeploymentID: dep.ID, ScenarioID: dep.ScenarioID,
		Environment: dep.Environment, Scope: execplan.ScopeFull, Outcome: execplan.OutcomeApply,
		Target:        execplan.TargetOf(dep.Target),
		ReleaseDigest: "sha256:" + bundle,
		Actions: []execplan.Action{{ID: execplan.OpReleaseActivate, OwnerOperation: execplan.OpReleaseActivate, Retry: execplan.RetryObserveThenReplay,
			Inputs: map[string]string{"release_id": release, "release_digest": "sha256:" + bundle}}},
	}
}

// Use real operation ownership, step commits, terminal transitions and the
// same deployment projection as the worker. No host commands are executed.
func finishReceiptOperation(ctx context.Context, repo *persistence.Repository, op *domain.CloudOperation, step string) error {
	fence, err := repo.AcquireWorker(ctx, op.ID, "receipt-worker", time.Minute)
	if err != nil {
		return err
	}
	if err := repo.BeginDeploymentRun(ctx, op.DeploymentID, domain.StatusSetupRunning); err != nil {
		return err
	}
	if err := repo.CommitStep(ctx, op.ID, fence, domain.StepReceipt{Step: step, Outcome: operations.StepSucceeded, Source: "worker"}); err != nil {
		return err
	}
	if err := repo.UpdateDeploymentDeployResult(ctx, op.DeploymentID, json.RawMessage(`{"ok":true}`)); err != nil {
		return err
	}
	if err := repo.SetState(ctx, op.ID, fence, domain.OperationRunning, domain.OperationVerifying, persistence.StatePatch{}); err != nil {
		return err
	}
	if err := repo.SetState(ctx, op.ID, fence, domain.OperationVerifying, domain.OperationSucceeded, persistence.StatePatch{}); err != nil {
		return err
	}
	return repo.UpdateDeploymentStatus(ctx, op.DeploymentID, domain.StatusDeployed, nil, nil)
}

func admitReceiptOperation(t *testing.T, repo *persistence.Repository, update bool, bundle, release string) *domain.CloudOperation {
	t.Helper()
	ctx := t.Context()
	dep, err := repo.GetDeployment(ctx, "dep-pub")
	if err != nil {
		t.Fatal(err)
	}
	plan := receiptActivationPlan(dep, bundle, release)
	if update {
		plan.DesiredRevision = dep.Fence + 1
		plan.CandidateUpdateBindingDigest = "candidate-binding"
		op, created, denied := operations.AdmitCandidateDeploymentUpdate(ctx, repo, dep, dep.Manifest, dep.BundlePath, bundle, 42, "dm-cloud:release-op-update", plan)
		if denied != nil || !created {
			t.Fatal("candidate admission", denied)
		}
		return op
	}
	op, created, denied := operations.Admit(ctx, repo, dep.ID, "dm-cloud:release-op-first", plan)
	if denied != nil || !created {
		t.Fatal("initial admission", denied)
	}
	return op
}

func readSignedOperation(t *testing.T, srv *Server, id, release string) *domain.CloudDeploymentReceipt {
	t.Helper()
	path := "/api/v1/deployments/dep-pub/receipt?operation_id=" + url.QueryEscape(id) + "&release_digest=" + release
	rec, _ := callJSON(t, srv, http.MethodGet, path, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("receipt status=%d %s", rec.Code, rec.Body.String())
	}
	var envelope struct {
		Receipt domain.CloudDeploymentReceipt `json:"receipt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	got := &envelope.Receipt
	if got.OperationID != id || got.ReleaseDigest != release || got.DeploymentID != "dep-pub" || got.TargetKey != "host:203.0.113.10" {
		t.Fatalf("wrong receipt identity: %+v", got)
	}
	if err := got.VerifySignature(t.Context(), srv.publication().signer); err != nil {
		t.Fatal(err)
	}
	return got
}

func makePriorPublication(t *testing.T, srv *Server, governor *fakeGovernor) string {
	t.Helper()
	governor.reviews["rr-1"] = snapshot("rr-1", evidence.ReviewApproved, pubRelease)
	base := "/api/v1/deployments/dep-pub/publication"
	rec, _ := callJSON(t, srv, http.MethodPost, base+"/request", requestBody(pubRelease))
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	rec, response := callJSON(t, srv, http.MethodPost, base+"/apply", map[string]any{"request_key": "req-1", "review_ref": "rr-1", "plan_digest": "sha256:plan"})
	if rec.Code != 200 {
		t.Fatal(rec.Body.String())
	}
	pub := response["publication"].(map[string]any)
	if pub["state"] != evidence.StatePublished {
		t.Fatalf("prior publication %v", pub)
	}
	return pub["operation_id"].(string)
}

func TestSignedReceiptForExecuteAndCandidateUpdate(t *testing.T) {
	for _, name := range []string{"first", "update", "same-release-update"} {
		t.Run(name, func(t *testing.T) {
			srv, repo, gov, _, _ := newPublicationTestServer(t, "receipt-"+name)
			appendPassingEvidence(t, repo, pubRelease, "host:203.0.113.10", nil)
			before, bundle, release := "", pubBundle, pubRelease
			if name != "first" {
				before = makePriorPublication(t, srv, gov)
				readSignedOperation(t, srv, before, pubRelease)
			}
			if name == "update" {
				bundle, release = strings.Repeat("e", 64), pubOther
				srv.publicationDeps.releaseFor = func(sha string) domain.ReceiptRelease {
					if sha != bundle {
						t.Fatal("receipt resolved predecessor bundle")
					}
					return domain.ReceiptRelease{ReleaseDigest: release, ConfigurationDigest: pubConfig}
				}
				appendPassingEvidence(t, repo, release, "host:203.0.113.10", nil)
			}
			op := admitReceiptOperation(t, repo, before != "", bundle, release)
			if err := finishReceiptOperation(t.Context(), repo, op, execplan.OpReleaseActivate); err != nil {
				t.Fatal(err)
			}
			first := readSignedOperation(t, srv, op.ID, release)
			second := readSignedOperation(t, srv, op.ID, release)
			if first.BundleSHA256 != bundle || first.ObservedAt != second.ObservedAt {
				t.Fatal("second read changed the receipt")
			}
			assertScopedPublication(t, srv, op.ID, before)
		})
	}
}

func assertScopedPublication(t *testing.T, srv *Server, current, prior string) {
	t.Helper()
	base := "/api/v1/deployments/dep-pub"
	for _, query := range []string{"?operation_id=" + current, "?request_key=req-1&operation_id=" + current} {
		rec, _ := callJSON(t, srv, http.MethodGet, base+"/publication"+query, nil)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unrelated publication returned: %s", rec.Body.String())
		}
	}
	if prior == "" {
		prior = "other"
	} else {
		rec, data := callJSON(t, srv, http.MethodGet, base+"/publication?operation_id="+url.QueryEscape(prior), nil)
		if rec.Code != http.StatusOK || data["publication"].(map[string]any)["operation_id"] != prior {
			t.Fatal("prior publication no longer independently accessible")
		}
	}
	rec, _ := callJSON(t, srv, http.MethodGet, base+"/receipt?operation_id="+url.QueryEscape(prior), nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("previous operation received current receipt: %s", rec.Body.String())
	}
}

func TestSignedReceiptRefusesUnprovedOrSupersededActivation(t *testing.T) {
	for _, name := range []string{"new worker", "missing activation", "different release", "different bundle", "deployment changed", "stale result", "different target"} {
		t.Run(name, func(t *testing.T) {
			srv, repo, _, _, _ := newPublicationTestServer(t, "receipt-deny-"+strings.ReplaceAll(name, " ", "-"))
			step, bundle, release := execplan.OpReleaseActivate, pubBundle, pubRelease
			switch name {
			case "missing activation":
				step = "provider.read"
			case "different release":
				release = pubOther
			case "different bundle":
				bundle = pubOther
			}
			op := admitReceiptOperation(t, repo, false, bundle, release)
			if err := finishReceiptOperation(t.Context(), repo, op, step); err != nil {
				t.Fatal(err)
			}
			changeDeploymentForReceipt(t, repo, name)
			rec, _ := callJSON(t, srv, http.MethodGet, "/api/v1/deployments/dep-pub/receipt", nil)
			if rec.Code != http.StatusConflict {
				t.Fatalf("signed unproved effect: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func changeDeploymentForReceipt(t *testing.T, repo *persistence.Repository, change string) {
	t.Helper()
	ctx := t.Context()
	dep, err := repo.GetDeployment(ctx, "dep-pub")
	if err != nil {
		t.Fatal(err)
	}
	switch change {
	case "new worker":
		next, _, denied := operations.Admit(ctx, repo, dep.ID, "dm-cloud:subsequent", receiptActivationPlan(dep, pubBundle, pubRelease))
		if denied != nil {
			t.Fatal(denied)
		}
		if _, err := repo.AcquireWorker(ctx, next.ID, "other-worker", time.Minute); err != nil {
			t.Fatal(err)
		}
	case "stale result", "different target":
		if change == "stale result" {
			before := dep.CreatedAt.Add(-time.Hour)
			dep.LastDeployedAt = &before
		} else {
			dep.Target.MachineID = "other-machine"
		}
		if err := repo.UpdateDeployment(ctx, dep); err != nil {
			t.Fatal(err)
		}
	case "deployment changed":
		if err := repo.UpdateDeploymentBundle(ctx, "dep-pub", "/changed", pubOther, 42); err != nil {
			t.Fatal(err)
		}
	}
}
