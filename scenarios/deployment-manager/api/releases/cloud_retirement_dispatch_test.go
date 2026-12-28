package releases

import (
	"context"
	"errors"
	"net/http/httptest"
	"testing"
)

type dispatchObserver struct {
	*mockOrch
	saved *CloudStep
	err   error
	reads int
}

func (d *dispatchObserver) ConfirmStagingDispatchSettled(ctx context.Context, step *CloudStep, target, instance string) error {
	d.reads++
	lease, ok := operationLeaseFromContext(ctx)
	if !ok || lease.OperationID != step.OperationID || instance != "cm-fixture-1" || target != "machine:machine-198.51.100.1" {
		return errors.New("missing fence or target")
	}
	if step.DeploymentID != d.saved.DeploymentID || step.OwnerOperationID != d.saved.OwnerOperationID || step.RequestKey != d.saved.RequestKey || step.State != d.saved.State {
		return errors.New("wrong identity")
	}
	return d.err
}

func dispatchAfterRefusal(t *testing.T, state string) (*endedOrder, *dispatchObserver) {
	t.Helper()
	f := terminalOrder(t, state)
	saved, err := f.repo.GetCloudStep(t.Context(), f.id)
	if err != nil || saved == nil {
		t.Fatal("missing dispatch")
	}
	observer := &dispatchObserver{mockOrch: &mockOrch{}, saved: saved}
	f.h.orch = observer
	return f, observer
}

func TestTerminalRetirementAfterRefusedDispatch(t *testing.T) {
	for _, state := range []string{"intent", "deployment_ready", "operation_admitted"} {
		t.Run(state, func(t *testing.T) {
			f, observer := dispatchAfterRefusal(t, state)
			original := settledOrder(t, f.repo, f.id, "orchestrate")
			serverOrderCall(t, f.h.ResumeCloudOperation, f.id, 412)
			retirementCall(t, f.h, f.id, "?intent=cancel-reservation", 409)
			observer.err = errors.New("active, uncertain or mismatched dispatch")
			retirementCall(t, f.h, f.id, importQuery, 409)
			if f.reads != 0 {
				t.Fatal("unconfirmed owner dispatch allowed retirement lookup")
			}
			beginNextOrder(t, f.repo, false)
			observer.err = nil
			got := retirementCall(t, f.h, f.id, importQuery, 200)
			if got.Status != OperationFailed || got.ActiveStage != original.ActiveStage || got.Error != original.Error || got.CloudStep.State != state {
				t.Fatal("original failure lost")
			}
			assertExpiredDispatch(t, f, observer, original)
			assertImported(t, f, got)
			beginNextOrder(t, f.repo, true)
		})
	}
}

func assertExpiredDispatch(t *testing.T, f *endedOrder, observer *dispatchObserver, before *Operation) {
	t.Helper()
	serverOrderCall(t, f.h.ResumeCloudOperation, f.id, 409)
	serverOrderCall(t, f.h.ResumeCloudVerification, f.id, 409)
	if f.h.retryStillCurrent(httptest.NewRecorder(), t.Context(), before) {
		t.Fatal("old approval can race retirement")
	}
	inventory, err := f.repo.StagingOrders(t.Context())
	if err != nil || !inventory.LatestRetired {
		t.Fatalf("missing retired order: %v", err)
	}
	if observer.reads != 2 || observer.called != 0 {
		t.Fatal("unexpected owner read or dispatch")
	}
}

func TestTerminalRetirementRacingDispatch(t *testing.T) {
	f, _ := dispatchAfterRefusal(t, "deployment_ready")
	f.callback = func(ctx context.Context) {
		_, err := f.repo.db.ExecContext(ctx, "UPDATE release_operation_cloud_steps SET owner_operation_id='late',state='operation_admitted' WHERE operation_id=?", f.id)
		if err != nil {
			t.Fatal(err)
		}
	}
	retirementCall(t, f.h, f.id, importQuery, 409)
	if f.cm.calls != 0 || f.reads != 1 {
		t.Fatal("unexpected owner calls")
	}
	beginNextOrder(t, f.repo, false)
}

func TestTerminalRetirementDispatchLosesAuthority(t *testing.T) {
	f, _ := dispatchAfterRefusal(t, "operation_admitted")
	f.callback = func(context.Context) {
		f.h.WithRecoveryAuthorization(func(context.Context) error { return errors.New("grant retired") })
	}
	retirementCall(t, f.h, f.id, importQuery, 401)
	if f.reads != 1 || f.cm.calls != 0 {
		t.Fatal("expected one observation only")
	}
	beginNextOrder(t, f.repo, false)
}
