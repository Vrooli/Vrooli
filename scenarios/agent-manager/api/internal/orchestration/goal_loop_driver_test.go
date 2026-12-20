package orchestration

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"

	"github.com/google/uuid"
)

// scriptedGoalHost is a goalLoopHost whose per-turn output and post-restart
// status are scripted, so the loop's control flow is testable without a runner.
type scriptedGoalHost struct {
	outputs      []string
	idle         bool
	pressure     bool
	statuses     []domain.RunStatus
	readErr      error
	restartErr   error
	reads        int
	settledReads int
	restarts     int
	messages     []string
	notes        []string
	verdicts     []recordedVerdict
}

// recordedVerdict is one turn-boundary verdict the scripted host captured.
type recordedVerdict struct {
	verdict  GoalVerdict
	reason   string
	turn     int
	terminal bool
	stop     string
}

func (h *scriptedGoalHost) compact(context.Context, uuid.UUID) string { return "completed" }
func (h *scriptedGoalHost) observe(ctx context.Context, id uuid.UUID) (goalObservation, error) {
	text, err := h.finalOutput(ctx, id)
	return goalObservation{text: text, activity: !h.idle, pressure: h.pressure, original: "a < b"}, err
}
func (h *scriptedGoalHost) finalOutput(context.Context, uuid.UUID) (string, error) {
	if h.readErr != nil {
		return "", h.readErr
	}
	if len(h.outputs) == 0 {
		return "", nil
	}
	i := h.reads
	h.reads++
	if i >= len(h.outputs) {
		i = len(h.outputs) - 1
	}
	return h.outputs[i], nil
}

func (h *scriptedGoalHost) restart(_ context.Context, _ uuid.UUID, message string, _ int) error {
	h.restarts++
	h.messages = append(h.messages, message)
	return h.restartErr
}

func (h *scriptedGoalHost) settled(_ context.Context, _ uuid.UUID, _ time.Duration) (domain.RunStatus, error) {
	if len(h.statuses) == 0 {
		return domain.RunStatusComplete, nil
	}
	i := h.settledReads
	h.settledReads++
	if i >= len(h.statuses) {
		i = len(h.statuses) - 1
	}
	return h.statuses[i], nil
}

func (h *scriptedGoalHost) note(_ context.Context, _ uuid.UUID, message string) {
	h.notes = append(h.notes, message)
}

func (h *scriptedGoalHost) recordVerdict(_ context.Context, _ uuid.UUID, p eventlog.GoalLoopVerdictPayload) {
	h.verdicts = append(h.verdicts, recordedVerdict{verdict: GoalVerdict(p.Verdict), reason: p.Reason, turn: p.Turn, terminal: p.Terminal, stop: p.StopReason})
}

func runScriptedLoop(t *testing.T, host *scriptedGoalHost, policy GoalLoopPolicy) goalLoopOutcome {
	t.Helper()
	out := runGoalLoop(context.Background(), host, uuid.New(), "finish the goal", policy, time.Minute)
	if len(host.verdicts) == 0 {
		t.Fatal("no terminal observation")
	}
	last := host.verdicts[len(host.verdicts)-1]
	if !last.terminal || last.stop != out.Reason || last.turn != out.Turns {
		t.Fatalf("terminal observation %+v differs from outcome %+v", last, out)
	}
	return out
}

func TestGoalLoopStopsWhenTheOutputReportsAchieved(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{"all done\nGOAL-STATUS: achieved"}}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	if got.Reason != "pending_verification" || got.Turns != 0 || host.restarts != 0 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopContinuesWithAnAmbitiousRestatementUntilAchieved(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{
		"partial\nGOAL-STATUS: continue - more to do",
		"all done\nGOAL-STATUS: achieved",
	}}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	if got.Reason != "pending_verification" || got.Turns != 1 || host.restarts != 1 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
	if len(host.messages) != 1 || !strings.Contains(host.messages[0], "ambitious") {
		t.Fatalf("restatement = %q", host.messages)
	}
}

func TestGoalLoopRecordsATurnBoundaryVerdictSignal(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{
		"partial\nGOAL-STATUS: continue - more to do",
		"all done\nGOAL-STATUS: achieved",
	}}
	runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	want := []recordedVerdict{
		{verdict: GoalContinue, reason: "more to do", turn: 0, terminal: false},
		{verdict: GoalPending, reason: "independent checks required", stop: "pending_verification", turn: 1, terminal: true},
	}
	if len(host.verdicts) != len(want) {
		t.Fatalf("verdicts = %+v, want %+v", host.verdicts, want)
	}
	for i := range want {
		if host.verdicts[i] != want[i] {
			t.Fatalf("verdict %d = %+v, want %+v", i, host.verdicts[i], want[i])
		}
	}
}

