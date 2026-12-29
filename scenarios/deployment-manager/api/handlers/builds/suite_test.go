package builds

import (
	"context"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/google/uuid"
	common "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	runs "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs"
	rpc "github.com/vrooli/vrooli/packages/proto/gen/go/test-genie/v1/runs/runs_v1connect"
)

type suiteOwner struct {
	rpc.UnimplementedRunsServiceHandler
	t            *testing.T
	starts       atomic.Int32
	waits        atomic.Int32
	checkReceipt func()
}

func (o *suiteOwner) StartRun(_ context.Context, r *connect.Request[runs.StartRunRequest]) (*connect.Response[runs.StartRunResponse], error) {
	o.starts.Add(1)
	if r.Msg.Target != "demo" || r.Msg.Preset != "comprehensive" || !slices.Equal(r.Msg.Skip, []string{"docs"}) || r.Msg.FailFast {
		o.t.Error("incorrect suite request", r.Msg)
	}
	return connect.NewResponse(&runs.StartRunResponse{Target: "demo", RunId: "suite", Coalesced: true}), nil
}

func (o *suiteOwner) FollowRun(_ context.Context, r *connect.Request[runs.FollowRunRequest], stream *connect.ServerStream[runs.RunEvent]) error {
	if r.Msg.Target != "demo" || r.Msg.RunId != "suite" {
		o.t.Error("wrong subscription", r.Msg)
	}
	if r.Msg.AfterSequence == 0 {
		o.checkReceipt()
		// Close without a terminal event, simulating a lost follower.
		return stream.Send(&runs.RunEvent{Event: "phase_started", Phase: "unit", PhaseIndex: 1, PhaseTotal: 2, Sequence: 1})
	}
	if r.Msg.AfterSequence != 1 {
		o.t.Error("wrong replay cursor", r.Msg)
	}
	return stream.Send(&runs.RunEvent{Event: "phase_completed", Phase: "unit", Status: "passed", Sequence: 2})
}

func (o *suiteOwner) WaitRun(_ context.Context, r *connect.Request[runs.WaitRunRequest]) (*connect.Response[runs.WaitRunResponse], error) {
	if r.Msg.Target != "demo" || r.Msg.RunId != "suite" || r.Msg.TimeoutSeconds <= 0 {
		o.t.Error("wrong wait", r.Msg)
	}
	if o.waits.Add(1) == 1 {
		return connect.NewResponse(&runs.WaitRunResponse{TimedOut: true, Status: &runs.RunLiveStatus{RunId: "suite", Target: "demo", PhaseIndex: 1, PhaseTotal: 2, Standing: &common.OperationStanding{Lifecycle: "executing", Directive: "wait", ActivePhase: "unit"}}}), nil
	}
	return connect.NewResponse(&runs.WaitRunResponse{Status: &runs.RunLiveStatus{RunId: "suite", Target: "demo", Standing: &common.OperationStanding{Lifecycle: "terminal", TerminalOutcome: "failed"}}, TerminalRun: &runs.RunInfo{RunId: "suite", Target: "demo", Status: "failed", Phases: []*runs.PhaseInfo{{Name: "unit", Status: "passed"}, {Name: "integration", Status: "failed"}}}}), nil
}

func (o *suiteOwner) connection() suiteConnection {
	_, handler := rpc.NewRunsServiceHandler(o)
	server := httptest.NewServer(handler)
	o.t.Cleanup(server.Close)
	return func(context.Context) (rpc.RunsServiceClient, error) {
		return rpc.NewRunsServiceClient(server.Client(), server.URL), nil
	}
}

