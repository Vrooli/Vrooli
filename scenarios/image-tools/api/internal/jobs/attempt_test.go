package jobs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueuedRouteCarriesReceiptBeforeAndAfterWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const key = MetaRoutePrefix + "reason"
	m := startManager(t, Config{
		Reroute: func(context.Context, Job) (*Reroute, error) {
			return &Reroute{Lane: LaneNetwork, Payload: []byte("alternate"), Meta: map[string]string{key: "waiting locally"}}, nil
		},
		Runner: func(_ context.Context, j Job, _ func(int, string)) (Result, error) {
			if j.Meta[key] != "waiting locally" {
				return Result{}, errors.New("lost queued route facts")
			}
			return Result{Ref: "out/ok"}, nil
		},
	})
	j, err := m.Submit(ctx, Spec{Operation: "test", Lane: LaneCPU})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(ctx, j.ID)
	if err != nil || final.State != StateSucceeded || final.Meta[key] != "waiting locally" {
		t.Fatalf("missing route receipt: %s %q %+v %v", final.State, final.Error, final.Meta, err)
	}
	saved, err := m.st.get(ctx, j.ID)
	if err != nil || saved.Meta[key] != final.Meta[key] {
		t.Fatalf("route was not durable: %v %v", saved.Meta, err)
	}
}

func TestReturnedOutputCannotBeRerouted(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var runs atomic.Int32
	m := startManager(t, Config{Runner: func(context.Context, Job, func(int, string)) (Result, error) {
		if runs.Add(1) > 1 {
			return Result{Ref: "out/repeated"}, nil
		}
		return Result{Ref: "out/incomplete"}, &RouteBackError{Move: Reroute{Lane: LaneCPU}, Cause: errors.New("refused after producing output")}
	}})
	j, err := m.Submit(ctx, Spec{Operation: "test", Lane: LaneNetwork})
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(ctx, j.ID)
	if err != nil || runs.Load() != 1 || final.State != StateFailed || final.ResultRef != "" {
		t.Fatalf("unexpected repeat or release: %d %s %q %v", runs.Load(), final.State, final.ResultRef, err)
	}
}

func TestSubscribedJobDeliversOneTerminalEvent(t *testing.T) {
	for _, updates := range []int{0, 80} {
		t.Run(fmt.Sprintf("updates=%d", updates), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			gate := make(chan struct{})
			m := startManager(t, Config{Runner: func(ctx context.Context, _ Job, emit func(int, string)) (Result, error) {
				select {
				case <-gate:
				case <-ctx.Done():
					return Result{}, ctx.Err()
				}
				for i := range updates {
					emit(i, "working")
				}
				return Result{Ref: "out/finished"}, nil
			}})
			job, err := m.Submit(ctx, Spec{Operation: "test"})
			if err != nil {
				t.Fatal(err)
			}
			events, unsub, err := m.Subscribe(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer unsub()
			close(gate)
			final, err := m.Wait(ctx, job.ID)
			if err != nil {
				t.Fatal(err)
			}
			terminals := 0
			for e := range events {
				if e.State.Terminal() {
					if e.State != final.State || e.Progress != 100 {
						t.Fatalf("unexpected terminal event %+v", e)
					}
					terminals++
				}
			}
			if terminals != 1 {
				t.Fatalf("received %d terminal events", terminals)
			}
		})
	}
}

// Cancellation can win while a retryable release is still waiting for
// the ledger. The job must expose the cleanup error in that case too.
func TestCancelDuringReleaseKeepsFailureReceipt(t *testing.T) {
	old := releaseRetryBudget
	releaseRetryBudget = 0
	t.Cleanup(func() { releaseRetryBudget = old })
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	release, finish := make(chan struct{}), make(chan struct{})
	m := startManager(t, Config{
		Admit: func(ctx context.Context, _ Job) (Admission, error) {
			return Admission{Context: ctx, ReleaseRetryable: true, Release: func(cleanup context.Context) error {
				close(release)
				select {
				case <-finish:
				case <-cleanup.Done():
					return cleanup.Err()
				}
				return errors.New("claim still held")
			}}, nil
		},
		Runner: func(context.Context, Job, func(int, string)) (Result, error) { return Result{Ref: "out/finished"}, nil },
	})
	job, err := m.Submit(ctx, Spec{Operation: "test"})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-release:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	err = m.Cancel(ctx, job.ID)
	close(finish)
	if err != nil {
		t.Fatal(err)
	}
	final, err := m.Wait(ctx, job.ID)
	if err != nil || final.State != StateFailed || final.ResultRef != "" || !strings.Contains(final.Error, "claim still held") {
		t.Fatalf("lost release failure: %s %q %v", final.State, final.Error, err)
	}
}

func TestFailedReceiptKeepsOnlyAnUnreadyProvisioningReport(t *testing.T) {
	const unready = `{"schema_version":1,"ready":false}`
	for _, report := range []string{unready, `{"schema_version":1,"ready":true}`, `{"schema_version":1}`, `{"schema_version":2,"ready":false}`, "unreadable"} {
		got := failedExecutionEvidence(map[string]string{MetaProvisioningEvidence: report, "cost_usd": "0.2", "result_ref": "out/claimed"})
		if got["cost_usd"] != "" || got["result_ref"] != "" || (got[MetaProvisioningEvidence] != "") != (report == unready) {
			t.Errorf("unexpected receipt for %s: %v", report, got)
		}
	}
}
