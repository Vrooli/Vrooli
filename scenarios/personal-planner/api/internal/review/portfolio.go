package review

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"personal-planner/internal/portfolioread"
)

type PortfolioReader interface {
	ReadSchedule(context.Context) ([]byte, error)
}

// This runs only for a bound owner opting into Portfolio delivery. Date-only
// actions are grouped once per workspace day, never booked as calendar time.
func (d Dispatcher) portfolioActionsToday(ctx context.Context, db database.SQLExecutor, now time.Time) bool {
	return len(d.portfolioReminders(ctx, db, now)) > 0
}

// A missing sender never suppresses the local Today view. The UI refreshes
// through the authenticated schedule endpoint. Only the opted-in worker has
// a reader and may refresh without an open page.
func (d Dispatcher) portfolioReminders(ctx context.Context, db database.SQLExecutor, now time.Time) []Reminder {
	store := portfolioread.NewScheduleStore(db)
	view, err := store.CurrentAt(ctx, now)
	if err != nil {
		return nil
	}
	if d.Portfolio != nil && now.Sub(view.Observation.CheckedAt) >= 15*time.Minute {
		readCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		raw, readErr := d.Portfolio.ReadSchedule(readCtx)
		cancel()
		if readErr != nil {
			_, _ = store.MarkUnavailable(ctx, now, "Portfolio schedule could not be read")
			return nil
		}
		view, err = store.Observe(ctx, raw, d.Clock.Now())
		if err != nil {
			return nil
		}
		now = d.Clock.Now().In(now.Location())
	}
	return actionablePortfolioRows(view, now)
}

func actionablePortfolioRows(view portfolioread.ScheduleView, now time.Time) []Reminder {
	feed := view.Current
	if feed == nil || (view.Observation.State != "fresh" && view.Observation.State != "partial") || feed.ObservedAt.After(now) || now.Sub(feed.ObservedAt) > 15*time.Minute || !now.Before(feed.FreshUntil) {
		return nil
	}
	available := false
	for _, src := range feed.Sources {
		if src.ID == "portfolio.operator-schedule" && src.Availability == "available" {
			available = true
		}
	}
	if !available {
		return nil
	}
	var result []Reminder
	seen := map[string]bool{}
	for _, raw := range feed.Events {
		var event struct {
			ID, Title, Status string
			At                time.Time
			Action            string `json:"operator_action"`
			TimeMeaning       string
			Source            struct{ ID string }
		}
		if json.Unmarshal(raw, &event) != nil || event.ID == "" || seen[event.ID] || event.Source.ID != "portfolio.operator-schedule" {
			continue
		}
		// The v2 producer fills agent-only slots with this explicit sentinel.
		action := strings.TrimSpace(event.Action)
		if action == "" || strings.EqualFold(strings.TrimSuffix(action, "."), "No operator action for this slot") {
			continue
		}
		// Status is free text. Match explicit terminal states only so "draft;
		// not scheduled or published" remains an open review.
		switch strings.ToLower(strings.TrimSpace(event.Status)) {
		case "closed", "complete", "completed", "done", "cancelled", "canceled", "withdrawn", "dropped", "published", "superseded":
			continue
		}
		if event.TimeMeaning == "unspecified" && event.At.In(now.Location()).Format(time.DateOnly) == now.Format(time.DateOnly) {
			seen[event.ID] = true
			result = append(result, Reminder{ID: "portfolio-" + event.ID, Kind: "portfolio", Title: event.Title, Body: action, StartDate: now.Format(time.DateOnly)})
		}
	}
	return result
}
