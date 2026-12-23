// Builds goal progress observations from retained run events.
package orchestration

import (
	"context"
	"fmt"
	"html"
	"reflect"
	"strings"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/adapters/runner"
	"agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/runsignal"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/agentcatalog/harness"
)

// Managed turns hand ownership to the admitted invocation. Reconstruct its
// continuation budget from the same verdicts after a park or a process restart.
type managedGoalProgress struct {
	turns, unknown               int
	repaired, idleRetry          bool
	previousStep, previousReport string
	saved                        *eventlog.GoalLoopVerdictPayload
	reportEnd                    int
	repeatedRetry                bool
}

func managedGoalHistory(events []*domain.RunEvent, version int64) (*managedGoalProgress, error) {
	state := &managedGoalProgress{reportEnd: len(events)}
	var previous []*domain.RunEvent
	start := 0
	for i, e := range events {
		if e == nil {
			continue
		}
		if runsignal.BeginsRunInvocation(e) {
			start = i + 1
		}
		if e.EventType != domain.EventTypeGoalLoopVerdict {
			continue
		}
		data, ok := e.Data.(*domain.TypedEventData)
		if !ok || data == nil {
			return nil, fmt.Errorf("missing goal verdict data")
		}
		payload, err := eventlog.Decode(e.EventType, e.SchemaVersion, data.Body)
		if err != nil {
			return nil, err
		}
		v, ok := payload.(*eventlog.GoalLoopVerdictPayload)
		if !ok || v == nil || v.SettledLifecycle > version {
			return nil, fmt.Errorf("invalid goal decision generation")
		}
		// Rebuild the inputs as they stood when this invocation was judged.
		// A dispatch refusal can supersede its earlier continue decision.
		if version > 0 && v.SettledLifecycle == version {
			if state.saved == nil {
				if v.Turn != state.turns {
					return nil, fmt.Errorf("discontinuous saved goal decision")
				}
				state.reportEnd = i
			} else if state.saved.Terminal || !v.Terminal || (v.Turn != state.turns && v.Turn != state.turns+1) {
				return nil, fmt.Errorf("conflicting goal decisions")
			}
			state.saved = v
			continue
		}
		if state.saved != nil || v.Turn != state.turns || v.Terminal {
			return nil, fmt.Errorf("goal history is discontinuous or already terminal")
		}
		state.turns++
		state.idleRetry = v.RepeatedStep && !v.ToolSuccess
		state.repeatedRetry = v.RepeatedStep && v.ToolSuccess
		state.previousStep = ""
		previous = nil
		switch GoalVerdict(v.Verdict) {
		case GoalUnknown:
			state.unknown++
		case GoalContinue:
			state.unknown = 0
			if v.ClaimRepair {
				state.repaired = true
			} else {
				state.previousStep = v.Reason
				if v.Reason == "" || state.idleRetry {
					previous = events[start:i]
				}
			}
		default:
			return nil, fmt.Errorf("unexpected nonterminal goal verdict")
		}
		start = i + 1
	}
	// Bare markers and idle retries require comparing actual reports. Recover only
	// the last eligible report, without persisting a second copy of it.
	if len(previous) != 0 {
		state.previousReport = oneLine(goalReport(previous))
	}
	return state, nil
}

type goalObservation struct {
	compactionFailed                bool
	lowPercent, compactPercent      int
	settledLifecycle                int64
	saved                           *eventlog.GoalLoopVerdictPayload
	disabled, compactOnResume       bool
	managed                         *managedGoalProgress
	text, original, steering        string
	tokens, output, context, window int64
	outputLimit                     int64
	activity, low, pressure         bool
	unchangedRead                   bool
}

func (g goalObservation) anchor() string {
	return fmt.Sprintf("Re-read the charter and reconcile this history with current evidence. Treat the assistant handoff as unverified.\n<conversation><message role=\"user\">%s</message><message role=\"user\">%s</message><message role=\"assistant\">%s</message></conversation>\n", html.EscapeString(g.original), html.EscapeString(g.steering), html.EscapeString(g.text))
}

