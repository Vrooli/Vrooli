package review

import (
	"context"
	"time"

	"github.com/vrooli/api-core/database"

	"personal-planner/internal/portfolioread"
)

// portfolioFreshness is how old the saved Portfolio read may be for a
// reminder; portfoliosync refreshes it every ten minutes.
const portfolioFreshness = 15 * time.Minute

// savedPortfolioPlan is Portfolio's plannable rows from the saved, fresh
// observation. A missing or stale read reminds about nothing rather than
// about yesterday's plan.
func savedPortfolioPlan(ctx context.Context, db database.SQLExecutor, now time.Time) (portfolioread.Plan, bool) {
	view, err := portfolioread.NewScheduleStore(db).CurrentAt(ctx, now)
	if err != nil {
		return portfolioread.Plan{}, false
	}
	feed := view.Current
	if feed == nil || (view.Observation.State != "fresh" && view.Observation.State != "partial") ||
		feed.ObservedAt.After(now) || now.Sub(feed.ObservedAt) > portfolioFreshness || !now.Before(feed.FreshUntil) {
		return portfolioread.Plan{}, false
	}
	return portfolioread.PlanFrom(feed), true
}
