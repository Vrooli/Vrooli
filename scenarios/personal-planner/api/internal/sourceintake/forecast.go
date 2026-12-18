package sourceintake

import (
	"context"
	"time"

	"github.com/vrooli/api-core/database"
)

// CurrentReviewReservations returns work-to-allocation evidence from the same
// source state projection used in Intake. A reservation needing review still
// occupies the planner's calendar.
func CurrentReviewReservations(ctx context.Context, db database.SQLExecutor, now time.Time) (map[string]string, error) {
	rows, err := db.QueryContext(ctx, entrySelect+`WHERE i.allocation_id<>'' AND a.state='accepted'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		entry, err := readEntry(rows, now)
		if err != nil {
			return nil, err
		}
		if entry.State == "scheduled" {
			out[entry.WorkItemID] = entry.AllocationID
		}
	}
	return out, rows.Err()
}
