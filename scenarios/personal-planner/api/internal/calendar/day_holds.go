package calendar

import (
	"fmt"
	"sort"
)

func dayHoldIntervals(holds []DayHold) []capacityInterval {
	intervals := make([]capacityInterval, 0, len(holds))
	for _, hold := range holds {
		intervals = append(intervals, capacityInterval{hold.Start, hold.End})
	}
	return intervals
}

func (day daySchedule) holds() []DayHold {
	// Keep day reads and timeline lanes bounded for densely overlapping
	// calendars. Even then, preserve their exact occupied intervals.
	const maxNamedHolds = 96
	var holds []DayHold
	addMerged := func(kind string, raw []capacityInterval) {
		for _, span := range mergeIntervals(raw) {
			holds = append(holds, DayHold{
				ID: fmt.Sprintf("%s/%d/%d", kind, span.start, span.end), Kind: kind,
				Start: span.start, End: span.end, AllDay: span.start == 0 && span.end == 1440,
			})
		}
	}
	if len(day.native) > maxNamedHolds {
		addMerged("calendar", dayHoldIntervals(day.native))
	} else {
		holds = append(holds, day.native...)
	}
	addMerged("routine", day.routines)
	addMerged("imported", day.external.intervals)
	addMerged("protected", subtractIntervals(day.availability, day.unprotected))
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
