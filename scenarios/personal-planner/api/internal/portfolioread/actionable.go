package portfolioread

import (
	"encoding/json"
	"strings"
	"time"
)

// OperatorScheduleSource is the Portfolio source whose events name owner actions.
const OperatorScheduleSource = "portfolio.operator-schedule"

// ActionableEvent is one Portfolio schedule event that asks the owner to act.
type ActionableEvent struct {
	ID, Title, Action string
	At                time.Time
	// TimeMeaning is Portfolio's statement about At: TimeAppointment (starts
	// then) or TimeDueByDay (due on DueDate; the time is only a pencilled
	// slot). Older producers' TimeUnspecified reads as due-by-day.
	TimeMeaning string
	// DueDate is At's day in the schedule's timezone (YYYY-MM-DD).
	DueDate string
	// DateOnly is true when At's time is not binding (every due-by-day event).
	DateOnly        bool
	Line, Milestone string
	// From the matching owner-work item, when Portfolio published one.
	EffortMinutes *int
	OwnerRoute    string
	// OwnerApp is the source app whose interface owns OwnerRoute (Portfolio
	// owner work names it as sourceId, for example "content-desk").
	OwnerApp string
}

// Terminal states are matched explicitly; status is free text, so anything
// else ("draft; not scheduled or published") remains open.
var terminalStatuses = map[string]bool{
	"closed": true, "complete": true, "completed": true, "done": true, "cancelled": true, "canceled": true,
	"withdrawn": true, "dropped": true, "published": true, "superseded": true,
}

// ActionableEvents lists the owner actions in a schedule: events from the
// operator schedule source with a real operator action and a non-terminal
// status, in feed order and without duplicates.
func ActionableEvents(feed *ScheduleEnvelope) []ActionableEvent {
	if feed == nil || !ScheduleAvailable(feed) {
		return nil
	}
	owner := ownerWorkByRef(feed.OwnerWork)
	zone, err := time.LoadLocation(feed.Timezone)
	if err != nil || feed.Timezone == "" {
		zone = nil
	}
	var out []ActionableEvent
	seen := map[string]bool{}
	for _, raw := range feed.Events {
		var event struct {
			ID, Title, Status string
			At                time.Time
			Action            string `json:"operator_action"`
			TimeMeaning       string
			Source            struct{ ID string }
			PortfolioRef      *struct{ Line, Milestone string }
		}
		if json.Unmarshal(raw, &event) != nil || event.ID == "" || seen[event.ID] || event.Source.ID != OperatorScheduleSource {
			continue
		}
		// The v2 producer fills agent-only slots with this explicit sentinel.
		action := strings.TrimSpace(event.Action)
		if action == "" || strings.EqualFold(strings.TrimSuffix(action, "."), "No operator action for this slot") {
			continue
		}
		if terminalStatuses[strings.ToLower(strings.TrimSpace(event.Status))] {
			continue
		}
		seen[event.ID] = true
		meaning := event.TimeMeaning
		if meaning != TimeAppointment {
			meaning = TimeDueByDay
		}
		local := event.At
		if zone != nil {
			local = event.At.In(zone)
		}
		item := ActionableEvent{ID: event.ID, Title: event.Title, Action: action, At: event.At, TimeMeaning: meaning,
			DueDate: local.Format(time.DateOnly), DateOnly: meaning == TimeDueByDay}
		if ref := event.PortfolioRef; ref != nil {
			item.Line, item.Milestone = ref.Line, ref.Milestone
			if work, ok := owner[ref.Line+"\x00"+ref.Milestone]; ok {
				item.EffortMinutes, item.OwnerRoute, item.OwnerApp = work.effort, work.route, work.app
			}
		}
		out = append(out, item)
	}
	return out
}

type ownerWork struct {
	effort     *int
	route, app string
}

// ScheduleAvailable reports whether the feed's operator schedule was read.
// Only then does a missing event mean Portfolio dropped it; an unreadable or
// absent schedule says nothing about its events.
func ScheduleAvailable(feed *ScheduleEnvelope) bool {
	return feed != nil && sourceIsAvailable(feed, OperatorScheduleSource)
}

func ownerWorkByRef(raw json.RawMessage) map[string]ownerWork {
	var doc struct {
		Items []struct {
			OwnerRoute *string `json:"ownerRoute"`
			SourceID   string  `json:"sourceId"`
			Effort     *struct {
				State   string `json:"state"`
				Minutes int    `json:"minutes"`
			} `json:"effort"`
			PortfolioRef *struct{ Line, Milestone string } `json:"portfolioRef"`
		} `json:"items"`
	}
	out := map[string]ownerWork{}
	if len(raw) == 0 || json.Unmarshal(raw, &doc) != nil {
		return out
	}
	for _, item := range doc.Items {
		if item.PortfolioRef == nil {
			continue
		}
		var work ownerWork
		if item.Effort != nil && item.Effort.State == "known" && item.Effort.Minutes > 0 {
			minutes := item.Effort.Minutes
			work.effort = &minutes
		}
		if item.OwnerRoute != nil {
			work.route, work.app = *item.OwnerRoute, item.SourceID
		}
		out[item.PortfolioRef.Line+"\x00"+item.PortfolioRef.Milestone] = work
	}
	return out
}
