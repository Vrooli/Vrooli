package runs

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"

	"github.com/vrooli/cli-core/cliapp"
	"github.com/vrooli/cli-core/cliutil"

	runspb "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	"github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
)

// fakeClient implements runs_v1connect.RunsServiceClient with canned responses.
type fakeClient struct {
	runs_v1connect.RunsServiceClient
	list      *runspb.ListRunsResponse
	listReq   *runspb.ListRunsRequest
	compare   *runspb.CompareRunsResponse
	freshness *runspb.CheckFreshnessResponse
	// freshnessFn, when set, overrides the canned freshness response with a
	// per-scenario answer (used by the change-set fan-out tests).
	freshnessFn func(scenario string) (*runspb.CheckFreshnessResponse, error)
}

func (f *fakeClient) ListRuns(_ context.Context, req *connect.Request[runspb.ListRunsRequest]) (*connect.Response[runspb.ListRunsResponse], error) {
	f.listReq = req.Msg
	return connect.NewResponse(f.list), nil
}

func (f *fakeClient) CompareRuns(context.Context, *connect.Request[runspb.CompareRunsRequest]) (*connect.Response[runspb.CompareRunsResponse], error) {
	return connect.NewResponse(f.compare), nil
}

func withFakeClient(t *testing.T, fc runs_v1connect.RunsServiceClient) {
	t.Helper()
	prev := newClient
	newClient = func(*cliutil.APIClient) (runs_v1connect.RunsServiceClient, error) { return fc, nil }
	t.Cleanup(func() { newClient = prev })
}

func TestRunsListRequiresScenario(t *testing.T) {
	var buf bytes.Buffer
	err := runList(nil, []string{}, &buf)
	if err == nil || !strings.Contains(err.Error(), "scenario") {
		t.Fatalf("expected scenario-required error, got %v", err)
	}
}

func TestCostReportLabelsSubsequentFailedPhasesWithoutClaimingIdentity(t *testing.T) {
	phase := &runspb.CostPhaseSummary{
		Target: "demo", Phase: "unit", ProviderScenario: "unit-health",
		SampleCount: 2, TotalWallClockMs: 30_000, RepeatFailureWallClockMs: 10_000,
		RepeatFailureSampleCount: 1,
	}
	line := formatCostRow(phase)
	if !strings.Contains(line, "additional_failed_phase_time=10000ms over 1 execution(s)") {
		t.Fatalf("row should describe additional failed executions: %q", line)
	}
	if strings.Contains(line, "repeat_failure=") {
		t.Fatalf("row must not imply matching failure identity: %q", line)
	}
	report := costReportReport(nil, &runspb.GetCostReportResponse{
		WindowSeconds: 60,
		Phases:        []*runspb.CostPhaseSummary{phase},
	})
	if len(report.Summary) != 2 || !strings.Contains(report.Summary[1], "across subsequent failed executions") {
		t.Fatalf("summary should describe additional failed executions: %v", report.Summary)
	}
	if strings.Contains(report.Summary[1], "re-deriving") {
		t.Fatalf("summary must not claim failure identity: %v", report.Summary[1])
	}
}

func TestRunsListHumanOutput(t *testing.T) {
	withFakeClient(t, &fakeClient{list: &runspb.ListRunsResponse{Runs: []*runspb.RunInfo{
		{RunId: "r2", Status: "passed", StartedAt: "2026-05-26T15:00:00Z"},
		{RunId: "r1", Status: "failed", StartedAt: "2026-05-26T14:00:00Z", Pins: []*runspb.PinInfo{{PinnedBy: "gct"}}},
	}}})

	var buf bytes.Buffer
	if err := runList(nil, []string{"--scenario", "demo"}, &buf); err != nil {
		t.Fatalf("runList: %v", err)
	}
	out := buf.String()
	if !strings.Contains(out, "r2") || !strings.Contains(out, "passed") {
		t.Errorf("missing run row: %q", out)
	}
	if !strings.Contains(out, "[pinned]") {
		t.Errorf("expected pinned marker: %q", out)
	}
}