func TestSuiteFollowsReceiptAcrossInterruptedStream(t *testing.T) {
	owner := suiteOwner{t: t}
	var saved atomic.Bool
	owner.checkReceipt = func() { assertSuiteCheckpoint(t, saved.Load()) }
	var history []BuildTrack
	s := suite{target: "demo", connectTo: owner.connection(), report: func(track BuildTrack) {
		saved.Store(track.JobID == "suite")
		history = append(history, track)
	}}
	if err := s.start(t.Context(), []string{"docs"}); err != nil {
		t.Fatal(err)
	}
	if err := s.wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if owner.starts.Load() != 1 || owner.waits.Load() != 2 || s.track.State != "failed" {
		t.Fatal(s.track)
	}
	assertFirstPhase(t, history)
	if !slices.Equal(s.track.Steps, []Step{{"docs", "skipped"}, {"unit", "completed"}, {"integration", "failed"}}) {
		t.Fatal(s.track.Steps)
	}
}

func TestSuiteReattachesOnBuildRecovery(t *testing.T) {
	owner := suiteOwner{t: t}
	connectTo := owner.connection()
	run := Build{ID: uuid.NewString(), Scenario: "demo", StartedAt: time.Now(), Tracks: []BuildTrack{{ID: "test-genie", State: "running", JobID: "suite", Steps: []Step{{"docs", "skipped"}}}}}
	var h *Handler
	h = NewIsolatedHandler(t.TempDir(), func(ctx context.Context, b Build, _ BuildTrack, report func(BuildTrack)) {
		h.trackSuite(ctx, b, report, connectTo)
	})
	owner.checkReceipt = func() {
		saved, err := h.Get(run.ID)
		if err != nil || saved.Tracks[0].JobID != "suite" {
			t.Error("missing receipt before recovery")
		}
	}
	if err := h.save(run); err != nil {
		t.Fatal(err)
	}
	h.recoverRuns()
	got := finish(t, h, run.ID).Tracks[0]
	if owner.starts.Load() != 0 || got.JobID != "suite" || got.State != "failed" || got.PhaseTotal != 2 || got.Steps[0].State != "skipped" {
		t.Fatal(got)
	}
}

func TestSuiteCancellationDetachesAndKeepsID(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	var got BuildTrack
	run := Build{Scenario: "demo", Tracks: []BuildTrack{{ID: "test-genie", JobID: "suite", Steps: []Step{{"unit", "running"}}}}}
	h := Handler{}
	h.trackSuite(ctx, run, func(track BuildTrack) { got = track }, nil)
	if got.State != "unknown" || got.JobID != "suite" || got.Steps[0].State != "unknown" || !strings.Contains(got.Message, "may continue") {
		t.Fatal(got)
	}
}

func TestSuiteRequiresDurableEvidence(t *testing.T) {
	response := &runs.WaitRunResponse{Status: &runs.RunLiveStatus{Standing: &common.OperationStanding{Lifecycle: "terminal", TerminalOutcome: "passed"}}, TerminalRun: &runs.RunInfo{RunId: "suite", Target: "demo", Status: "passed"}}
	s := suite{target: "demo", track: BuildTrack{JobID: "suite"}}
	if s.finish(response) == nil {
		t.Fatal("accepted zero phases")
	}
	response.TerminalRun.Phases = []*runs.PhaseInfo{{Name: "unit", Status: "passed"}}
	response.DegradedReasons = []string{"invalid snapshot"}
	if s.finish(response) == nil {
		t.Fatal("accepted degraded results")
	}
	response.DegradedReasons = nil
	if err := s.finish(response); err != nil || s.track.State != "completed" {
		t.Fatal(err, s.track)
	}
}

func assertSuiteCheckpoint(t *testing.T, saved bool) {
	t.Helper()
	if !saved {
		t.Error("attached before checkpointing ID")
	}
}

func assertFirstPhase(t *testing.T, history []BuildTrack) {
	t.Helper()
	if len(history) < 2 || len(history[1].Steps) < 2 || history[1].PhaseIndex != 1 || history[1].PhaseTotal != 2 || history[1].Steps[1].State != "running" {
		t.Fatal(history)
	}
}

