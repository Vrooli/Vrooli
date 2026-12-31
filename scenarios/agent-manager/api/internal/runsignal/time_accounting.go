package runsignal

import (
	"sort"
	"strings"
	"time"

	"agent-manager/internal/domain"
)

// TimeAttributionState is the generic state inferred from an event stream.
// Its values deliberately describe evidence, rather than a scenario or tool.
type TimeAttributionState string

const (
	TimeAttributionModelGenerating TimeAttributionState = "model_generating"
	TimeAttributionToolExecuting   TimeAttributionState = "tool_executing"
	TimeAttributionIdleWaiting     TimeAttributionState = "idle_waiting"
	TimeAttributionAwaitingHuman   TimeAttributionState = "awaiting_human"
	TimeAttributionUnattributable  TimeAttributionState = "unattributable"
)

// TimeAccounting is a conservative, duration-conserving summary. The state
// totals plus UnattributableMS always equal the supplied run interval.
type TimeAccounting struct {
	ModelGeneratingMS    int64  `json:"modelGeneratingMs" db:"model_generating_ms"`
	ToolExecutingMS      int64  `json:"toolExecutingMs" db:"tool_executing_ms"`
	IdleWaitingMS        int64  `json:"idleWaitingMs" db:"idle_waiting_ms"`
	AwaitingHumanMS      int64  `json:"awaitingHumanMs" db:"awaiting_human_ms"`
	UnattributableMS     int64  `json:"unattributableMs" db:"unattributable_ms"`
	ModelTokens          int64  `json:"modelTokens" db:"model_tokens"`
	ToolTokens           int64  `json:"toolTokens" db:"tool_tokens"`
	IdleTokens           int64  `json:"idleTokens" db:"idle_tokens"`
	HumanTokens          int64  `json:"humanTokens" db:"human_tokens"`
	UnattributableTokens int64  `json:"unattributableTokens" db:"unattributable_tokens"`
	UnattributableReason string `json:"unattributableReason,omitempty" db:"unattributable_reason"`
}

func (a TimeAccounting) DurationMS() int64 {
	return a.ModelGeneratingMS + a.ToolExecutingMS + a.IdleWaitingMS + a.AwaitingHumanMS + a.UnattributableMS
}

func (a TimeAccounting) Tokens() int64 {
	return a.ModelTokens + a.ToolTokens + a.IdleTokens + a.HumanTokens + a.UnattributableTokens
}

// DeriveTimeAccounting attributes every interval in [startedAt, endedAt]. It
// treats absent boundaries and contradictory clocks as unknowable instead of
// manufacturing a state. Cost events are credited to the state active just
// before the usage landed.
func DeriveTimeAccounting(events []*domain.RunEvent, startedAt, endedAt *time.Time) TimeAccounting {
	var out TimeAccounting
	if startedAt == nil || endedAt == nil || !endedAt.After(*startedAt) {
		return out
	}
	usage := AccountUsage(events)
	if measured, ok := archiveStreamTime(events, usage, *startedAt, *endedAt); ok {
		return measured
	}
	type indexedEvent struct {
		event *domain.RunEvent
		index int
	}
	ordered := make([]indexedEvent, 0, len(events))
	for index, event := range events {
		if event != nil && !event.Timestamp.IsZero() {
			ordered = append(ordered, indexedEvent{event: event, index: index})
		}
	}
	sort.SliceStable(ordered, func(i, j int) bool { return ordered[i].event.Timestamp.Before(ordered[j].event.Timestamp) })
	previousAt := *startedAt
	state := TimeAttributionUnattributable
	var previous *domain.RunEvent
	for _, indexed := range ordered {
		event := indexed.event
		if event.Timestamp.Before(*startedAt) || event.Timestamp.After(*endedAt) {
			continue
		}
		interval := event.Timestamp.Sub(previousAt)
		if previous != nil {
			if call, ok := previous.Data.(*domain.ToolCallEventData); ok {
				if result, resultOK := event.Data.(*domain.ToolResultEventData); resultOK && (call.ToolCallID == "" || call.ToolCallID == result.ToolCallID) && result.DurationMS != nil {
					reported := time.Duration(*result.DurationMS) * time.Millisecond
					if reported > interval {
						reported = interval
						out.UnattributableReason = "reported tool duration exceeded transcript interval"
					}
					addDuration(&out, TimeAttributionToolExecuting, reported)
					if residual := interval - reported; residual > 0 {
						addDuration(&out, TimeAttributionUnattributable, residual)
						if out.UnattributableReason == "" {
							out.UnattributableReason = "transcript interval exceeded reported tool duration"
						}
					}
				} else {
					addDuration(&out, state, interval)
				}
			} else {
				addDuration(&out, state, interval)
			}
		} else {
			addDuration(&out, state, interval)
		}
		if _, ok := event.Data.(*domain.UsageEventData); ok {
			addTokens(&out, state, usage.Tokens(indexed.index))
		} else if result, ok := event.Data.(*domain.ToolResultEventData); !ok || result.ToolName != NestedCommandTool {
			// A command finishing inside an exec call does not end the call.
			state = timeStateAfter(event)
		}
		previousAt = event.Timestamp
		previous = event
	}
	addDuration(&out, state, endedAt.Sub(previousAt))
	// Converting each interval independently to milliseconds can drop a
	// fractional millisecond at every event boundary. Preserve the supplied
	// run interval exactly by assigning the bounded residual to the explicit
	// unattributable bucket.
	if residual := endedAt.Sub(*startedAt).Milliseconds() - out.DurationMS(); residual > 0 {
		out.UnattributableMS += residual
		if out.UnattributableReason == "" {
			out.UnattributableReason = "event boundaries left a sub-millisecond residual"
		}
	}
	if out.UnattributableMS > 0 && out.UnattributableReason == "" {
		out.UnattributableReason = "no typed event established an attribution state"
	}
	return out
}

