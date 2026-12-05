package forecasts

import (
	"context"
	"database/sql"
	"time"

	"github.com/vrooli/api-core/schedule"
)

// CommitmentFinishDates runs the owner forecast kernel over the caller's read
// snapshot. Only coarse dates are returned, and no forecast history is written.
func CommitmentFinishDates(ctx context.Context, tx *sql.Tx, clock schedule.Clock, at time.Time, timezone, ownerSubject string) (map[string]string, error) {
	// A legacy record without a timezone is interpreted the same way as an
	// empty timezone on the owner forecast route.
	zone, err := time.LoadLocation(timezone)
	if err != nil {
		zone, timezone = time.UTC, "UTC"
	}
	localDate := at.In(zone).Format("2006-01-02")
	start, length, err := horizon(localDate, timezone, 0)
	if err != nil {
		return nil, err
	}
	reader := service{clock: clock}
	snapshot, err := reader.readSnapshotForOwner(ctx, tx, ownerSubject, start, length)
	if err != nil {
		return nil, err
	}
	view, err := Build(snapshot, at)
	if err != nil {
		return nil, err
	}
	dates := make(map[string]string, len(view.CommitmentOutlooks))
	for _, outlook := range view.CommitmentOutlooks {
		if view.Freshness == FreshnessCurrent && outlook.RiskState != RiskUnknown {
			dates[outlook.ID] = outlook.ForecastFinish
		}
	}
	return dates, nil
}
