// Package timing learns when the person actually eats, cooks and preps.
//
// The learning core is pure: it turns dated local-minute observations into
// preferred windows per activity, meal slot and weekday group. A window starts
// from a sensible default, then moves toward what the records show and
// narrows as evidence accumulates; its strength says how much to trust it.
// The SQLite adapter in this package only gathers observations and settings.
package timing

import (
	"fmt"
	"strings"
	"time"
)

// Activity is what the person does at a meal slot.
type Activity string

const (
	Eat  Activity = "eat"
	Cook Activity = "cook"
	Prep Activity = "prep"
)

// Activities lists every learned activity in display order.
var Activities = []Activity{Eat, Cook, Prep}

// DayGroup separates weekday rhythms from weekend ones.
type DayGroup string

const (
	Weekday DayGroup = "weekday"
	Weekend DayGroup = "weekend"
)

// DayGroups lists both groups in display order.
var DayGroups = []DayGroup{Weekday, Weekend}

// Weekdays returns ISO weekdays (1=Monday … 7=Sunday) in the group.
func (g DayGroup) Weekdays() []int {
	if g == Weekend {
		return []int{6, 7}
	}
	return []int{1, 2, 3, 4, 5}
}

// GroupOf returns the weekday group of a YYYY-MM-DD local date.
func GroupOf(date string) (DayGroup, error) {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return "", fmt.Errorf("local date %q: %w", date, err)
	}
	return GroupOfWeekday(day.Weekday()), nil
}

// GroupOfWeekday maps a weekday to its group.
func GroupOfWeekday(day time.Weekday) DayGroup {
	if day == time.Saturday || day == time.Sunday {
		return Weekend
	}
	return Weekday
}

// Basis says where a window came from.
type Basis string

const (
	// BasisLearned uses this day group's own records.
	BasisLearned Basis = "learned"
	// BasisPooled uses records from the whole week because this group has
	// too few of its own.
	BasisPooled Basis = "pooled"
	// BasisDerived places cooking so the meal is ready at its eating window.
	BasisDerived Basis = "derived"
	// BasisDefault is the starting assumption before any records.
	BasisDefault Basis = "default"
)

// Key identifies one learned window.
type Key struct {
	Activity Activity
	Slot     string
	Group    DayGroup
}

// Observation is one real record: a meal eaten, or a cooking or prep session
// started, at a local minute of a local date.
type Observation struct {
	Activity Activity
	Slot     string
	Date     string
	Minute   int
}

// Window is a preferred time-of-day range in local minutes after midnight.
type Window struct {
	Key
	Start    int
	End      int
	Strength float64
	Samples  int
	Basis    Basis
}

// NormalizeSlot returns the canonical slot name, or "" when the slot is not a
// learned meal slot.
func NormalizeSlot(slot string) string {
	slot = strings.ToLower(strings.TrimSpace(slot))
	if _, ok := slotDefaults[slot]; ok {
		return slot
	}
	return ""
}

// Slots lists the learned meal slots in day order.
func Slots() []string { return append([]string(nil), slotOrder...) }

// Clock formats a local minute as HH:MM.
func Clock(minute int) string {
	minute = ((minute % minutesPerDay) + minutesPerDay) % minutesPerDay
	return fmt.Sprintf("%02d:%02d", minute/60, minute%60)
}

// Explain is a short, plain description of the window, e.g.
// "usually 18:10–18:50 on weekdays, from 9 dinners".
func (w Window) Explain() string {
	span := Clock(w.Start) + "–" + Clock(w.End)
	noun := evidenceNoun(w.Activity, w.Slot, w.Samples)
	switch w.Basis {
	case BasisLearned:
		return fmt.Sprintf("usually %s on %ss, from %d %s", span, w.Group, w.Samples, noun)
	case BasisPooled:
		return fmt.Sprintf("usually %s, from %d %s across the week", span, w.Samples, noun)
	case BasisDerived:
		return fmt.Sprintf("%s, so %s is ready on time", span, w.Slot)
	default:
		return fmt.Sprintf("%s until I learn your %s %s", span, w.Group, evidenceNoun(w.Activity, w.Slot, 2))
	}
}

func evidenceNoun(activity Activity, slot string, count int) string {
	plural := count != 1
	switch activity {
	case Cook:
		if plural {
			return slot + " cooks"
		}
		return slot + " cook"
	case Prep:
		if plural {
			return "prep sessions"
		}
		return "prep session"
	default:
		if plural {
			return slot + "s"
		}
		return slot
	}
}
