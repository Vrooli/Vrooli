package dochealing

import (
	"context"
	"testing"
	"time"
)

type contextProbeKey struct{}

type contextSnapshot struct {
	value        any
	err          error
	hasDeadline  bool
	deadlineLeft time.Duration
}

type contextProbeAgent struct{ observed chan contextSnapshot }

func (a contextProbeAgent) CreateRun(context.Context, AgentRunRequest) (string, error) {
	return "run", nil
}
func (a contextProbeAgent) GetRun(ctx context.Context, _ string) (*AgentRun, error) {
	deadline, hasDeadline := ctx.Deadline()
	a.observed <- contextSnapshot{value: ctx.Value(contextProbeKey{}), err: ctx.Err(), hasDeadline: hasDeadline, deadlineLeft: time.Until(deadline)}
	return &AgentRun{ID: "run", Status: RunStatusFailed}, nil
}
func (contextProbeAgent) GetRunEvents(context.Context, string, int64) ([]AgentRunEvent, error) {
	return nil, nil
}
func (contextProbeAgent) GetRunDiff(context.Context, string) (*RunDiff, error) { return nil, nil }
func (contextProbeAgent) ApproveRun(context.Context, ApprovalRequest) (*ApproveResult, error) {
	return nil, nil
}
func (contextProbeAgent) RejectRun(context.Context, RejectRequest) error { return nil }

type contextProbeStore struct{ observed chan contextSnapshot }

func (contextProbeStore) CreateJob(context.Context, HealRequest, *float64) (string, error) {
	return "job", nil
}
func (contextProbeStore) GetJob(context.Context, string) (HealJob, bool, error) {
	return HealJob{}, false, nil
}
func (contextProbeStore) MarkRunning(context.Context, string, string, time.Time) error { return nil }
func (contextProbeStore) UpdateProgress(context.Context, string, string) error         { return nil }
func (contextProbeStore) UpdateReview(context.Context, string, *DiffPreview, *float64, string, time.Time) error {
	return nil
}
func (contextProbeStore) UpdateError(context.Context, string, string) error { return nil }
func (contextProbeStore) MarkApproved(context.Context, string, string, time.Time, *float64) error {
	return nil
}
func (contextProbeStore) MarkRejected(context.Context, string, string, string, time.Time) error {
	return nil
}
func (s contextProbeStore) FailJob(ctx context.Context, _ string, _ string, _ time.Time) error {
	deadline, hasDeadline := ctx.Deadline()
	s.observed <- contextSnapshot{value: ctx.Value(contextProbeKey{}), err: ctx.Err(), hasDeadline: hasDeadline, deadlineLeft: time.Until(deadline)}
	return nil
}

func TestHealRequestNormalize(t *testing.T) {
	req := HealRequest{
		ScenarioName:   "  alpha ",
		Issues:         []string{"  fix docs  ", " ", "\t"},
		TimeoutSeconds: 0,
	}
	if err := req.normalize(); err != nil {
		t.Fatalf("normalize failed: %v", err)
	}
	if req.ScenarioName != "alpha" {
		t.Fatalf("expected scenario alpha, got %q", req.ScenarioName)
	}
	if len(req.Issues) != 1 || req.Issues[0] != "fix docs" {
		t.Fatalf("unexpected issues: %+v", req.Issues)
	}
	if req.TimeoutSeconds == 0 {
		t.Fatalf("expected default timeout to be set")
	}
}

func TestHealRequestNormalizeRequiresScenario(t *testing.T) {
	req := HealRequest{}
	if err := req.normalize(); err == nil {
		t.Fatalf("expected error for missing scenario")
	}
}

func TestTrackRunOutlivesRequestCancellationWithBoundedContext(t *testing.T) {
	agentContexts := make(chan contextSnapshot, 1)
	storeContexts := make(chan contextSnapshot, 1)
	service := &Service{
		agent:        contextProbeAgent{observed: agentContexts},
		store:        contextProbeStore{observed: storeContexts},
		pollInterval: time.Millisecond,
		now:          time.Now,
	}
	requestCtx, cancel := context.WithCancel(context.WithValue(context.Background(), contextProbeKey{}, "request-trace"))
	cancel()
	done := make(chan struct{})
	go func() {
		service.trackRun(requestCtx, "job", "run", HealRequest{ScenarioName: "scenario"}, nil, time.Second)
		close(done)
	}()

	select {
	case observed := <-agentContexts:
		if got := observed.value; got != "request-trace" {
			t.Fatalf("tracker lost request context value: got %v", got)
		}
		if observed.err != nil {
			t.Fatalf("tracker inherited request cancellation: %v", observed.err)
		}
		if !observed.hasDeadline || observed.deadlineLeft <= 0 {
			t.Fatalf("tracker context is not bounded by the job timeout: %+v", observed)
		}
	case <-time.After(time.Second):
		t.Fatal("tracker did not query the durable agent run")
	}
	select {
	case observed := <-storeContexts:
		if observed.err != nil {
			t.Fatalf("failure persistence used canceled context: %v", observed.err)
		}
	case <-time.After(time.Second):
		t.Fatal("tracker did not persist the failed run")
	}
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("tracker did not finish after the agent run failed")
	}
}