func TestGoalLoopStopsOnBlocked(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{"GOAL-STATUS: blocked - need the operator's key"}}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	if got.Reason != "goal_blocked" || host.restarts != 0 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopStopsAtTheTurnBudget(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{"GOAL-STATUS: continue"}}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 2, MaxUnknown: 2})
	if got.Reason != "budget" || got.Turns != 2 || host.restarts != 2 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopGivesOneGraceTurnOnAMissingMarkerThenStops(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{"no marker anywhere"}}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 10, MaxUnknown: 2})
	if got.Reason != "no_verdict" || host.restarts != 1 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopStopsWhenTheRunParks(t *testing.T) {
	host := &scriptedGoalHost{
		outputs:  []string{"GOAL-STATUS: continue"},
		statuses: []domain.RunStatus{domain.RunStatusParked},
	}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	if got.Reason != "parked" || host.restarts != 1 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopStopsWhenARestatementCannotBeAdmitted(t *testing.T) {
	host := &scriptedGoalHost{
		outputs:    []string{"GOAL-STATUS: continue"},
		restartErr: errors.New("cannot continue"),
	}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	if got.Reason != "continuation_failed" || host.restarts != 1 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopStopsWhenTheOutputCannotBeRead(t *testing.T) {
	host := &scriptedGoalHost{readErr: errors.New("event store down")}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 5, MaxUnknown: 2})
	if got.Reason != "unreadable_output" || host.restarts != 0 {
		t.Fatalf("outcome = %+v, restarts = %d", got, host.restarts)
	}
}

func TestGoalLoopAppliesOnlyToAnEnabledContractRun(t *testing.T) {
	withContract := &domain.Run{ResolvedConfig: &domain.RunConfig{Until: "tests pass"}}
	noContract := &domain.Run{ResolvedConfig: &domain.RunConfig{}}
	cases := []struct {
		name    string
		run     *domain.Run
		enabled bool
		want    bool
	}{
		{"enabled with contract", withContract, true, true},
		{"disabled", withContract, false, false},
		{"enabled without contract", noContract, true, false},
		{"nil run", nil, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := goalLoopApplies(tc.run, tc.enabled); got != tc.want {
				t.Fatalf("goalLoopApplies = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestGoalTurnWaitBoundUsesTheTurnTimeoutPlusMargin(t *testing.T) {
	run := &domain.Run{ResolvedConfig: &domain.RunConfig{Timeout: 30 * time.Minute}}
	bound := goalTurnWaitBound(config.DefaultLevers(), run)
	if bound != 32*time.Minute {
		t.Fatalf("bound = %v, want 32m", bound)
	}
}

func TestGoalLoopEscalatesTheRestatementAfterRepeatedContinuations(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{
		"GOAL-STATUS: continue - first",
		"GOAL-STATUS: continue - second",
		"GOAL-STATUS: continue - third",
		"GOAL-STATUS: continue - fourth",
		"all done\nGOAL-STATUS: achieved",
	}}
	runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 10, MaxUnknown: 2})
	// The first two continuations are the plain push; the third and later
	// escalate to the "do not shrink" push that rejects a no-change turn.
	if len(host.messages) != 4 {
		t.Fatalf("restatements = %d, want 4: %q", len(host.messages), host.messages)
	}
	for _, turn := range []int{0, 1} {
		if !strings.Contains(host.messages[turn], "ambitious") {
			t.Fatalf("restatement %d should be the plain push: %q", turn, host.messages[turn])
		}
	}
	for _, turn := range []int{2, 3} {
		if !strings.Contains(host.messages[turn], "most important thing") {
			t.Fatalf("restatement %d should be the escalated push: %q", turn, host.messages[turn])
		}
	}
}

func TestGoalLoopReasksForTheStatusLineWhenTheMarkerIsMissing(t *testing.T) {
	host := &scriptedGoalHost{outputs: []string{"I did some work but reported nothing"}}
	got := runScriptedLoop(t, host, GoalLoopPolicy{MaxTurns: 10, MaxUnknown: 2})
	if got.Reason != "no_verdict" || len(host.messages) != 1 {
		t.Fatalf("outcome = %+v, restatements = %q", got, host.messages)
	}
	if !strings.Contains(host.messages[0], "status line") {
		t.Fatalf("missing-marker turn should re-ask for the status line: %q", host.messages[0])
	}
}

func TestGoalLoopUnverifiedClaimHasOneRepair(t *testing.T) {
	h := &scriptedGoalHost{idle: true, pressure: true, outputs: []string{"GOAL-STATUS: achieved"}}
	got := runScriptedLoop(t, h, DefaultGoalLoopPolicy())
	if got.Verdict != GoalPending || h.restarts != 1 || !strings.Contains(h.messages[0], "reproducible evidence") || !strings.Contains(h.messages[0], "a &lt; b") {
		t.Fatalf("%+v %+v", got, h.messages)
	}
}

func TestGoalLoopFailedContinuationNeverReadsOldClaim(t *testing.T) {
	h := &scriptedGoalHost{outputs: []string{"GOAL-STATUS: continue", "GOAL-STATUS: achieved"}, statuses: []domain.RunStatus{domain.RunStatusFailed}}
	got := runScriptedLoop(t, h, DefaultGoalLoopPolicy())
	if got.Verdict != GoalUnknown || h.reads != 1 {
		t.Fatal(got)
	}
}

func TestGoalObservationUsesCurrentRequestAndInvocation(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, Model: "test"}}
	settings := config.GoalLoopLevers{ModelWindows: map[string]int64{"test": 10000}}
	events := []*domain.RunEvent{domain.NewMessageEvent(run.ID, "assistant", "GOAL-STATUS: achieved"), {EventType: domain.EventTypeGoalLoopVerdict}}
	metric := func(n int) *domain.RunEvent {
		return &domain.RunEvent{EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{PayloadKind: domain.PayloadKindUsage, InputTokens: n}}
	}
	obs := observeGoalEvents(run, events, settings)
	if obs.text != "" || obs.low || obs.pressure {
		t.Fatal(obs)
	}
	events = append(events, metric(100))
	obs = observeGoalEvents(run, events, settings)
	if !obs.low || obs.pressure {
		t.Fatal(obs)
	}
	events = append(events, metric(6500))
	obs = observeGoalEvents(run, events, settings)
	if !obs.pressure || obs.context != 6500 {
		t.Fatal(obs)
	}
	events = append(events, metric(2000))
	obs = observeGoalEvents(run, events, settings)
	if obs.pressure || obs.context != 2000 || obs.low {
		t.Fatal(obs)
	}
	obs = observeGoalEvents(run, events, config.GoalLoopLevers{})
	if obs.pressure || obs.low {
		t.Fatal(obs)
	}
}

