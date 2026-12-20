package timing

import (
	"math"
	"slices"
	"time"
)

const (
	minutesPerDay = 24 * 60
	// Records older than this no longer describe the current routine.
	lookbackDays = 120
	// The newest records per window are enough; older ones only slow change.
	maxSamples = 40
	// Fewer own records than this borrow the whole week's records.
	minOwnSamples = 3
	// Prior weight: after this many records the evidence counts as much as
	// the default.
	priorWeight = 4.0
	// The narrowest learned window is twice this.
	minHalfWidth = 15
	// Slack added around the observed middle half of the records.
	observedSlack = 10
	// Strength of a window with no evidence and the most any window reaches.
	defaultStrength = 0.15
	maxStrength     = 0.95
	// A spread this wide (minutes between the 25th and 75th percentile)
	// means the records show no usual time at all.
	noRoutineSpread = 240.0
	// Cook and prep windows with no records assume this much cooking time
	// before the meal when shown on their own.
	nominalReadyMinutes = 45
	// Derived windows are a little less certain than the meal they serve.
	derivedStrengthFactor = 0.8
	roundTo               = 5
)

type slotDefault struct {
	eat map[DayGroup][2]int
	// A log made on the meal's day inside this band is taken as the time
	// the meal was eaten; outside it the eaten time stays unknown.
	plausible [2]int
}

var slotOrder = []string{"breakfast", "lunch", "snack", "dinner"}

// Sensible starting windows before any records, by slot and weekday group.
var slotDefaults = map[string]slotDefault{
	"breakfast": {eat: map[DayGroup][2]int{Weekday: {7 * 60, 9 * 60}, Weekend: {8*60 + 30, 10*60 + 30}}, plausible: [2]int{4 * 60, 11*60 + 30}},
	"lunch":     {eat: map[DayGroup][2]int{Weekday: {12 * 60, 13*60 + 30}, Weekend: {12*60 + 30, 14 * 60}}, plausible: [2]int{10*60 + 30, 16 * 60}},
	"snack":     {eat: map[DayGroup][2]int{Weekday: {15 * 60, 16*60 + 30}, Weekend: {15 * 60, 16*60 + 30}}, plausible: [2]int{0, minutesPerDay - 1}},
	"dinner":    {eat: map[DayGroup][2]int{Weekday: {18 * 60, 19*60 + 30}, Weekend: {18 * 60, 19*60 + 30}}, plausible: [2]int{16 * 60, minutesPerDay - 1}},
}

// Profile holds one window per activity, slot and weekday group.
type Profile struct {
	windows map[Key]Window
}

// Learn builds a profile from observations recorded up to asOf (a local
// date). It is deterministic for the same inputs.
func Learn(observations []Observation, asOf string) Profile {
	end, err := time.Parse(time.DateOnly, asOf)
	if err != nil {
		end = time.Now().UTC()
	}
	start := end.AddDate(0, 0, -lookbackDays).Format(time.DateOnly)
	asOf = end.Format(time.DateOnly)

	type sample struct {
		date   string
		minute int
	}
	byKey := make(map[Key][]sample)
	pooled := make(map[Key][]sample)
	for _, item := range observations {
		slot := NormalizeSlot(item.Slot)
		if slot == "" || item.Minute < 0 || item.Minute >= minutesPerDay || item.Date < start || item.Date > asOf {
			continue
		}
		group, err := GroupOf(item.Date)
		if err != nil || !slices.Contains(Activities, item.Activity) {
			continue
		}
		value := sample{item.Date, item.Minute}
		byKey[Key{item.Activity, slot, group}] = append(byKey[Key{item.Activity, slot, group}], value)
		pooled[Key{Activity: item.Activity, Slot: slot}] = append(pooled[Key{Activity: item.Activity, Slot: slot}], value)
	}
	newest := func(values []sample) []int {
		values = slices.Clone(values)
		slices.SortStableFunc(values, func(a, b sample) int {
			if a.date != b.date {
				if a.date > b.date {
					return -1
				}
				return 1
			}
			return a.minute - b.minute
		})
		if len(values) > maxSamples {
			values = values[:maxSamples]
		}
		minutes := make([]int, len(values))
		for i, value := range values {
			minutes[i] = value.minute
		}
		return minutes
	}

	profile := Profile{windows: make(map[Key]Window)}
	for _, slot := range slotOrder {
		for _, group := range DayGroups {
			eatDefault := slotDefaults[slot].eat[group]
			for _, activity := range Activities {
				key := Key{activity, slot, group}
				own := newest(byKey[key])
				basis := BasisLearned
				evidence := own
				if len(own) < minOwnSamples {
					if all := newest(pooled[Key{Activity: activity, Slot: slot}]); len(all) > len(own) {
						evidence, basis = all, BasisPooled
					}
				}
				prior := eatDefault
				if activity != Eat {
					prior = [2]int{eatDefault[0] - nominalReadyMinutes, eatDefault[1] - nominalReadyMinutes}
				}
				if len(evidence) == 0 {
					window := Window{Key: key, Start: prior[0], End: prior[1], Strength: defaultStrength, Basis: BasisDefault}
					if activity != Eat {
						window.Basis = BasisDerived
					}
					profile.windows[key] = window
					continue
				}
				profile.windows[key] = fit(key, prior, evidence, basis)
			}
		}
	}
	// A cook or prep window with no records of its own follows what the
	// person's meal records show rather than the bare default.
	for key, window := range profile.windows {
		if key.Activity != Eat && window.Basis == BasisDerived {
			profile.windows[key] = derive(profile.windows[Key{Eat, key.Slot, key.Group}], key, nominalReadyMinutes)
		}
	}
	return profile
}

