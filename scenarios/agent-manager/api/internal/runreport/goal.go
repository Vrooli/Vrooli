package runreport

import (
	"strings"
	"time"

	"agent-manager/internal/domain"
	"agent-manager/internal/eventlog"
	"agent-manager/internal/runsignal"
)

// GoalLoopEvidence describes decisions, not deliveries or billed savings.
// The latest measured request remains visible across a terminal stop.
type GoalLoopEvidence struct {
	Decisions      int    `json:"decisions"`
	Measured       int    `json:"measured"`
	Pressure       int    `json:"pressure"`
	ContextTokens  int64  `json:"contextTokens,omitempty"`
	WindowTokens   int64  `json:"windowTokens,omitempty"`
	CompactPercent int    `json:"compactPercent,omitempty"`
	StopReason     string `json:"stopReason,omitempty"`
}

func (p *GoalProgress) observeDecision(e *domain.RunEvent) {
	data, ok := e.Data.(*domain.TypedEventData)
	if !ok || data == nil {
		return
	}
	body, err := eventlog.Decode(e.EventType, e.SchemaVersion, data.Body)
	v, ok := body.(*eventlog.GoalLoopVerdictPayload)
	if err != nil || !ok || v == nil {
		return
	}
	if p.Loop == nil {
		p.Loop = &GoalLoopEvidence{}
	}
	l := p.Loop
	l.Decisions++
	l.StopReason = v.StopReason
	if v.Guidance != nil && v.ContextTokens > 0 && v.WindowTokens > 0 {
		l.Measured++
		l.ContextTokens, l.WindowTokens, l.CompactPercent = v.ContextTokens, v.WindowTokens, v.Guidance.CompactPercent
		if v.Guidance.ContextPressure {
			l.Pressure++
		}
	}
}

// First met is a harness observation. An engine verdict, prose in a prompt
// or a worker's success claim cannot establish this marker or approve work.
func deriveGoalProgress(run *domain.Run, events []*domain.RunEvent) GoalProgress {
	p := GoalProgress{FirstMetEventIndex: -1, FirstMetTurnIndex: -1, Availability: Availability{State: AvailabilityUnavailable, Reason: "run carries no declared goal"}}
	if run == nil {
		return p
	}
	p.GoalID = run.GoalID
	declared := strings.TrimSpace(run.GoalID) != ""
	var objective, metObjective string
	var pending int
	turns := map[string]bool{}
	for index, e := range events {
		if e == nil {
			continue
		}
		if e.EventType == domain.EventTypeGoalLoopVerdict {
			p.observeDecision(e)
			continue
		}
		switch v := e.Data.(type) {
		case *domain.MessageEventData:
			if v == nil || p.FirstMetEventIndex >= 0 {
				continue
			}
			if strings.EqualFold(v.Role, "assistant") {
				if v.TurnID != "" {
					turns[v.TurnID] = true
				}
				p.InterventionsBeforeMet += pending
				pending = 0
			} else if domain.MessageSource(e) == domain.MessageSourceOperator {
				pending++
			}
		case *domain.ToolCallEventData:
			if v != nil && p.FirstMetEventIndex < 0 {
				p.InterventionsBeforeMet += pending
				pending = 0
			}
		case *domain.GoalStatusChangedEventData:
			if v == nil || e.EventType != domain.EventTypeGoalStatusChanged {
				continue
			}
			declared = true
			if next := strings.TrimSpace(v.Objective); next != "" {
				if objective != "" && next != objective {
					p.Restatement = true
				}
				objective = next
			}
			if p.FirstMetEventIndex >= 0 {
				if v.Status == "active" && objective == metObjective {
					p.Regression = true
				}
				continue
			}
			if v.Status != "complete" || e.Timestamp.IsZero() || (run.StartedAt != nil && e.Timestamp.Before(*run.StartedAt)) {
				continue
			}
			metObjective = objective
			p.FirstMetEventIndex = index
			p.FirstMetTurnIndex = len(turns) - 1
			if run.StartedAt != nil {
				p.TimeKnown = true
				p.TimeToFirstMet = e.Timestamp.Sub(*run.StartedAt)
			}
			prefix := events[:index+1]
			p.TokenCostBeforeFirstMet = runsignal.AccountUsage(prefix).Between(prefix, time.Time{}, e.Timestamp)
			p.TokensKnown = p.TokenCostBeforeFirstMet > 0
		}
	}
	switch {
	case p.FirstMetEventIndex >= 0:
		p.Availability = Availability{State: AvailabilityAvailable}
	case declared || p.Loop != nil:
		p.Availability = Availability{State: AvailabilityDegraded, Reason: "no harness completion marker"}
	}
	return p
}
