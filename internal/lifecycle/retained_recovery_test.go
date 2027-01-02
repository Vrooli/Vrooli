package lifecycle

import (
	"testing"

	"github.com/vrooli/vrooli/internal/lifecycle/retainedruntime"
	"github.com/vrooli/vrooli/internal/scenarioruntime"
)

func TestRetainedRecoveryRejectsConflictingOwners(t *testing.T) {
	r := &Runner{Home: t.TempDir()}
	ctx := t.Context()
	store, err := r.runtimeDeps().runtimeRegistry(ctx, r.Home)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	in, err := store.CreateInstance(ctx, scenarioruntime.Instance{Scenario: "sample", Variant: "shadow", Status: scenarioruntime.StatusStopped,
		StartOperationID: "prior-start", RuntimeReleaseID: "prior-release", RuntimeReleaseOperationID: "prior-selection"})
	if err != nil {
		t.Fatal(err)
	}
	op, err := store.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: in.Scenario, Variant: in.Variant, Operation: lifecycleOperationRestart})
	if err != nil {
		t.Fatal(err)
	}
	op, err = store.MarkStartOperationAbandoned(ctx, op.OperationID, "lost controller")
	if err != nil {
		t.Fatal(err)
	}
	c := retainedCutover{InstanceID: in.InstanceID, Generation: in.Generation, StartID: in.StartOperationID,
		Prior: retainedruntime.Selection{ReleaseID: in.RuntimeReleaseID, OperationID: in.RuntimeReleaseOperationID}, CandidateID: "candidate"}
	if err := r.verifyRecoveryVacancy(ctx, op, c); err != nil {
		t.Fatalf("baseline stopped owner: %v", err)
	}
	wrong := c
	wrong.Generation++
	if err := r.verifyRecoveryVacancy(ctx, op, wrong); err == nil {
		t.Fatal("missing prior generation accepted")
	}
	active, err := store.CreateInstance(ctx, scenarioruntime.Instance{Scenario: in.Scenario, Variant: in.Variant, Status: scenarioruntime.StatusRunning})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.verifyRecoveryVacancy(ctx, op, c); err == nil {
		t.Fatal("new owner accepted")
	}
	got, err := store.GetInstance(ctx, active.InstanceID)
	if err != nil || got.Status != scenarioruntime.StatusRunning {
		t.Fatalf("new owner disturbed: %+v %v", got, err)
	}
	if _, err = store.BeginStartOperation(ctx, scenarioruntime.StartOperation{Scenario: in.Scenario, Variant: in.Variant, Operation: lifecycleOperationStop}); err != nil {
		t.Fatal(err)
	}
	if err := r.verifyRecoveryVacancy(ctx, op, c); err == nil {
		t.Fatal("superseded operation accepted")
	}
}

func TestRetainedRecoveryRejectsUnrelatedFence(t *testing.T) {
	_, service, events := restartFenceTestRunner(t, "allow")
	service.mu.Lock()
	service.opID = "original"
	service.closed = true
	service.statusDrained = true
	service.mu.Unlock()
	fence := providerFence{scenario: "alpha", providerInstanceID: "provider-instance", operationID: "original", revision: 7,
		active: true, recoveryTokenDigest: fenceTokenDigest("another-token")}
	if err := fence.resumeAtReplacement(t.Context(), Result{AllocatedPorts: map[string]int{"API_PORT": service.port}}); err == nil {
		t.Fatal("unrelated fence accepted")
	}
	service.mu.Lock()
	defer service.mu.Unlock()
	if !service.closed || len(*events) != 0 {
		t.Fatalf("provider mutated: %v", *events)
	}
}