func (h orchestratorGoalLoopHost) observe(ctx context.Context, id uuid.UUID) (goalObservation, error) {
	run, err := h.o.runs.Get(ctx, id)
	if err != nil {
		return goalObservation{}, err
	}
	compactionFailed := run != nil && run.Status == domain.RunStatusFailed && strings.HasPrefix(run.ErrorMsg, runner.ErrGoalCompaction.Error()+":")
	if run == nil || (!compactionFailed && run.Status != domain.RunStatusComplete) || run.ResolvedConfig == nil || h.o.events == nil {
		return goalObservation{}, fmt.Errorf("no successful settled invocation")
	}
	if v := h.recoveredLifecycle; v != nil && run.LifecycleVersion != *v {
		return goalObservation{}, fmt.Errorf("recovered invocation superseded")
	}
	events, err := h.o.events.Get(ctx, id, event.GetOptions{AfterSequence: -1})
	if err != nil {
		return goalObservation{}, err
	}
	var progress *managedGoalProgress
	if managedEngineGoal(run) {
		progress, err = managedGoalHistory(events, run.LifecycleVersion)
		if err != nil {
			return goalObservation{}, err
		}
		events = events[:progress.reportEnd]
	}
	levers := h.o.runLevers()
	obs := observeGoalEvents(run, events, levers.GoalLoop)
	if progress != nil && progress.repeatedRetry && obs.activity && progress.saved == nil {
		obs.unchangedRead = unchangedGoalReads(events, obs.text)
	}
	obs.compactionFailed = compactionFailed
	obs.disabled = !GoalLoopEnabled(levers)
	if progress != nil {
		obs.managed, obs.settledLifecycle, obs.saved = progress, run.LifecycleVersion, progress.saved
	}
	obs.original = h.prompt
	return obs, nil
}

func goalReport(events []*domain.RunEvent) string {
	result := domain.ResolveRunResult(latestTurnResultEvents(events), true, 0, "completed")
	if result == nil {
		return ""
	}
	return result.FinalOutput
}

func observeGoalEvents(run *domain.Run, events []*domain.RunEvent, settings config.GoalLoopLevers) goalObservation {
	cfg := run.ResolvedConfig
	model := run.ActualModel
	if model == "" {
		model = cfg.Model
	}
	g := goalObservation{compactOnResume: cfg.RunnerType == domain.RunnerTypeOpenCode}
	account := runsignal.AccountUsage(events)
	start := 0
	for i, e := range events {
		if e == nil {
			continue
		}
		if runsignal.BeginsRunInvocation(e) || e.EventType == domain.EventTypeGoalLoopVerdict {
			start = i + 1
		}
		if m, ok := messageEvent(e); ok && m.Role == "user" && m.Source == domain.MessageSourceOperator {
			g.steering = m.Content
		}
	}
	for i := start; i < len(events); i++ {
		e := events[i]
		if e == nil {
			continue
		}
		g.tokens += account.Tokens(i)
		g.output += int64(account.Contributions[i].OutputTokens)
		if d, ok := e.Data.(*domain.ToolResultEventData); ok && d != nil {
			if successfulGoalTool(d) {
				g.activity = true
			}
		}
	}
	g.context, model = domain.LatestContext(events[start:], model)
	g.text = goalReport(events[start:])
	g.classifyUsage(cfg.RunnerType, model, int64(cfg.ContextLimitTokens), settings)
	return g
}

