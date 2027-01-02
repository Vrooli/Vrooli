package deploymentsvc

import (
	"context"
	"testing"
	"time"

	"connectrpc.com/connect"

	"scenario-to-cloud/deploymentmetrics"
	"scenario-to-cloud/domain"

	measuresv1 "github.com/vrooli/vrooli/packages/proto/gen/go/measures/v1"
	deploymentsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/scenario-to-cloud/v1/deployments"
)

type perfSource struct {
	rows []domain.OperationRunRow
}

func (p perfSource) ListTerminalOperationRuns(context.Context, time.Time, time.Time) ([]domain.OperationRunRow, error) {
	return p.rows, nil
}

func terminalRun(start, terminal time.Time, downtimeSeconds *int64) domain.OperationRunRow {
	receipts := "[]"
	if downtimeSeconds != nil {
		stopAt := start.Add(time.Second)
		startAt := stopAt.Add(time.Duration(*downtimeSeconds) * time.Second)
		receipts = `[{"step":"workload.stop","outcome":"succeeded","source":"worker","completed_at":"` +
			stopAt.Format(time.RFC3339Nano) + `"},{"step":"workload.start","outcome":"succeeded","source":"worker","completed_at":"` +
			startAt.Format(time.RFC3339Nano) + `"}]`
	}
	op := &domain.CloudOperation{
		ID: "op-1", DeploymentID: "dep-1", State: domain.OperationSucceeded,
		Plan:      []byte(`{"scope":"runtime"}`),
		CreatedAt: start, UpdatedAt: terminal, TerminalAt: &terminal,
		StepReceipts: []byte(receipts),
	}
	return domain.OperationRunRow{Operation: op, ScenarioID: "demo-app", Environment: "production"}
}

// TestSummarizeDeploymentPerformanceRPC proves the RPC adapts the shared query
// path: it resolves the canonical window, folds the durable runs and returns
// avg/min/max/count with the unknown-downtime count.
func TestSummarizeDeploymentPerformanceRPC(t *testing.T) {
	start := time.Date(2026, 1, 5, 10, 0, 0, 0, time.UTC)
	dt := int64(30)
	svc := New(nil, nil).WithPerformance(perfSource{rows: []domain.OperationRunRow{
		terminalRun(start, start.Add(10*time.Minute), &dt),
		terminalRun(start, start.Add(5*time.Minute), nil),
	}}).WithClock(func() time.Time { return time.Date(2026, 1, 20, 0, 0, 0, 0, time.UTC) })

	resp, err := svc.SummarizeDeploymentPerformance(context.Background(), connect.NewRequest(&deploymentsv1.SummarizeDeploymentPerformanceRequest{
		Window: &measuresv1.TimeWindow{Window: &measuresv1.TimeWindow_Token{Token: measuresv1.TimeWindowToken_TIME_WINDOW_TOKEN_THIS_MONTH}},
	}))
	if err != nil {
		t.Fatalf("summarize: %v", err)
	}
	msg := resp.Msg
	if msg.GetRunCount() != 2 {
		t.Fatalf("run count = %d, want 2", msg.GetRunCount())
	}
	if msg.GetDuration().GetAvgMs() != 450000 {
		t.Fatalf("duration avg = %v, want 450000", msg.GetDuration().GetAvgMs())
	}
	if msg.GetDuration().GetMinMs() != 300000 || msg.GetDuration().GetMaxMs() != 600000 {
		t.Fatalf("duration min/max = %d/%d", msg.GetDuration().GetMinMs(), msg.GetDuration().GetMaxMs())
	}
	if msg.GetDowntime().GetCount() != 1 || msg.GetDowntime().GetAvgMs() != 30000 {
		t.Fatalf("downtime stats = %+v", msg.GetDowntime())
	}
	if msg.GetDowntimeUnknownCount() != 1 {
		t.Fatalf("downtime unknown = %d, want 1", msg.GetDowntimeUnknownCount())
	}
}

// TestSummarizeDeploymentPerformance_Unconfigured proves a missing source is a
// typed internal error, never a fabricated answer.
func TestSummarizeDeploymentPerformance_Unconfigured(t *testing.T) {
	svc := New(nil, nil)
	_, err := svc.SummarizeDeploymentDuration(context.Background(), connect.NewRequest(&deploymentsv1.SummarizeDeploymentPerformanceRequest{}))
	if err == nil {
		t.Fatalf("expected an error when the performance source is unconfigured")
	}
}

var _ deploymentmetrics.RowSource = perfSource{}