func timeStateAfter(event *domain.RunEvent) TimeAttributionState {
	if call, ok := event.Data.(*domain.ToolCallEventData); ok {
		if CapabilityForTool(call.ToolName) == "wait" {
			return TimeAttributionIdleWaiting
		}
		return TimeAttributionToolExecuting
	}
	if message, ok := event.Data.(*domain.MessageEventData); ok {
		switch strings.ToLower(message.Role) {
		case "assistant":
			return TimeAttributionAwaitingHuman
		case "user":
			return TimeAttributionModelGenerating
		}
	}
	if _, ok := event.Data.(*domain.ToolResultEventData); ok {
		return TimeAttributionModelGenerating
	}
	// An arbitrary log/metric/lifecycle event does not prove the agent was
	// idle. Keep the interval explicitly unattributable until a typed signal
	// establishes a state.
	return TimeAttributionUnattributable
}

func addDuration(accounting *TimeAccounting, state TimeAttributionState, duration time.Duration) {
	ms := duration.Milliseconds()
	if ms <= 0 {
		return
	}
	switch state {
	case TimeAttributionModelGenerating:
		accounting.ModelGeneratingMS += ms
	case TimeAttributionToolExecuting:
		accounting.ToolExecutingMS += ms
	case TimeAttributionIdleWaiting:
		accounting.IdleWaitingMS += ms
	case TimeAttributionAwaitingHuman:
		accounting.AwaitingHumanMS += ms
	default:
		accounting.UnattributableMS += ms
	}
}

func addTokens(accounting *TimeAccounting, state TimeAttributionState, tokens int64) {
	if tokens <= 0 {
		return
	}
	switch state {
	case TimeAttributionModelGenerating:
		accounting.ModelTokens += tokens
	case TimeAttributionToolExecuting:
		accounting.ToolTokens += tokens
	case TimeAttributionIdleWaiting:
		accounting.IdleTokens += tokens
	case TimeAttributionAwaitingHuman:
		accounting.HumanTokens += tokens
	default:
		accounting.UnattributableTokens += tokens
	}
}

// Imported archives can lose their message text after recall eviction. Prefer
// measured streaming intervals to guesses from message order in either case.
// Leave mixed live/tool traces on the event-state path.
func archiveStreamTime(events []*domain.RunEvent, usage UsageAccount, start, end time.Time) (TimeAccounting, bool) {
	var out TimeAccounting
	var spans [][2]int64
	for i, event := range events {
		if event == nil {
			continue
		}
		switch data := event.Data.(type) {
		case *domain.ToolCallEventData, *domain.ToolResultEventData:
			return TimeAccounting{}, false
		case *domain.MessageEventData:
			if data.ProviderOrigin != "opencode" || data.ProviderEventType != "session_message" {
				return TimeAccounting{}, false
			}
		case *domain.UsageEventData:
			a, b := data.FirstTokenMS, data.StreamedMS
			if a <= 0 || b <= a || event.Timestamp.IsZero() || event.Timestamp.Before(start) || time.UnixMilli(a).Before(event.Timestamp) || time.UnixMilli(b).After(end) {
				out.UnattributableTokens += usage.Tokens(i)
				continue
			}
			spans = append(spans, [2]int64{a, b})
			out.ModelTokens += usage.Tokens(i)
		}
	}
	if len(spans) == 0 {
		return TimeAccounting{}, false
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	cursor := start.UnixMilli()
	for _, span := range spans {
		if span[1] > cursor {
			out.ModelGeneratingMS += span[1] - max(cursor, span[0])
			cursor = span[1]
		}
	}
	out.UnattributableMS = end.Sub(start).Milliseconds() - out.ModelGeneratingMS
	if out.UnattributableMS > 0 {
		out.UnattributableReason = "outside measured response streams"
	}
	return out, true
}
