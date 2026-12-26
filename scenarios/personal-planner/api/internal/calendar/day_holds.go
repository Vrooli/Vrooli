package calendar

import (
	"fmt"
	"personal-planner/internal/placement"
	"sort"
)

func dayHoldIntervals(holds []DayHold) []capacityInterval {
	intervals := make([]capacityInterval, 0, len(holds))
	for _, hold := range holds {
		intervals = append(intervals, capacityInterval{Start: hold.Start, End: hold.End})
	}
	return intervals
}

func (day daySchedule) holds() []DayHold {
	// Holds carry their titles for the owner's own view (native, routine and
	// imported alike). Keep day reads and timeline lanes bounded for densely
	// overlapping calendars; past the bound, preserve the exact occupied
	// intervals without names.
	const maxNamedHolds = 96
	var holds []DayHold
	addMerged := func(kind string, raw []capacityInterval) {
		for _, span := range placement.Merge(raw) {
			holds = append(holds, DayHold{
				ID: fmt.Sprintf("%s/%d/%d", kind, span.Start, span.End), Kind: kind,
				Start: span.Start, End: span.End, AllDay: span.Start == 0 && span.End == 1440,
			})
		}
	}
	named := append(append(append([]DayHold(nil), day.native...), day.routines...), day.external.holds...)
	if len(named) > maxNamedHolds {
		addMerged("calendar", dayHoldIntervals(named))
	} else {
		holds = append(holds, named...)
	}
	addMerged("protected", placement.Subtract(day.availability, day.unprotected))
	sort.SliceStable(holds, func(i, j int) bool {
		if holds[i].Start != holds[j].Start {
			return holds[i].Start < holds[j].Start
		}
		if holds[i].End != holds[j].End {
			return holds[i].End > holds[j].End
		}
		return holds[i].ID < holds[j].ID
	})
	return holds
}