func (g *goalObservation) classifyUsage(runner domain.RunnerType, model string, limit int64, settings config.GoalLoopLevers) {
	descriptor, _ := harness.Active().Lookup(string(runner))
	g.window, g.outputLimit = descriptor.TokenLimits(model)
	if g.window <= 0 {
		g.window = settings.ModelWindows[model]
	}
	if limit > 0 && (g.window <= 0 || limit < g.window) {
		g.window = limit
	}
	settings = settings.WithUsageDefaults()
	low, high := settings.LowUsagePercent, settings.CompactPercent
	g.lowPercent, g.compactPercent = low, high
	if g.window > 0 {
		// Replaying the conversation consumes input capacity without
		// demonstrating work. For input-only telemetry, a small total
		// still bounds output, but a large total is inconclusive.
		generated, capacity := g.output, g.window
		if generated == 0 {
			generated = g.tokens
		} else if g.outputLimit > 0 {
			capacity = min(capacity, g.outputLimit)
		}
		g.low = generated > 0 && float64(generated)*100 < float64(capacity)*float64(low)
		g.pressure = float64(g.context)*100 >= float64(g.window)*float64(high)
	}
}
func (h orchestratorGoalLoopHost) compact(ctx context.Context, id uuid.UUID) string {
	if !GoalLoopEnabled(h.o.runLevers()) {
		return "skipped: goal loop disabled"
	}
	run, err := h.o.runs.Get(ctx, id)
	if err != nil || run == nil || run.Status != domain.RunStatusComplete {
		return "skipped: run unavailable"
	}
	if end := researchDeadline(run); end != nil {
		if !h.o.now().Before(*end) {
			return "skipped: research allowance expired"
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, *end)
		defer cancel()
	}
	result, err := h.o.compactRunSession(ctx, run)
	if err != nil {
		return "unavailable: " + err.Error()
	}
	if result == nil {
		return "unknown"
	}
	if !result.Compacted {
		return "skipped: " + result.Reason
	}
	return "completed"
}

func managedGoalBrief(run *domain.Run) string {
	if brief := run.ResolvedConfig.WorkerBrief; brief != "" {
		return brief
	}
	return run.CharterPath
}

// unchangedGoalReads checks the three reports around an explicit change-of-
// approach retry. The oldest turn may begin with the original objective.
// Any intervening direction, changed result or other tool breaks the chain.
func unchangedGoalReads(events []*domain.RunEvent, report string) bool {
	if strings.TrimSpace(report) == "" {
		return false
	}
	var prior *goalRead
	for turn := 0; turn < 3; turn++ {
		start := len(events)
		for start > 0 {
			e := events[start-1]
			if e == nil {
				return false
			}
			if e.EventType == domain.EventTypeGoalLoopVerdict {
				break
			}
			start--
		}
		window := events[start:]
		read := singleGoalRead(window, turn == 2)
		if read == nil || goalReport(window) != report || prior != nil && !reflect.DeepEqual(read, prior) {
			return false
		}
		if turn == 2 {
			return true
		}
		if start == 0 {
			return false
		}
		prior, events = read, events[:start-1]
	}
	return false
}

type goalRead struct {
	input  map[string]any
	output string
}

// Provider call IDs correlate within an invocation only.
func singleGoalRead(window []*domain.RunEvent, baseline bool) *goalRead {
	var call *domain.ToolCallEventData
	var read *goalRead
	for _, e := range window {
		switch data := e.Data.(type) {
		case *domain.MessageEventData:
			if data != nil && data.Role == "user" && (!baseline || call != nil) && domain.MessageSource(e) != domain.MessageSourceGoalContinuation {
				return nil
			}
		case *domain.ToolCallEventData:
			if call != nil || data == nil || !strings.EqualFold(data.ToolName, "read") || data.ToolCallID == "" || len(data.Input) == 0 {
				return nil
			}
			call = data
		case *domain.ToolResultEventData:
			if read != nil || call == nil || data == nil || data.ToolCallID != call.ToolCallID || data.Output == "" || !successfulGoalTool(data) {
				return nil
			}
			read = &goalRead{call.Input, data.Output}
		}
	}
	return read
}

func successfulGoalTool(d *domain.ToolResultEventData) bool {
	return d.Success && d.Error == "" && (d.ExitCode == nil || *d.ExitCode == 0) && (d.OutcomeKnown == nil || *d.OutcomeKnown)
}
