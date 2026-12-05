package components

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	componenttestsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/componenttests"
)

func sweepStatus(state string, done, planned int32, current string) *componenttestsv1.ComponentTestSweepStatus {
	return &componenttestsv1.ComponentTestSweepStatus{Id: "cts_1", State: state, Done: done, Planned: planned, Passed: done, Current: current}
}

// scripted serves the given statuses in order, then repeats the last.
func scripted(statuses ...*componenttestsv1.ComponentTestSweepStatus) func(context.Context) (*componenttestsv1.ComponentTestSweepStatus, error) {
	i := 0
	return func(context.Context) (*componenttestsv1.ComponentTestSweepStatus, error) {
		status := statuses[min(i, len(statuses)-1)]
		i++
		return status, nil
	}
}

func TestWaitForSweepPrintsProgressOnChangeAndReturnsTheFinalStatus(t *testing.T) {
	var out bytes.Buffer
	final, err := waitForSweep(context.Background(), scripted(
		sweepStatus("running", 1, 3, "b@1.0.0"),
		sweepStatus("running", 1, 3, "b@1.0.0"), // unchanged: no second line
		sweepStatus("complete", 3, 3, ""),
	), sweepStatus("running", 0, 3, "a@1.0.0"), &out, time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	if final.GetState() != "complete" {
		t.Fatalf("final state %q", final.GetState())
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	want := []string{
		"sweep cts_1: 0/3 done (passed 0, failed 0, blocked 0), now a@1.0.0",
		"sweep cts_1: 1/3 done (passed 1, failed 0, blocked 0), now b@1.0.0",
		"sweep cts_1: 3/3 done (passed 3, failed 0, blocked 0), complete",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Fatalf("progress lines:\n%s", out.String())
	}
}

func TestWaitForSweepStopsOnInterruptedWithoutHanging(t *testing.T) {
	final, err := waitForSweep(context.Background(), scripted(sweepStatus("interrupted", 2, 3, "")), sweepStatus("running", 0, 3, ""), &bytes.Buffer{}, time.Millisecond)
	if err != nil || final.GetState() != "interrupted" {
		t.Fatalf("final %v err %v", final, err)
	}
}

func TestWaitForSweepToleratesBriefReadFailuresButNotForever(t *testing.T) {
	calls := 0
	flaky := func(context.Context) (*componenttestsv1.ComponentTestSweepStatus, error) {
		calls++
		if calls <= 3 {
			return nil, errors.New("identity refresh unavailable")
		}
		return sweepStatus("complete", 3, 3, ""), nil
	}
	final, err := waitForSweep(context.Background(), flaky, sweepStatus("running", 0, 3, ""), &bytes.Buffer{}, time.Millisecond)
	if err != nil || final.GetState() != "complete" {
		t.Fatalf("a brief outage ended the wait: %v %v", final, err)
	}

	dead := func(context.Context) (*componenttestsv1.ComponentTestSweepStatus, error) {
		return nil, errors.New("api down")
	}
	_, err = waitForSweep(context.Background(), dead, sweepStatus("running", 0, 3, ""), &bytes.Buffer{}, time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "keeps running on the server") || !strings.Contains(err.Error(), "cts_1") {
		t.Fatalf("a lasting outage must say the sweep goes on: %v", err)
	}
}

func TestWaitForSweepDetachesOnInterruptAndLeavesTheSweepRunning(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var out bytes.Buffer
	final, err := waitForSweep(ctx, scripted(sweepStatus("complete", 3, 3, "")), sweepStatus("running", 1, 3, "b@1.0.0"), &out, time.Hour)
	if err != nil || final.GetState() != "running" {
		t.Fatalf("an interrupt must return the running status: %v %v", final, err)
	}
	if !strings.Contains(out.String(), "keeps running on the server") {
		t.Fatalf("detach note missing:\n%s", out.String())
	}
}

func TestSweepOutcomeFailsOnlyWhenTheAnswerIsIncomplete(t *testing.T) {
	cases := []struct {
		name   string
		status *componenttestsv1.ComponentTestSweepStatus
		fails  bool
	}{
		{"complete", sweepStatus("complete", 3, 3, ""), false},
		{"running after --no-wait", sweepStatus("running", 0, 3, ""), false},
		{"failed verdicts are the answer", &componenttestsv1.ComponentTestSweepStatus{Id: "x", State: "failed", Failed: 2, Done: 3, Planned: 3}, false},
		{"blocked", sweepStatus("blocked", 2, 3, ""), true},
		{"interrupted", sweepStatus("interrupted", 2, 3, ""), true},
		{"cancelled", sweepStatus("cancelled", 2, 3, ""), true},
		{"errors", &componenttestsv1.ComponentTestSweepStatus{Id: "x", State: "failed", Errors: []string{"a@1: boom"}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := sweepOutcome(tc.status); (err != nil) != tc.fails {
				t.Fatalf("outcome error = %v, want failure %t", err, tc.fails)
			}
		})
	}
}

func TestSweepListReportNamesWhatNeedsAttentionAndWhatToRunNext(t *testing.T) {
	status := &componenttestsv1.ComponentTestSweepStatus{Id: "cts_9", State: "cancelled", Done: 2, Planned: 5, Failures: []string{"Alert@1.0.0: failed"}, Errors: []string{"Chip@1.0.0: renderer unavailable"}}
	report := sweepListReport(status, true)
	if !strings.Contains(report.Summary[0], "2/5 done") || !strings.Contains(report.Summary[0], "cancelled") || len(report.Summary) != 2 {
		t.Fatalf("summary: %#v", report.Summary)
	}
	if len(report.Results) != 2 || report.Results[0] != "Alert@1.0.0: failed" || report.Results[1] != "Chip@1.0.0: renderer unavailable" {
		t.Fatalf("results: %#v", report.Results)
	}
	if len(report.RetrievalHints) != 1 || !strings.Contains(report.RetrievalHints[0], "components sweep --resume") {
		t.Fatalf("hints: %#v", report.RetrievalHints)
	}
}