// fit blends the default with the records: the centre moves toward the
// median and the width shrinks toward the records' middle half as the count
// grows.
func fit(key Key, prior [2]int, minutes []int, basis Basis) Window {
	priorCentre := float64(prior[0]+prior[1]) / 2
	priorHalf := float64(prior[1]-prior[0]) / 2
	unwrapped := make([]float64, len(minutes))
	for i, minute := range minutes {
		value := float64(minute)
		// Keep a late dinner after midnight next to its evening neighbours.
		for value-priorCentre > minutesPerDay/2 {
			value -= minutesPerDay
		}
		for priorCentre-value > minutesPerDay/2 {
			value += minutesPerDay
		}
		unwrapped[i] = value
	}
	slices.Sort(unwrapped)
	median := percentile(unwrapped, 0.5)
	spread := percentile(unwrapped, 0.75) - percentile(unwrapped, 0.25)
	observedHalf := math.Max(minHalfWidth, spread/2+observedSlack)

	count := float64(len(minutes))
	weight := count / (count + priorWeight)
	centre := weight*median + (1-weight)*priorCentre
	half := weight*observedHalf + (1-weight)*priorHalf
	consistency := math.Min(1, math.Max(0.2, 1-spread/noRoutineSpread))
	strength := defaultStrength + (maxStrength-defaultStrength)*weight*consistency

	start, end := clampWindow(roundMinute(centre-half), roundMinute(centre+half))
	return Window{Key: key, Start: start, End: end, Strength: math.Round(strength*100) / 100, Samples: len(minutes), Basis: basis}
}

func derive(eat Window, key Key, readyMinutes int) Window {
	start, end := clampWindow(eat.Start-readyMinutes, eat.End-readyMinutes)
	return Window{Key: key, Start: start, End: end, Strength: math.Round(eat.Strength*derivedStrengthFactor*100) / 100, Samples: eat.Samples, Basis: BasisDerived}
}

// Windows returns every window in slot, group and activity order.
func (p Profile) Windows() []Window {
	result := make([]Window, 0, len(p.windows))
	for _, slot := range slotOrder {
		for _, group := range DayGroups {
			for _, activity := range Activities {
				if window, ok := p.windows[Key{activity, slot, group}]; ok {
					result = append(result, window)
				}
			}
		}
	}
	return result
}

// Window returns the learned window for a key. Unknown slots fall back to
// dinner's rhythm so an app-specific slot name still gets a sensible window.
func (p Profile) Window(key Key) Window {
	if window, ok := p.windows[key]; ok {
		return window
	}
	fallback := p.windows[Key{key.Activity, "dinner", key.Group}]
	fallback.Key = key
	return fallback
}

// Preferred returns the window to ask for when the person cooks or preps a
// meal on date that takes readyMinutes from start to table. Records of that
// activity win; without them the window ends when the meal's eating window
// does, so the food is ready in time.
func (p Profile) Preferred(activity Activity, slot, date string, readyMinutes int) Window {
	group, err := GroupOf(date)
	if err != nil {
		group = Weekday
	}
	if normalized := NormalizeSlot(slot); normalized != "" {
		slot = normalized
	}
	window := p.Window(Key{activity, slot, group})
	if activity == Eat || window.Basis != BasisDerived {
		return window
	}
	if readyMinutes < 0 {
		readyMinutes = nominalReadyMinutes
	}
	return derive(p.Window(Key{Eat, slot, group}), window.Key, readyMinutes)
}

// DefaultEatenMinute returns the local minute to record as the eaten time
// for a log made at loggedAt (with the device's offset) for a meal on
// mealDate. It answers only when the log was made that day inside the slot's
// plausible band; a log made later from memory keeps the time unknown.
func DefaultEatenMinute(slot, mealDate string, loggedAt time.Time) (int, bool) {
	if loggedAt.IsZero() || loggedAt.Format(time.DateOnly) != mealDate {
		return 0, false
	}
	band := [2]int{0, minutesPerDay - 1}
	if normalized := NormalizeSlot(slot); normalized != "" {
		band = slotDefaults[normalized].plausible
	}
	minute := loggedAt.Hour()*60 + loggedAt.Minute()
	if minute < band[0] || minute > band[1] {
		return 0, false
	}
	return minute, true
}

// ValidMinute reports whether minute is a local minute after midnight.
func ValidMinute(minute int) bool { return minute >= 0 && minute < minutesPerDay }

func percentile(sorted []float64, q float64) float64 {
	if len(sorted) == 1 {
		return sorted[0]
	}
	position := q * float64(len(sorted)-1)
	lower := int(math.Floor(position))
	upper := int(math.Ceil(position))
	return sorted[lower] + (sorted[upper]-sorted[lower])*(position-float64(lower))
}

func roundMinute(value float64) int {
	return int(math.Round(value/roundTo)) * roundTo
}

func clampWindow(start, end int) (int, int) {
	start = max(0, min(start, minutesPerDay-roundTo))
	end = max(start+roundTo, min(end, minutesPerDay-1))
	return start, end
}
