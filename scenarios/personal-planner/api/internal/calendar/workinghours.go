package calendar

import (
	"context"

	"github.com/vrooli/api-core/database"
)

// MinuteRange is [Start, End) in minutes after local midnight.
type MinuteRange struct{ Start, End int }

// WorkingWindows are the owner's working hours on date (weekly hours plus
// "extra" exceptions, minus "protected" time), merged and ordered. A day off
// has none. Reminders use them to keep work notices inside working hours.
func WorkingWindows(ctx context.Context, db database.SQLExecutor, owner, date string) ([]MinuteRange, error) {
	day, err := readAvailability(ctx, db, owner, date, nil)
	if err != nil {
		return nil, err
	}
	out := make([]MinuteRange, 0, len(day.unprotected))
	for _, window := range day.unprotected {
		out = append(out, MinuteRange{Start: window.Start, End: window.End})
	}
	return out, nil
}
