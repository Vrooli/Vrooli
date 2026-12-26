package requests

import (
	"context"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/placement/autoplace"
)

// NewPlacer is the workspace's one placement engine with every source of
// flexible work joined: Portfolio's schedule first (it files requests), then
// every app's requests.
func NewPlacer(clock schedule.Clock, reminds Reminds) autoplace.Placer {
	return autoplace.Placer{Clock: clock, Contributors: []autoplace.Contributor{PortfolioSource{Clock: clock}, Contributor{Clock: clock, Reminds: reminds}}}
}

// PlaceNow runs one placement pass in db; Store answers with where things went.
func PlaceNow(db database.SQLExecutor, clock schedule.Clock, reminds Reminds) Place {
	placer := NewPlacer(clock, reminds)
	return func(ctx context.Context) error {
		_, err := placer.Run(ctx, db)
		return err
	}
}
