package main

import (
	"encoding/json"
	"strings"

	"scenario-to-cloud/domain"
	"scenario-to-cloud/execplan"
)

// Check the committed activation under the exact plan that was admitted.
// A resumed worker can reuse a committed step from its own earlier fence.
func deploymentActivation(op *domain.CloudOperation, dep *domain.Deployment, release domain.ReceiptRelease) bool {
	var plan execplan.Plan
	if json.Unmarshal(op.Plan, &plan) != nil || plan.DeploymentID != dep.ID || plan.ScenarioID != dep.ScenarioID || plan.Environment != dep.Ref().Environment {
		return false
	}
	digest, err := plan.SemanticDigest()
	if err != nil || digest != op.PlanDigest || !planMatchesDestination(&plan, dep) {
		return false
	}
	action := plan.Action(execplan.OpReleaseActivate)
	return admittedRelease(action, &plan, dep, release) && committedActivation(op)
}

func planMatchesDestination(plan *execplan.Plan, dep *domain.Deployment) bool {
	if plan.Scope != execplan.ScopeFull && plan.Scope != execplan.ScopeRuntime {
		return false
	}
	// Older plans can omit the target projection. The durable deployment
	// fence is still required. Never ignore an explicit target binding.
	return plan.Target == (execplan.Target{}) || plan.Target == execplan.TargetOf(dep.Target)
}

func admittedRelease(action *execplan.Action, plan *execplan.Plan, dep *domain.Deployment, release domain.ReceiptRelease) bool {
	if action == nil || action.OwnerOperation != execplan.OpReleaseActivate || dep.BundleSHA256 == nil {
		return false
	}
	// vps.releaseRefFor pins the archive hash in release_digest. A built
	// artifact set also carries the immutable release ID in release_id.
	if plan.ReleaseDigest != "" && !sameReceiptDigest(plan.ReleaseDigest, *dep.BundleSHA256) {
		return false
	}
	if digest := action.Inputs["release_digest"]; digest != "" && !sameReceiptDigest(digest, plan.ReleaseDigest) {
		return false
	}
	id := action.Inputs["release_id"]
	return id == "" || sameReceiptDigest(id, release.ReleaseDigest)
}

func sameReceiptDigest(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(a, "sha256:"), strings.TrimPrefix(b, "sha256:"))
}

func committedActivation(op *domain.CloudOperation) bool {
	step, ok := op.Receipt(execplan.OpReleaseActivate)
	return ok && step.Fence > 0 && step.Fence <= op.Fence &&
		(step.OwnerOperation == "" || step.OwnerOperation == execplan.OpReleaseActivate) &&
		(step.Outcome == domain.StepSucceeded || step.Outcome == domain.StepUnchanged)
}