func TestRunsListContinuesBoundedSnapshotPages(t *testing.T) {
	fc := &fakeClient{list: &runspb.ListRunsResponse{
		Runs:       []*runspb.RunInfo{{RunId: "r2", Status: "failed"}},
		NextCursor: "r2", SnapshotFingerprint: "snapshot-1",
	}}
	withFakeClient(t, fc)
	var buf bytes.Buffer
	if err := runList(nil, []string{
		"--scenario", "demo", "--status", "failed", "--page-size", "100",
		"--cursor", "r1", "--snapshot-fingerprint", "snapshot-1",
	}, &buf); err != nil {
		t.Fatalf("runList: %v", err)
	}
	if fc.listReq.GetPageSize() != 100 || fc.listReq.GetCursor() != "r1" || fc.listReq.GetSnapshotFingerprint() != "snapshot-1" {
		t.Fatalf("request pagination = %+v", fc.listReq)
	}
	if !strings.Contains(buf.String(), "Next page: test-genie runs list --scenario demo --status failed --page-size 100 --cursor r2 --snapshot-fingerprint snapshot-1") {
		t.Fatalf("human output omitted the resumable page command: %q", buf.String())
	}
}

func TestManifestRunsListBindsSnapshotPagination(t *testing.T) {
	fc := &fakeClient{list: &runspb.ListRunsResponse{
		Runs:       []*runspb.RunInfo{{RunId: "r2", Status: "failed"}},
		NextCursor: "r2", SnapshotFingerprint: "snapshot-1",
	}}
	withFakeClient(t, fc)
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{
		{Name: "scenario"}, {Name: "status"}, {Name: "limit"}, {Name: "page-size"},
		{Name: "cursor"}, {Name: "snapshot-fingerprint"},
	}}
	ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{
		"--scenario", "demo", "--status", "failed", "--page-size", "100",
		"--cursor", "r1", "--snapshot-fingerprint", "snapshot-1",
	}, nil, nil, nil)
	if err != nil {
		t.Fatalf("parse manifest run context: %v", err)
	}
	response, err := listRunsCall(nil)(ctx)
	if err != nil {
		t.Fatalf("listRunsCall: %v", err)
	}
	if fc.listReq.GetPageSize() != 100 || fc.listReq.GetCursor() != "r1" || fc.listReq.GetSnapshotFingerprint() != "snapshot-1" {
		t.Fatalf("manifest request pagination = %+v", fc.listReq)
	}
	report := listRunsReport(ctx, response)
	if len(report.Summary) < 2 || !strings.Contains(report.Summary[1], "--cursor r2 --snapshot-fingerprint snapshot-1") {
		t.Fatalf("manifest report omitted continuation metadata: %v", report.Summary)
	}
}

func TestRunsCompareExitCodes(t *testing.T) {
	cases := []struct {
		verdict  string
		wantCode int
		wantErr  bool
	}{
		{"clean", 0, false},
		{"new-failure", 0, false},
		{"regression", exitRegression, true},
		{"not-comparable", exitNotComparable, true},
	}
	for _, tc := range cases {
		t.Run(tc.verdict, func(t *testing.T) {
			withFakeClient(t, &fakeClient{compare: &runspb.CompareRunsResponse{
				Verdict: tc.verdict,
				Phases:  []*runspb.PhaseDiff{{Phase: "playbooks", Verdict: tc.verdict, StatusA: "passed", StatusB: "failed"}},
			}})
			var buf bytes.Buffer
			err := runCompare(nil, []string{"--scenario", "demo", "a", "b"}, &buf)
			if tc.wantErr {
				var ee *exitErr
				if !errors.As(err, &ee) {
					t.Fatalf("expected exitErr, got %v", err)
				}
				if ee.ExitCode() != tc.wantCode {
					t.Errorf("exit code = %d, want %d", ee.ExitCode(), tc.wantCode)
				}
			} else if err != nil {
				t.Fatalf("expected nil error for %s, got %v", tc.verdict, err)
			}
			if !strings.Contains(buf.String(), "Verdict:") {
				t.Errorf("expected verdict line in output: %q", buf.String())
			}
		})
	}
}

func TestRunsCompareRequiresTwoIDs(t *testing.T) {
	withFakeClient(t, &fakeClient{})
	var buf bytes.Buffer
	if err := runCompare(nil, []string{"--scenario", "demo", "only-one"}, &buf); err == nil {
		t.Fatal("expected error for missing second runID")
	}
}

func (f *fakeClient) CheckFreshness(_ context.Context, req *connect.Request[runspb.CheckFreshnessRequest]) (*connect.Response[runspb.CheckFreshnessResponse], error) {
	if f.freshnessFn != nil {
		resp, err := f.freshnessFn(req.Msg.GetTarget())
		if err != nil {
			return nil, err
		}
		return connect.NewResponse(resp), nil
	}
	return connect.NewResponse(f.freshness), nil
}

