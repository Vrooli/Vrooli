// Package placement is Planner's one engine for finding time: interval
// algebra over a civil day and the deterministic placer that fits flexible
// work into the owner's free time. It is pure: callers build the days
// (working hours minus everything that needs the owner) and persist the
// result. Calendar's slot suggestions and previews use the same slot search.
package placement

import "sort"

// Interval is a half-open range of minutes after local midnight.
type Interval struct{ Start, End int }

// Minutes is the interval's length.
func (i Interval) Minutes() int { return i.End - i.Start }

// Merge sorts and joins overlapping or touching intervals, dropping empty ones.
func Merge(items []Interval) []Interval {
	items = append([]Interval(nil), items...)
	sort.Slice(items, func(i, j int) bool { return items[i].Start < items[j].Start })
	var merged []Interval
	for _, item := range items {
		if item.Start >= item.End {
			continue
		}
		if last := len(merged) - 1; last >= 0 && item.Start <= merged[last].End {
			merged[last].End = max(merged[last].End, item.End)
		} else {
			merged = append(merged, item)
		}
	}
	return merged
}

// Subtract removes every exclusion from the windows.
func Subtract(windows, exclusions []Interval) []Interval {
	exclusions = Merge(exclusions)
	var usable []Interval
	for _, window := range Merge(windows) {
		for _, exclusion := range exclusions {
			if exclusion.End <= window.Start {
				continue
			}
			if exclusion.Start >= window.End {
				break
			}
			if window.Start < exclusion.Start {
				usable = append(usable, Interval{window.Start, exclusion.Start})
			}
			window.Start = exclusion.End
		}
		if window.Start < window.End {
			usable = append(usable, window)
		}
	}
	return usable
}

// Intersect keeps the parts of items that fall inside the windows.
func Intersect(items, windows []Interval) []Interval {
	var out []Interval
	for _, item := range items {
		for _, window := range windows {
			if start, end := max(item.Start, window.Start), min(item.End, window.End); start < end {
				out = append(out, Interval{start, end})
			}
		}
	}
	return Merge(out)
}

// Overlaps reports whether [start, end) meets any item.
func Overlaps(items []Interval, start, end int) bool {
	for _, item := range items {
		if start < item.End && end > item.Start {
			return true
		}
	}
	return false
}

// UnionMinutes is the total length covered by the items.
func UnionMinutes(items []Interval) int {
	total := 0
	for _, item := range Merge(items) {
		total += item.Minutes()
	}
	return total
}

// Contains reports whether [start, end) lies inside one of the windows.
func Contains(windows []Interval, start, end int) bool {
	for _, window := range windows {
		if start >= window.Start && end <= window.End {
			return true
		}
	}
	return false
}

// FirstFit is the earliest start at or after earliest where minutes fit
// inside one free interval.
func FirstFit(free []Interval, earliest, minutes int) (int, bool) {
	for _, gap := range Merge(free) {
		if start := max(gap.Start, earliest); start+minutes <= gap.End {
			return start, true
		}
	}
	return 0, false
}

// FirstFitStepping is the first of from, from+step, from+2*step ... where
// minutes fit inside one free interval.
func FirstFitStepping(free []Interval, from, minutes, step int) (int, bool) {
	for start := from; start+minutes <= 1440; start += step {
		if Contains(free, start, start+minutes) {
			return start, true
		}
	}
	return 0, false
}
