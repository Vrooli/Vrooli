package review

import (
	"context"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/portfolioread"
)

// portfolioActionsToday reports Portfolio owner actions due today in the
// saved observation; portfoliosync keeps it fresh. Date-only actions are
// grouped once per workspace day, never booked as calendar time.
func portfolioActionsToday(ctx context.Context, db database.SQLExecutor, now time.Time) bool {
	return len(savedPortfolioReminders(ctx, db, now)) > 0
}

// savedPortfolioReminders are today's Portfolio actions from the saved
// observation. A missing sender never suppresses the local Today view.
func savedPortfolioReminders(ctx context.Context, db database.SQLExecutor, now time.Time) []Reminder {
	view, err := portfolioread.NewScheduleStore(db).CurrentAt(ctx, now)
	if err != nil {
		return nil
	}
	return actionablePortfolioRows(view, now)
}

// actionablePortfolioRows keeps Portfolio's fresh, date-only owner actions
// for today. Which events are actionable is Portfolio read's shared rule.
func actionablePortfolioRows(view portfolioread.ScheduleView, now time.Time) []Reminder {
	feed := view.Current
	if feed == nil || (view.Observation.State != "fresh" && view.Observation.State != "partial") || feed.ObservedAt.After(now) || now.Sub(feed.ObservedAt) > 15*time.Minute || !now.Before(feed.FreshUntil) {
		return nil
	}
	today := now.Format(time.DateOnly)
	var result []Reminder
	for _, event := range portfolioread.ActionableEvents(feed) {
		if event.DateOnly && event.At.In(now.Location()).Format(time.DateOnly) == today {
			result = append(result, Reminder{ID: "portfolio-" + event.ID, Kind: "portfolio", Title: event.Title, Body: event.Action, StartDate: today})
		}
	}
	return result
}