func TestTerminalStandingRejectsMissingPhases(t *testing.T) {
	s := suite{track: BuildTrack{JobID: "suite", PhaseTotal: 2, Steps: []Step{{"unit", "completed"}, {"integration", "completed"}}}, target: "demo"}
	response := &runs.WaitRunResponse{Status: &runs.RunLiveStatus{Standing: &common.OperationStanding{Lifecycle: "terminal", TerminalOutcome: "passed"}}, TerminalRun: &runs.RunInfo{RunId: "suite", Target: "demo", Status: "passed", Phases: []*runs.PhaseInfo{{Name: "unit", Status: "passed"}}}}
	if s.finish(response) == nil || s.track.Steps[1].State != "unknown" {
		t.Fatal("accepted a phase without a durable result", s.track)
	}
}

func TestSuiteFindingsSurviveCheckpointWithoutDiagnostics(t *testing.T) {
	s := suite{track: BuildTrack{JobID: "suite"}, target: "demo"}
	phase := &runs.PhaseInfo{Name: "unit", Status: "failed", FindingsSummary: &runs.PhaseFindingsSummary{Errors: 3, Blockers: 1, Warnings: 23}, PhasePresentation: &common.PhasePresentation{
		NextAction: "private diagnostic",
		Capabilities: []*common.PhaseCapabilityPresentation{
			{CurrentSummary: "private diagnostic", BlockingFindingCodes: []string{"TEST_FAILURE", "TEST_FAILURE", "../private", "private diagnostic", strings.Repeat("a", 65), "bad\ncode"}},
			{BlockingFindingCodes: []string{"unit.compile-error", "TEST_FAILURE", "bad..path"}},
		},
	}}
	response := &runs.WaitRunResponse{Status: &runs.RunLiveStatus{Standing: &common.OperationStanding{Lifecycle: "terminal", TerminalOutcome: "failed"}}, TerminalRun: &runs.RunInfo{RunId: "suite", Target: "demo", Status: "failed", Phases: []*runs.PhaseInfo{phase, {Name: "lint", Status: "passed"}}}}
	if err := s.finish(response); err != nil {
		t.Fatal(err)
	}
	h := Handler{dir: t.TempDir()}
	run := Build{ID: uuid.NewString(), Tracks: []BuildTrack{s.track}}
	if err := h.save(run); err != nil {
		t.Fatal(err)
	}
	saved, err := h.Get(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	entries := saved.Tracks[0].Findings
	unit := entries["unit"]
	if len(entries) != 1 || unit.Errors != 3 || unit.Blockers != 1 || !slices.Equal(unit.Codes, []string{"TEST_FAILURE", "unit.compile-error"}) {
		t.Fatal(entries)
	}
}

func TestSuiteFindingCodesBounded(t *testing.T) {
	capability := &common.PhaseCapabilityPresentation{}
	for i := 0; i < 25; i++ {
		capability.BlockingFindingCodes = append(capability.BlockingFindingCodes, string(rune('A'+i)))
	}
	phase := &runs.PhaseInfo{PhasePresentation: &common.PhasePresentation{Capabilities: []*common.PhaseCapabilityPresentation{capability}}}
	if len(blockingCodes(phase)) != 12 {
		t.Fatal("blocking codes must stay bounded")
	}
}

func TestProviderOutageRemainsDistinctFromTestFailure(t *testing.T) {
	s := suite{}
	err := s.results(&runs.RunInfo{Phases: []*runs.PhaseInfo{
		{Name: "quality", Status: "provider_unavailable"},
		{Name: "unit", Status: "failed"},
		{Name: "performance", Status: "not_evaluated"},
	}})
	want := []Step{{"quality", "unavailable"}, {"unit", "failed"}, {"performance", "unknown"}}
	if err != nil || !slices.Equal(s.track.Steps, want) {
		t.Fatalf("phase results: %+v, %v", s.track.Steps, err)
	}
}