func TestRunsFreshnessFreshExitsZero(t *testing.T) {
	withFakeClient(t, &fakeClient{freshness: &runspb.CheckFreshnessResponse{
		Target:     "demo",
		TreeDigest: "td:abc",
		Phases: []*runspb.PhaseFreshness{
			{Phase: "unit", Status: "fresh", LastRunId: "r1"},
			{Phase: "business", Status: "fresh", LastRunId: "r1"},
		},
	}})
	var buf bytes.Buffer
	if err := runFreshness(nil, []string{"--scenario", "demo"}, &buf); err != nil {
		t.Fatalf("all-fresh must exit clean, got %v", err)
	}
	if !strings.Contains(buf.String(), "All 2 phase(s) fresh") {
		t.Errorf("missing fresh summary: %q", buf.String())
	}
}

func TestRunsFreshnessStaleExitsOneWithCommand(t *testing.T) {
	withFakeClient(t, &fakeClient{freshness: &runspb.CheckFreshnessResponse{
		Target:     "demo",
		TreeDigest: "td:abc",
		Phases: []*runspb.PhaseFreshness{
			{Phase: "unit", Status: "stale", LastRunCompletedAt: "2026-06-09T00:00:00Z"},
			{Phase: "business", Status: "unknown"},
		},
		SuggestedCommand: "test-genie execute demo --preset quick",
	}})
	var buf bytes.Buffer
	err := runFreshness(nil, []string{"--scenario", "demo"}, &buf)
	var ee *exitErr
	if !errors.As(err, &ee) || ee.ExitCode() != exitRegression {
		t.Fatalf("stale must exit %d, got %v", exitRegression, err)
	}
	out := buf.String()
	if !strings.Contains(out, "test-genie execute demo --preset quick") {
		t.Errorf("missing suggested command: %q", out)
	}
	if !strings.Contains(out, "last passed 2026-06-09T00:00:00Z") {
		t.Errorf("missing last-passed context: %q", out)
	}
}

func TestRunsFreshnessPositionalScenario(t *testing.T) {
	withFakeClient(t, &fakeClient{freshness: &runspb.CheckFreshnessResponse{
		Target: "demo",
		Phases: []*runspb.PhaseFreshness{{Phase: "unit", Status: "fresh"}},
	}})
	var buf bytes.Buffer
	if err := runFreshness(nil, []string{"demo"}, &buf); err != nil {
		t.Fatalf("positional scenario must work, got %v", err)
	}
}

type deletedEvidenceClient struct {
	runs_v1connect.RunsServiceClient
	seen *runspb.ListDeletedRunsRequest
}

func (c *deletedEvidenceClient) ListDeletedRuns(_ context.Context, req *connect.Request[runspb.ListDeletedRunsRequest]) (*connect.Response[runspb.ListDeletedRunsResponse], error) {
	c.seen = req.Msg
	return connect.NewResponse(&runspb.ListDeletedRunsResponse{DeletedRuns: []*runspb.DeletedRunInfo{{RunId: "run-7", Reason: "retention_policy", Status: "failed", DeletedAt: "2026-12-29T10:00:00Z"}}, NextCursor: "run-7", SnapshotFingerprint: "epoch"}), nil
}

func TestDeletedRunEvidenceUsesSeparateBoundedHistory(t *testing.T) {
	cl := &deletedEvidenceClient{}
	withFakeClient(t, cl)
	var stdout, stderr bytes.Buffer
	schema := cliapp.ArgSchema{Flags: []cliapp.Flag{{Name: "scenario"}, {Name: "page-size"}, {Name: "statuses"}, {Name: "cursor"}, {Name: "snapshot-fingerprint"}}}
	for _, size := range []string{"0", "1001", "2"} {
		ctx, err := cliapp.NewTestRunContextFromArgs(schema, []string{"--scenario", "demo", "--page-size", size, "--statuses", "failed,unknown", "--cursor", "run-8", "--snapshot-fingerprint", "epoch"}, nil, &stdout, &stderr)
		if err != nil {
			t.Fatal(err)
		}
		got, err := listDeletedRunsCall(nil)(ctx)
		if size != "2" {
			if err == nil || cl.seen != nil {
				t.Fatalf("unbounded history requested %s", size)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if cl.seen.Target != "demo" || cl.seen.PageSize != 2 || strings.Join(cl.seen.Statuses, ",") != "failed,unknown" || cl.seen.Cursor != "run-8" || cl.seen.SnapshotFingerprint != "epoch" {
			t.Fatal(cl.seen)
		}
		report := listDeletedRunsReport(ctx, got)
		if len(report.Results) != 1 || !strings.Contains(report.Results[0], "retention_policy") || !strings.Contains(strings.Join(report.Summary, " "), "--cursor run-7 --snapshot-fingerprint epoch") {
			t.Fatal(report)
		}
	}
}
