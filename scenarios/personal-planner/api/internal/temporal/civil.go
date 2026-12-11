// Package temporal maps elapsed time onto Planner's civil-minute grid.
package temporal

import "time"

type Adjustment string

const (
	Unadjusted     Adjustment = ""
	ShiftedForward Adjustment = "shifted_forward"
	EarlierFold    Adjustment = "earlier_fold"
)

// ResolveMinute applies the default native recurrence policy. The input
// represents a civil date and a wall minute. Gaps move forward by the offset
// change and folds use the first occurrence of the requested wall time.
func ResolveMinute(day time.Time, minute int, loc *time.Location) (time.Time, Adjustment) {
	year, month, date := day.Date()
	wall := time.Date(year, month, date, 0, minute, 0, 0, time.UTC)
	limit := wall.Add(36 * time.Hour)
	var earlier, shifted time.Time
	for cursor := wall.Add(-36 * time.Hour).In(loc); cursor.Before(limit); {
		zoneStart, zoneEnd := cursor.ZoneBounds()
		_, offset := cursor.Zone()
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		if (zoneStart.IsZero() || !candidate.Before(zoneStart)) && (zoneEnd.IsZero() || candidate.Before(zoneEnd)) {
			if !earlier.IsZero() {
				return earlier.In(loc), EarlierFold
			}
			earlier = candidate
		}
		if zoneEnd.IsZero() || !zoneEnd.Before(limit) {
			break
		}
		_, nextOffset := zoneEnd.In(loc).Zone()
		if candidate.Before(zoneEnd.Add(time.Duration(nextOffset-offset)*time.Second)) && !candidate.Before(zoneEnd) {
			shifted = candidate
		}
		cursor = zoneEnd.In(loc)
	}
	if !earlier.IsZero() {
		return earlier.In(loc), Unadjusted
	}
	if !shifted.IsZero() {
		return shifted.In(loc), ShiftedForward
	}
	return time.Date(year, month, date, 0, minute, 0, 0, loc), Unadjusted
}

// DayBounds uses the first representable time on the civil date. Consecutive
// boundaries can span 23, 25, or even zero elapsed hours.
func DayBounds(day time.Time, loc *time.Location) (time.Time, time.Time) {
	start, _ := ResolveMinute(day, 0, loc)
	year, month, date := day.Date()
	next := time.Date(year, month, date+1, 0, 0, 0, 0, time.UTC)
	end, _ := ResolveMinute(next, 0, loc)
	return start, end
}

type WallSpan struct {
	Date                   string
	StartMinute, EndMinute int
}

// WallSpans projects a half-open instant interval onto each civil-day grid.
// An offset transition can yield two separate ranges on the same day.
func WallSpans(start, end time.Time, loc *time.Location) []WallSpan {
	var out []WallSpan
	for cursor := start.In(loc); cursor.Before(end); {
		year, month, day := cursor.Date()
		nextDay := time.Date(year, month, day+1, 0, 0, 0, 0, loc)
		if !nextDay.After(cursor) {
			_, nextDay = DayBounds(cursor, loc)
		}
		next := end
		if nextDay.After(cursor) && nextDay.Before(next) {
			next = nextDay
		}
		_, transition := cursor.ZoneBounds()
		if transition.After(cursor) && transition.Before(next) {
			next = transition
		}
		firstMinute := cursor.Hour()*60 + cursor.Minute()
		last := next.Add(-time.Nanosecond).In(loc)
		endMinute := last.Hour()*60 + last.Minute() + 1
		if endMinute > firstMinute {
			out = append(out, WallSpan{cursor.Format(time.DateOnly), firstMinute, endMinute})
		}
		cursor = next.In(loc)
	}
	return out
}
