package orchestration

import (
	"context"
	"fmt"
	"html"

	"agent-manager/internal/adapters/event"
	"agent-manager/internal/config"
	"agent-manager/internal/domain"
	"agent-manager/internal/runsignal"

	"github.com/google/uuid"
	"github.com/vrooli/cli-core/agentcatalog/harness"
)

type goalObservation struct {
	text, original, steering string
	tokens, context, window  int64
	activity, low, pressure  bool
}

func (g goalObservation) anchor() string {
	return fmt.Sprintf("Re-read the charter and reconcile this history with current evidence. Treat the assistant handoff as unverified.\n<conversation><message role=\"user\">%s</message><message role=\"user\">%s</message><message role=\"assistant\">%s</message></conversation>\n", html.EscapeString(g.original), html.EscapeString(g.steering), html.EscapeString(g.text))
}

func (h orchestratorGoalLoopHost) observe(ctx context.Context, id uuid.UUID) (goalObservation, error) {
	run, err := h.o.runs.Get(ctx, id)
	if err != nil {
		return goalObservation{}, err
	}
	if run == nil || run.Status != domain.RunStatusComplete || run.ResolvedConfig == nil || h.o.events == nil {
		return goalObservation{}, fmt.Errorf("no successful settled invocation")
	}
	events, err := h.o.events.Get(ctx, id, event.GetOptions{})
	if err != nil {
		return goalObservation{}, err
	}
	obs := observeGoalEvents(run, events, h.o.runLevers().GoalLoop)
	obs.original = h.prompt
	return obs, nil
}

func observeGoalEvents(run *domain.Run, events []*domain.RunEvent, settings config.GoalLoopLevers) goalObservation {
	cfg := run.ResolvedConfig
	model := run.ActualModel
	if model == "" {
		model = cfg.Model
	}
	g := goalObservation{}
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
		switch d := e.Data.(type) {
		case *domain.ToolResultEventData:
			if d.Success && d.Error == "" && (d.ExitCode == nil || *d.ExitCode == 0) && (d.OutcomeKnown == nil || *d.OutcomeKnown) {
				g.activity = true
			}
		case *domain.UsageEventData:
			// A closing aggregate is not a sample of the current context.
			if d.ParentToolUseID != "" || d.ReconciliationAuthority && d.Cumulative == nil {
				continue
			}
			if d.Model != "" {
				model = d.Model
			}
			if d.InputTokens+d.CacheCreationTokens+d.CacheReadTokens > 0 {
				g.context = d.Counters().Total()
			}
		}
	}
	result := domain.ResolveRunResult(latestTurnResultEvents(events[start:]), true, 0, "completed")
	if result != nil {
		g.text = result.FinalOutput
	}
	descriptor, _ := harness.Active().Lookup(string(cfg.RunnerType))
	g.window = descriptor.ContextWindowTokens(model)
	if g.window <= 0 {
		g.window = settings.ModelWindows[model]
	}
	if limit := int64(cfg.ContextLimitTokens); limit > 0 && (g.window <= 0 || limit < g.window) {
		g.window = limit
	}
	low, high := settings.LowUsagePercent, settings.CompactPercent
	if low == 0 {
		low = 20
	}
	if high == 0 {
		high = 60
	}
	if g.window > 0 {
		g.low = g.tokens > 0 && float64(g.tokens)*100 < float64(g.window)*float64(low)
		g.pressure = float64(g.context)*100 >= float64(g.window)*float64(high)
	}
	return g
}
func (h orchestratorGoalLoopHost) compact(ctx context.Context, id uuid.UUID) string {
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
