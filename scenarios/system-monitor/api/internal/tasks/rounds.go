package tasks

import (
	"errors"
	"time"

	tasksv1 "github.com/vrooli/vrooli/packages/proto/gen/go/system-monitor/v1/tasks"
)

// rule says when a repeating task starts. Each round is worked out on the
// calendar of the person's time zone, so a task keeps its hour when the clocks
// change.
type rule struct {
	every tasksv1.RepeatRule
	zone  *time.Location
	// first is the first round. Later rounds keep its wall clock time.
	first   time.Time
	skipped map[int64]bool
}

func newRule(repeat *tasksv1.Repeat, first time.Time) (rule, error) {
	switch repeat.GetRule() {
	case tasksv1.RepeatRule_REPEAT_RULE_DAILY, tasksv1.RepeatRule_REPEAT_RULE_WEEKDAYS, tasksv1.RepeatRule_REPEAT_RULE_WEEKLY:
	default:
		return rule{}, errors.New("say whether it repeats daily, on weekdays or weekly")
	}
	if repeat.GetTimeZone() == "" || repeat.GetTimeZone() == "Local" {
		// The server's own zone is not the person's.
		return rule{}, errors.New("a repeating task needs a time zone, for example Europe/Amsterdam")
	}
	zone, err := time.LoadLocation(repeat.GetTimeZone())
	if err != nil {
		return rule{}, errors.New("that time zone is not known")
	}
	r := rule{every: repeat.GetRule(), zone: zone, first: first, skipped: map[int64]bool{}}
	for _, round := range repeat.GetSkipped() {
		r.skipped[round.AsTime().Unix()] = true
	}
	return r, nil
}

// after returns the first round later than at, leaving out the skipped ones.
func (r rule) after(at time.Time) time.Time {
	start := at
	if start.Before(r.first) {
		start = r.first
	}
	first, day := r.first.In(r.zone), start.In(r.zone)
	// A year of skipped rounds is more than anyone presses, and a bound keeps
	// a broken rule from looping.
	for offset := -1; offset < 366; offset++ {
		date := time.Date(day.Year(), day.Month(), day.Day()+offset, 12, 0, 0, 0, time.UTC)
		if !r.on(date.Weekday(), first.Weekday()) {
			continue
		}
		round := wallClock(date.Year(), date.Month(), date.Day(), first.Hour(), first.Minute(), first.Second(), r.zone)
		if round.After(at) && !round.Before(r.first) && !r.skipped[round.Unix()] {
			return round
		}
	}
	return time.Time{}
}

// next lists the coming n rounds later than at.
func (r rule) next(at time.Time, n int) []time.Time {
	var out []time.Time
	for range n {
		at = r.after(at)
		if at.IsZero() {
			break
		}
		out = append(out, at)
	}
	return out
}

func (r rule) on(day, first time.Weekday) bool {
	switch r.every {
	case tasksv1.RepeatRule_REPEAT_RULE_WEEKDAYS:
		return day != time.Saturday && day != time.Sunday
	case tasksv1.RepeatRule_REPEAT_RULE_WEEKLY:
		return day == first
	}
	return true
}

// wallClock is the moment a clock on the wall shows this time. A time that
// comes twice when the clocks go back is its first showing, so a round never
// runs twice. A time the clocks jump over is as long after midnight as asked,
// which reads one hour later, so a round is never lost.
func wallClock(year int, month time.Month, day, hour, minute, second int, zone *time.Location) time.Time {
	wall := time.Date(year, month, day, hour, minute, second, 0, time.UTC)
	at := func(near time.Time) time.Time {
		_, offset := near.In(zone).Zone()
		return wall.Add(-time.Duration(offset) * time.Second)
	}
	shows := func(t time.Time) bool {
		local := t.In(zone)
		return local.Day() == day && local.Hour() == hour && local.Minute() == minute
	}
	before, after := at(wall.Add(-26*time.Hour)), at(wall.Add(26*time.Hour))
	if !shows(before) && shows(after) {
		return after.In(zone)
	}
	return before.In(zone)
}
