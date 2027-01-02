package deploymentmetrics

import (
	"encoding/json"
	"testing"
	"time"

	"scenario-to-cloud/domain"
)

func ts(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return v
}

// op builds a terminal operation with the given receipts.
func op(t *testing.T, state domain.OperationState, created, terminal string, receipts ...domain.StepReceipt) *domain.CloudOperation {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"scope": "runtime"})
	plan := json.RawMessage(raw)
	receiptJSON, _ := json.Marshal(receipts)
	createdAt := ts(t, created)
	terminalAt := ts(t, terminal)
	return &domain.CloudOperation{
		ID:           "op-1",
		DeploymentID: "dep-1",
		State:        state,
		Plan:         plan,
		StepReceipts: receiptJSON,
		CreatedAt:    createdAt,
		UpdatedAt:    terminalAt,
		TerminalAt:   &terminalAt,
	}
}

func succeeded(step, started, completed string) domain.StepReceipt {
	return domain.StepReceipt{Step: step, Outcome: domain.StepSucceeded, Source: "worker", StartedAt: started, CompletedAt: completed}
}

func TestDerive_DurationAndDowntime(t *testing.T) {
	cases := []struct {
		name         string
		op           *domain.CloudOperation
		wantDuration *int64
		wantMeasured bool
		wantDowntime *int64
		wantReason   string
	}{
		{
			name: "update with a measured swap window",
			op: op(t, domain.OperationSucceeded,
				"2026-01-01T10:00:00Z", "2026-01-01T10:10:00Z",
				succeeded(StepWorkloadStop, "2026-01-01T10:03:00Z", "2026-01-01T10:03:20Z"),
				succeeded(StepWorkloadStart, "2026-01-01T10:03:25Z", "2026-01-01T10:04:00Z"),
			),
			wantDuration: ptr(int64(600000)),
			wantMeasured: true,
			wantDowntime: ptr(int64(40000)),
		},
		{
			name: "first deploy has no predecessor to stop",
			op: op(t, domain.OperationSucceeded,
				"2026-01-01T10:00:00Z", "2026-01-01T10:20:00Z",
				succeeded("release.deliver", "2026-01-01T10:01:00Z", "2026-01-01T10:05:00Z"),
				succeeded(StepWorkloadStart, "2026-01-01T10:10:00Z", "2026-01-01T10:12:00Z"),
			),
			wantDuration: ptr(int64(1200000)),
			wantMeasured: false,
			wantReason:   ReasonFirstDeploy,
		},
		{
			name: "no-op stop is a measured zero",
			op: op(t, domain.OperationSucceeded,
				"2026-01-01T10:00:00Z", "2026-01-01T10:05:00Z",
				domain.StepReceipt{Step: StepWorkloadStop, Outcome: domain.StepUnchanged, Source: "worker", CompletedAt: "2026-01-01T10:02:00Z"},
			),
			wantDuration: ptr(int64(300000)),
			wantMeasured: true,
			wantDowntime: ptr(int64(0)),
			wantReason:   ReasonNoSwap,
		},
		{
			name: "stopped but not restarted leaves an open window",
			op: op(t, domain.OperationFailed,
				"2026-01-01T10:00:00Z", "2026-01-01T10:07:00Z",
				succeeded(StepWorkloadStop, "2026-01-01T10:02:00Z", "2026-01-01T10:02:10Z"),
			),
			wantDuration: ptr(int64(420000)),
			wantMeasured: false,
			wantReason:   ReasonStopNotRestarted,
		},
		{
			name: "failed stop never opened a window",
			op: op(t, domain.OperationFailed,
				"2026-01-01T10:00:00Z", "2026-01-01T10:03:00Z",
				domain.StepReceipt{Step: StepWorkloadStop, Outcome: domain.StepFailed, Source: "worker", CompletedAt: "2026-01-01T10:02:00Z"},
			),
			wantDuration: ptr(int64(180000)),
			wantMeasured: false,
			wantReason:   ReasonStopNotCompleted,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Derive(tc.op)
			assertInt64Ptr(t, "duration_ms", got.DurationMs, tc.wantDuration)
			if got.Downtime.Measured != tc.wantMeasured {
				t.Fatalf("downtime measured = %v, want %v (reason %q)", got.Downtime.Measured, tc.wantMeasured, got.Downtime.Reason)
			}
			assertInt64Ptr(t, "downtime_ms", got.Downtime.Ms, tc.wantDowntime)
			if tc.wantReason != "" && got.Downtime.Reason != tc.wantReason {
				t.Fatalf("reason = %q, want %q", got.Downtime.Reason, tc.wantReason)
			}
		})
	}
}

func TestDerive_NonTerminalHasNoDuration(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{"scope": "runtime"})
	running := &domain.CloudOperation{
		ID: "op-2", DeploymentID: "dep-1", State: domain.OperationRunning,
		Plan: json.RawMessage(raw), CreatedAt: ts(t, "2026-01-01T10:00:00Z"),
	}
	got := Derive(running)
	if got.DurationMs != nil {
		t.Fatalf("running operation reported a duration: %d", *got.DurationMs)
	}
	if got.Terminal() {
		t.Fatalf("running operation reported terminal")
	}
}

func TestDerive_NilOperation(t *testing.T) {
	if got := Derive(nil); got.OperationID != "" || got.DurationMs != nil {
		t.Fatalf("nil operation derived %+v", got)
	}
}

func TestDerive_ScopeFromPlan(t *testing.T) {
	got := Derive(op(t, domain.OperationSucceeded, "2026-01-01T10:00:00Z", "2026-01-01T10:01:00Z"))
	if got.Scope != "runtime" {
		t.Fatalf("scope = %q, want runtime", got.Scope)
	}
	if got.Outcome != string(domain.OperationSucceeded) {
		t.Fatalf("outcome = %q", got.Outcome)
	}
}

func ptr[T any](v T) *T { return &v }

func assertInt64Ptr(t *testing.T, name string, got, want *int64) {
	t.Helper()
	if got == nil && want == nil {
		return
	}
	if got == nil || want == nil {
		t.Fatalf("%s = %v, want %v", name, fmtPtr(got), fmtPtr(want))
	}
	if *got != *want {
		t.Fatalf("%s = %d, want %d", name, *got, *want)
	}
}

func fmtPtr(v *int64) string {
	if v == nil {
		return "<nil>"
	}
	return time.Duration(*v).String()
}
