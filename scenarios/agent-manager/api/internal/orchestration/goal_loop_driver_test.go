package orchestration

import (
	"context"
	"errors"
	"os"
	"path/filepath"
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
	requestedCompact bool
	outputs          []string
	idle             bool
	pressure         bool
	statuses         []domain.RunStatus
	readErr          error
	verdictErr       error
	restartErr       error
	reads            int
	settledReads     int
	restarts         int
	messages         []string
	notes            []string
	verdicts         []recordedVerdict
}

// recordedVerdict is one turn-boundary verdict the scripted host captured.
type recordedVerdict struct {
	repeated bool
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

func (h *scriptedGoalHost) restart(_ context.Context, _ uuid.UUID, message string, _ int, compact bool) error {
	h.restarts++
	h.requestedCompact = compact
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

func (h *scriptedGoalHost) recordVerdict(_ context.Context, _ uuid.UUID, p eventlog.GoalLoopVerdictPayload) error {
	if h.verdictErr != nil {
		return h.verdictErr
	}
	h.verdicts = append(h.verdicts, recordedVerdict{repeated: p.RepeatedStep, verdict: GoalVerdict(p.Verdict), reason: p.Reason, turn: p.Turn, terminal: p.Terminal, stop: p.StopReason})
	return nil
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

func TestGoalLoopRepeatedNextStep(t *testing.T) {
	h := &scriptedGoalHost{outputs: []string{
		"First attempt\nGOAL-STATUS: continue - check pipeline",
		"Second attempt\nGOAL-STATUS: in-progress - Check   pipeline",
		"Third attempt\nGOAL-STATUS: continue - fix reporter",
		"No marker",
		"Fourth attempt\nGOAL-STATUS: continue - fix reporter",
		"GOAL-STATUS: achieved",
	}}
	runScriptedLoop(t, h, GoalLoopPolicy{MaxTurns: 10, MaxUnknown: 2})
	if len(h.messages) != 5 {
		t.Fatalf("unexpected turns %q", h.messages)
	}
	for i, m := range h.messages {
		if h.verdicts[i].repeated != (i == 1) {
			t.Errorf("wrong signal on turn %d", i)
		}
		if strings.Contains(m, "Compare the last two attempts") != (i == 1) {
			t.Errorf("turn %d: %s", i, m)
		}
	}
}

func TestGoalLoopRequiresDurableVerdictBeforeRestart(t *testing.T) {
	h := &scriptedGoalHost{outputs: []string{"GOAL-STATUS: continue - verify"}, verdictErr: errors.New("store offline")}
	got := runGoalLoop(t.Context(), h, uuid.New(), "verify", DefaultGoalLoopPolicy(), time.Minute)
	if got.Reason != "verdict_unavailable" || h.restarts != 0 || len(h.verdicts) != 0 {
		t.Fatalf("continued without budget evidence: %+v", got)
	}
}

type resumedReportHost struct {
	*scriptedGoalHost
	progress *managedGoalProgress
}

func (h resumedReportHost) observe(ctx context.Context, id uuid.UUID) (goalObservation, error) {
	obs, err := h.scriptedGoalHost.observe(ctx, id)
	obs.managed = h.progress
	return obs, err
}

func TestManagedGoalRepeatedReportAcrossInvocations(t *testing.T) {
	id := uuid.New()
	prior := "Still checking the queue\nGOAL-STATUS: continue"
	decision, err := eventlog.BuildEvent(id, eventlog.GoalLoopVerdictPayload{
		Verdict: "continue", SettledLifecycle: 2, Turn: 0,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		current  string
		repeated bool
	}{
		{"Still checking   the queue\nGOAL-STATUS: continue", true},
		{"Worker finished, checking results\nGOAL-STATUS: continue", false},
	} {
		history, err := managedGoalHistory([]*domain.RunEvent{
			domain.NewMessageEvent(id, "assistant", prior), decision,
			domain.NewMessageEvent(id, "assistant", tc.current),
		}, 4)
		if err != nil {
			t.Fatal(err)
		}
		host := resumedReportHost{&scriptedGoalHost{outputs: []string{tc.current}}, history}
		runGoalLoop(t.Context(), host, id, "finish the goal", DefaultGoalLoopPolicy(), time.Minute)
		if len(host.verdicts) != 1 || host.verdicts[0].repeated != tc.repeated ||
			len(host.messages) != 1 || strings.Contains(host.messages[0], "Compare the last two attempts") != tc.repeated {
			t.Fatalf("report %q, verdicts %+v", tc.current, host.verdicts)
		}
	}
}

func TestGoalObservationSeparatesGeneratedOutputFromReusedContext(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, Model: "wide"}}
	settings := config.GoalLoopLevers{ModelWindows: map[string]int64{"wide": 20000, "small": 3000}}
	usage := func(d domain.UsageEventData) *domain.RunEvent {
		d.PayloadKind = domain.PayloadKindUsage
		return &domain.RunEvent{EventType: domain.EventTypeMetric, Data: &d}
	}
	events := []*domain.RunEvent{usage(domain.UsageEventData{Model: "wide", InputTokens: 500, CacheReadTokens: 4500, OutputTokens: 9})}
	obs := observeGoalEvents(run, events, settings)
	if !obs.low || obs.pressure || obs.tokens != 5009 || obs.context != 5009 {
		t.Fatalf("short reply hidden by reused prompt: %+v", obs)
	}
	events = append(events, usage(domain.UsageEventData{Model: "wide", InputTokens: 7000, OutputTokens: 1}))
	if obs = observeGoalEvents(run, events, settings); !obs.low || !obs.pressure || !obs.compactOnResume || obs.tokens != 12010 {
		t.Fatalf("short output and high pressure can coexist: %+v", obs)
	}
	events = append(events, usage(domain.UsageEventData{Model: "small", OutputTokens: 590}))
	if obs = observeGoalEvents(run, events, settings); obs.low || obs.pressure || obs.context != 0 || obs.window != 3000 {
		t.Fatalf("applied old context to a new model or lost output across requests: %+v", obs)
	}
}

func TestGoalObservationUsesProviderOutputCapacityOnlyForLowUsage(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	cache := filepath.Join(dir, "opencode")
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cache, "models.json"), []byte(`{"fixture":{"models":{"bounded":{"limit":{"context":100000,"output":1000}}}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, Model: "fixture/bounded"}}
	for _, tc := range []struct {
		output int
		low    bool
	}{{199, true}, {200, false}, {1000, false}} {
		events := []*domain.RunEvent{{EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{
			PayloadKind: domain.PayloadKindUsage, InputTokens: 5000, OutputTokens: tc.output,
		}}}
		obs := observeGoalEvents(run, events, config.GoalLoopLevers{})
		if obs.low != tc.low || obs.pressure || obs.window != 100000 {
			t.Fatalf("output %d: %+v", tc.output, obs)
		}
	}
}

type guidanceReplayHost struct {
	*scriptedGoalHost
	observation goalObservation
	recorded    []eventlog.GoalLoopVerdictPayload
	compactions int
}

func (h *guidanceReplayHost) observe(context.Context, uuid.UUID) (goalObservation, error) {
	return h.observation, nil
}
func (h *guidanceReplayHost) recordVerdict(_ context.Context, _ uuid.UUID, p eventlog.GoalLoopVerdictPayload) error {
	h.recorded = append(h.recorded, p)
	return nil
}
func (h *guidanceReplayHost) compact(context.Context, uuid.UUID) string {
	h.compactions++
	return "unavailable"
}

func TestManagedGoalGuidanceSurvivesSettingsChangeBeforeDispatch(t *testing.T) {
	run := &domain.Run{ID: uuid.New(), ResolvedConfig: &domain.RunConfig{RunnerType: domain.RunnerTypeOpenCode, Model: "probe"}}
	events := []*domain.RunEvent{
		domain.NewMessageEvent(run.ID, "assistant", "GOAL-STATUS: continue - finish checks"),
		{EventType: domain.EventTypeMetric, Data: &domain.UsageEventData{PayloadKind: domain.PayloadKindUsage, InputTokens: 6000, OutputTokens: 1000}},
	}
	for _, onResume := range []bool{true, false} {
		for _, initiallyLow := range []bool{true, false} {
			observe := func(low bool) goalObservation {
				settings := config.GoalLoopLevers{ModelWindows: map[string]int64{"probe": 10000}, LowUsagePercent: 15, CompactPercent: 65}
				if !low {
					settings.LowUsagePercent, settings.CompactPercent = 5, 80
				}
				obs := observeGoalEvents(run, events, settings)
				obs.compactOnResume = onResume
				obs.managed, obs.settledLifecycle = &managedGoalProgress{}, 2
				return obs
			}
			first := &guidanceReplayHost{scriptedGoalHost: &scriptedGoalHost{}, observation: observe(initiallyLow)}
			runGoalLoop(t.Context(), first, run.ID, "finish", DefaultGoalLoopPolicy(), time.Minute)
			if len(first.recorded) != 1 || len(first.messages) != 1 || first.requestedCompact != (onResume && initiallyLow) || (first.compactions == 1) != (!onResume && initiallyLow) {
				t.Fatalf("initial decision: %+v", first)
			}
			e, err := eventlog.BuildEvent(run.ID, first.recorded[0])
			if err != nil {
				t.Fatal(err)
			}
			progress, err := managedGoalHistory(append(events, e), 2)
			if err != nil {
				t.Fatal(err)
			}
			replay := &guidanceReplayHost{scriptedGoalHost: &scriptedGoalHost{}, observation: observe(!initiallyLow)}
			replay.observation.managed, replay.observation.saved = progress, progress.saved
			runGoalLoop(t.Context(), replay, run.ID, "finish", DefaultGoalLoopPolicy(), time.Minute)
			if len(replay.recorded) != 0 || replay.requestedCompact != first.requestedCompact || replay.compactions != 0 || len(replay.messages) != 1 || replay.messages[0] != first.messages[0] {
				t.Fatalf("replay changed saved guidance (original pressure %t)", initiallyLow)
			}
		}
	}
}

func TestGoalLoopRequiresActualBlockerBeforeStopping(t *testing.T) {
	h := &scriptedGoalHost{outputs: []string{
		"GOAL-STATUS: blocked - <the one decision you need>",
		"GOAL-STATUS: blocked - operator must approve publication",
	}}
	got := runScriptedLoop(t, h, DefaultGoalLoopPolicy())
	if got.Reason != "goal_blocked" || h.restarts != 1 || h.verdicts[0].verdict != GoalUnknown ||
		!strings.Contains(h.messages[0], "independent work") || !strings.Contains(h.messages[0], "approval") {
		t.Fatalf("expected one clarification before honoring an external decision: %+v", h.verdicts)
	}
}

func TestGoalLoopIdleRetryAfterRecovery(t *testing.T) {
	id := uuid.New()
	const report = "Waiting\nGOAL-STATUS: continue - check pipeline"
	var events []*domain.RunEvent
	for i := 0; i < 2; i++ {
		e, err := eventlog.BuildEvent(id, eventlog.GoalLoopVerdictPayload{Turn: i, SettledLifecycle: int64(i + 1), Verdict: "continue", Reason: "check pipeline", RepeatedStep: i == 1})
		if err != nil {
			t.Fatal(err)
		}
		events = append(events, domain.NewMessageEvent(id, "assistant", report), e)
	}
	history, err := managedGoalHistory(events, 3)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text       string
		idle, stop bool
	}{
		{report, true, true}, {report, false, false}, {"Stage 2 passed\nGOAL-STATUS: continue - check pipeline", true, false},
	} {
		h := resumedReportHost{&scriptedGoalHost{idle: tc.idle, outputs: []string{tc.text}}, history}
		got := runGoalLoop(t.Context(), h, id, "finish", DefaultGoalLoopPolicy(), time.Minute)
		if (got.Reason == "no_progress") != tc.stop || (h.restarts == 0) != tc.stop {
			t.Fatalf("%+v: %+v", tc, got)
		}
	}
	h := &scriptedGoalHost{idle: true, outputs: []string{report}}
	if got := runScriptedLoop(t, h, DefaultGoalLoopPolicy()); got.Reason != "no_progress" || h.restarts != 2 || !strings.Contains(h.messages[1], "change approach") {
		t.Fatal(got)
	}
}

func TestGoalGuidanceDistinguishesShortWorkFromVerification(t *testing.T) {
	for _, tc := range []struct {
		activity, repair bool
		want             string
	}{
		{false, false, "under-delivery"}, {true, false, "which acceptance check advanced"}, {false, true, "reproducible evidence"},
	} {
		message := settledGoalPrompt("ship", 1, GoalContinue, true, tc.activity, tc.repair, false)
		if !strings.Contains(message, tc.want) || !strings.Contains(message, "ship") || tc.repair && strings.Contains(message, "make a real, verified change") {
			t.Fatal(message)
		}
	}
}

func TestAttachedGoalUsesEngineGuidance(t *testing.T) {
	o := AttachedGoalObservation{Objective: "ship", Output: "work\nGOAL-STATUS: continue - check", ContextLimit: 1000, OutputTokens: 10, ContextTokens: 600, Tools: 1}
	d := decideAttachedGoal(o, config.GoalLoopLevers{})
	if !d.Compact || !strings.Contains(d.Prompt, "which acceptance check advanced") || !strings.Contains(d.Prompt, "assistant handoff") {
		t.Fatal(d)
	}
	o.Turn, o.Tools, o.PreviousOutput = 1, 0, o.Output
	d = decideAttachedGoal(o, config.GoalLoopLevers{})
	if !d.IdleRetry || !strings.Contains(d.Prompt, "change approach") {
		t.Fatal(d)
	}
	o.Turn, o.IdleRetry = 2, d.IdleRetry
	if d = decideAttachedGoal(o, config.GoalLoopLevers{}); d.Reason != "no_progress" || d.Compact {
		t.Fatal(d)
	}
	o.Repaired, o.Output = true, "GOAL-STATUS: achieved"
	if d = decideAttachedGoal(o, config.GoalLoopLevers{}); d.Reason != "pending_verification" {
		t.Fatal(d)
	}
}

func TestManagedGoalCompactionThresholdAtFollowup(t *testing.T) {
	for _, tc := range []struct {
		used, window int64
		threshold    int
		compact      bool
	}{
		{349, 1000, 0, false}, {350, 1000, 0, true}, {350, 1000, 60, false},
		{604366, 1048576, 0, true}, {1036291, 1048576, 0, true}, {5000, 0, 0, false},
	} {
		settings := config.GoalLoopLevers{CompactPercent: tc.threshold}
		o := AttachedGoalObservation{Objective: "original contract", Output: "work\nGOAL-STATUS: continue - verify", Tools: 1, ContextTokens: tc.used, ContextLimit: tc.window}
		d := decideAttachedGoal(o, settings)
		if d.Compact != tc.compact || (tc.compact || tc.window == 0) && !strings.Contains(d.Prompt, o.Objective) {
			t.Errorf("%+v: %+v", tc, d)
		}
		o.Output = "GOAL-STATUS: achieved"
		if d = decideAttachedGoal(o, settings); d.Compact || d.Action != "stop" {
			t.Errorf("compacted on stop: %+v", d)
		}
	}
}

func TestAttachedGoalRestoresSteeringOnceAfterCompaction(t *testing.T) {
	obs := AttachedGoalObservation{Objective: strings.Repeat("destination ", 3700), Steering: "focus <audio>", Output: "ran smoke\nGOAL-STATUS: continue - test", Tools: 1, ContextTokens: 349, ContextLimit: 1000}
	settings := config.GoalLoopLevers{}
	next := decideAttachedGoal(obs, settings)
	if next.Compact || len(next.Prompt) > 2500 || !strings.Contains(next.Prompt, GoalMarkerInstruction) {
		t.Fatal("ordinary continuation replayed the full objective or lost the marker")
	}
	obs.ContextTokens = 350
	for _, manual := range []bool{false, true} {
		obs.Initial = manual
		d := decideAttachedGoal(obs, settings)
		if !d.Compact || strings.Count(d.Prompt, strings.TrimSpace(obs.Objective)) != 1 || !strings.Contains(d.Prompt, "focus &lt;audio&gt;") || !strings.Contains(d.Prompt, "ran smoke") || !strings.Contains(d.Reason, "35%") {
			t.Fatalf("missing context: %v %s length %d", d.Compact, d.Reason, len(d.Prompt))
		}
	}
}

func TestUnchangedGoalReadsRequireThreeMatchingObservations(t *testing.T) {
	id := uuid.New()
	const text = "Waiting for proof\nGOAL-STATUS: continue"
	turn := func(callID, path, output, report string) []*domain.RunEvent {
		return []*domain.RunEvent{
			domain.NewToolCallEvent(id, "read", callID, map[string]any{"path": path}),
			domain.NewToolResultEvent(id, "read", callID, output, nil),
			domain.NewMessageEvent(id, "assistant", report),
		}
	}
	var prefix []*domain.RunEvent
	for i, key := range []string{"first", "second"} {
		prefix = append(prefix, turn(key, "receipt.json", "pending", text)...)
		verdict, err := eventlog.BuildEvent(id, eventlog.GoalLoopVerdictPayload{Turn: i, Verdict: "continue", RepeatedStep: i > 0, ToolSuccess: true})
		if err != nil {
			t.Fatal(err)
		}
		prefix = append(prefix, verdict)
	}
	same := turn("third", "receipt.json", "pending", text)
	if !unchangedGoalReads(append(prefix, same...), text) {
		t.Fatal("different call IDs hid an identical read")
	}
	for name, last := range map[string][]*domain.RunEvent{
		"new evidence":     turn("third", "receipt.json", "accepted", text),
		"new target":       turn("third", "other.json", "pending", text),
		"updated report":   turn("third", "receipt.json", "pending", "revised"),
		"intervention":     append([]*domain.RunEvent{domain.NewMessageEvent(id, "user", "check again")}, same...),
		"additional work":  append([]*domain.RunEvent{domain.NewToolCallEvent(id, "write", "write", nil)}, same...),
		"unmatched result": same[1:],
		"missing event":    append([]*domain.RunEvent{nil}, same...),
	} {
		if unchangedGoalReads(append(prefix, last...), text) {
			t.Errorf("%s counted as stuck", name)
		}
	}
}