func TestGoalLoopExcludesNativeAndStructuredResults(t *testing.T) {
	for _, run := range []*domain.Run{
		{ExecutionMode: domain.ExecutionModeInteractive, ResolvedConfig: &domain.RunConfig{Until: "done"}},
		{ResolvedConfig: &domain.RunConfig{Until: "done", ResultSpec: &domain.ResultSpec{Kind: domain.ResultSpecKindJSONSchema}}},
	} {
		if goalLoopApplies(run, true) || strings.Contains(initialPromptWithUntil(run, "start"), GoalStatusMarker) {
			t.Fatal("marker interfered with another completion protocol")
		}
	}
}

func TestResearchTurnDeadline(t *testing.T) {
	end := time.Now().Add(time.Minute)
	run := &domain.Run{ResolvedConfig: &domain.RunConfig{Admission: &domain.RunAdmission{ResearchDeadline: &end}}}
	ctx, cancel := turnContext(t.Context(), run, time.Hour)
	defer cancel()
	if got, ok := ctx.Deadline(); !ok || !got.Equal(end) {
		t.Fatalf("deadline %v, want %v", got, end)
	}
	short, stop := turnContext(t.Context(), run, time.Second)
	defer stop()
	if got, ok := short.Deadline(); !ok || !got.Before(end) {
		t.Fatal("overrode shorter turn timeout")
	}
	end = time.Now().Add(-time.Second)
	expired, finish := turnContext(t.Context(), run, time.Hour)
	defer finish()
	if !errors.Is(expired.Err(), context.DeadlineExceeded) {
		t.Fatal("expired commission gained a new turn")
	}
	host := &scriptedGoalHost{outputs: []string{"GOAL-STATUS: continue"}, restartErr: errAllowanceExpired}
	if got := runScriptedLoop(t, host, DefaultGoalLoopPolicy()); got.Reason != "allowance_expired" || host.settledReads != 0 {
		t.Fatalf("unexpected outcome %+v", got)
	}
}
