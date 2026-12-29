package placement

import (
	"cmp"
	"slices"
)

// Day is one civil day of the planning horizon as the placer sees it.
type Day struct {
	// Date is YYYY-MM-DD in the owner's timezone; Weekday is ISO (Monday 1).
	Date    string
	Weekday int
	// Free is working time not taken by anything that needs the owner:
	// counted events, routines, blocks the owner placed and blocks already
	// under way. On today it starts no earlier than now.
	Free []Interval
	// Budget is how many minutes of needs-me work the day can still take
	// while keeping its reserve free.
	Budget int
}

// Window is a soft time-of-day preference.
type Window struct {
	// Weekdays are ISO weekdays; empty means every day.
	Weekdays               []int
	StartMinute, EndMinute int
	// Strength is 0 (barely) to 1 (strongly).
	Strength float64
}

func (w Window) on(weekday int) bool {
	return len(w.Weekdays) == 0 || slices.Contains(w.Weekdays, weekday)
}

// Block is one placed stretch of an item.
type Block struct {
	Date           string
	Start, Minutes int
}

func (b Block) end() int { return b.Start + b.Minutes }

// Item is flexible work: something that needs time and has no fixed start.
type Item struct {
	// ID is stable across runs; it orders equal-priority items.
	ID      string
	Minutes int
	// MinMinutes allows shortening in five-minute steps to meet a due date.
	MinMinutes int
	// Earliest and Due are YYYY-MM-DD; empty means unbounded.
	Earliest, Due string
	// NotBefore and NotAfter bound the time of day; both 0 means none.
	NotBefore, NotAfter int
	Preferred           []Window
	// NeedsMe items take the owner's attention: their blocks use the day's
	// budget and later items cannot overlap them.
	NeedsMe bool
	// Current is where the placer put the item last time, if anywhere.
	Current []Block
	// Order breaks priority ties (smaller first), typically creation order.
	Order int64
}

// Outcome is how an item fared.
type Outcome int

const (
	// Placed on or before its due day (or it has none).
	Placed Outcome = iota
	// Late: placed after its due day because nothing fit before it.
	Late
	// Unplaced: nothing fits in the horizon.
	Unplaced
)

// Result is where one item goes.
type Result struct {
	ID      string
	Blocks  []Block
	Outcome Outcome
	// Kept is true when the item stays exactly where it was.
	Kept bool
}

// Settings tune the search; the zero value uses the defaults.
type Settings struct {
	// Step is the start-time grid inside a gap (default 15 minutes); a gap's
	// own start is always a candidate.
	Step int
	// MinChunk is the shortest block a split item may use (default 30).
	MinChunk int
	// PreferenceDays is how many days later a fully preferred slot may be
	// than the earliest slot (scaled by strength; default 2).
	PreferenceDays float64
}

func (s Settings) withDefaults() Settings {
	if s.Step <= 0 {
		s.Step = 15
	}
	if s.MinChunk <= 0 {
		s.MinChunk = 30
	}
	if s.PreferenceDays <= 0 {
		s.PreferenceDays = 2
	}
	return s
}

// Place fits every item into the days, deterministically. Stability comes
// first: an item keeps its current blocks while they remain valid (inside
// free time, within its bounds, before its due day when it can be, and not
// overlapping a more urgent item's kept blocks). Only invalidated and new
// items move, in priority order: earliest due day first, then Order, then ID.
func Place(days []Day, items []Item, settings Settings) []Result {
	settings = settings.withDefaults()
	state := newHorizon(days)
	ordered := slices.Clone(items)
	slices.SortStableFunc(ordered, priority)
	results := make(map[string]Result, len(items))
	var moving []Item
	for _, item := range ordered {
		if item.Minutes <= 0 {
			results[item.ID] = Result{ID: item.ID, Outcome: Placed, Kept: len(item.Current) == 0}
			continue
		}
		if state.keeps(item, settings) {
			state.take(item, item.Current)
			results[item.ID] = Result{ID: item.ID, Blocks: slices.Clone(item.Current), Outcome: state.outcome(item, item.Current), Kept: true}
			continue
		}
		moving = append(moving, item)
	}
	for _, item := range moving {
		blocks, outcome := state.find(item, settings)
		if outcome != Unplaced {
			state.take(item, blocks)
		}
		results[item.ID] = Result{ID: item.ID, Blocks: blocks, Outcome: outcome, Kept: sameBlocks(blocks, item.Current)}
	}
	out := make([]Result, 0, len(items))
	for _, item := range items {
		out = append(out, results[item.ID])
	}
	return out
}

func priority(a, b Item) int {
	switch {
	case a.Due != "" && b.Due == "":
		return -1
	case a.Due == "" && b.Due != "":
		return 1
	}
	return cmp.Or(cmp.Compare(a.Due, b.Due), cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID))
}

func sameBlocks(a, b []Block) bool { return slices.Equal(a, b) }

// horizon is the days with what this run has taken so far.
type horizon struct {
	days  []Day
	index map[string]int
}

func newHorizon(days []Day) *horizon {
	h := &horizon{days: make([]Day, len(days)), index: make(map[string]int, len(days))}
	for i, day := range days {
		day.Free = Merge(day.Free)
		h.days[i] = day
		h.index[day.Date] = i
	}
	return h
}

// bounds are the item's hard time-of-day limits on any day.
func (item Item) bounds() Interval {
	if item.NotBefore == 0 && item.NotAfter == 0 {
		return Interval{0, 1440}
	}
	end := item.NotAfter
	if end <= 0 {
		end = 1440
	}
	return Interval{item.NotBefore, end}
}

// usable is the part of the day's free time an item may use.
func (h *horizon) usable(day Day, item Item) []Interval {
	return Intersect(day.Free, []Interval{item.bounds()})
}

func (h *horizon) allowedOn(item Item, date string) bool {
	return item.Earliest == "" || date >= item.Earliest
}

// keeps reports whether the item's current blocks are all still valid.
func (h *horizon) keeps(item Item, settings Settings) bool {
	if len(item.Current) == 0 {
		return false
	}
	total := 0
	budget := map[string]int{}
	for _, block := range item.Current {
		i, ok := h.index[block.Date]
		if !ok || !h.allowedOn(item, block.Date) {
			return false
		}
		day := h.days[i]
		if !Contains(h.usable(day, item), block.Start, block.end()) {
			return false
		}
		budget[block.Date] += block.Minutes
		if item.NeedsMe && budget[block.Date] > day.Budget {
			return false
		}
		total += block.Minutes
	}
	if total != item.Minutes {
		return false
	}
	// A late item moves as soon as something before its due day opens up.
	if h.outcome(item, item.Current) == Late {
		if _, outcome := h.find(item, settings); outcome == Placed {
			return false
		}
	}
	return true
}

func (h *horizon) outcome(item Item, blocks []Block) Outcome {
	if len(blocks) == 0 {
		return Unplaced
	}
	if item.Due != "" && blocks[len(blocks)-1].Date > item.Due {
		return Late
	}
	return Placed
}

// take removes the blocks from the free time later items see. Blocks that
// do not need the owner take nothing.
func (h *horizon) take(item Item, blocks []Block) {
	if !item.NeedsMe {
		return
	}
	for _, block := range blocks {
		i, ok := h.index[block.Date]
		if !ok {
			continue
		}
		h.days[i].Free = Subtract(h.days[i].Free, []Interval{{block.Start, block.end()}})
		h.days[i].Budget -= block.Minutes
	}
}

// candidate is one possible single-block slot.
type candidate struct {
	day   int
	start int
	fit   float64
	cost  float64
}

// find chooses the item's blocks: the best single slot on or before its due
// day, else split across the earliest gaps before it, else the same after
// the due day (Late), else Unplaced.
func (h *horizon) find(item Item, settings Settings) ([]Block, Outcome) {
	dueIndex := len(h.days) - 1
	if item.Due != "" {
		dueIndex = -1
		for i, day := range h.days {
			if day.Date <= item.Due {
				dueIndex = i
			}
		}
	}
	for _, span := range [][2]int{{0, dueIndex}, {dueIndex + 1, len(h.days) - 1}} {
		if span[0] > span[1] {
			continue
		}
		if slot, ok := h.bestSlot(item, settings, span[0], span[1]); ok {
			blocks := []Block{{Date: h.days[slot.day].Date, Start: slot.start, Minutes: item.Minutes}}
			return blocks, h.outcome(item, blocks)
		}
		if span[1] == dueIndex && item.Due != "" && item.MinMinutes > 0 {
			short := item
			for short.Minutes = (item.Minutes - 1) / 5 * 5; short.Minutes >= item.MinMinutes; short.Minutes -= 5 {
				if slot, ok := h.bestSlot(short, settings, span[0], span[1]); ok {
					return []Block{{Date: h.days[slot.day].Date, Start: slot.start, Minutes: short.Minutes}}, Placed
				}
			}
		}
		if blocks, ok := h.split(item, settings, span[0], span[1]); ok {
			return blocks, h.outcome(item, blocks)
		}
	}
	return nil, Unplaced
}

// bestSlot ranks every single-block start between the two day indexes by
// cost: days from the first usable day, less a discount for preferred time.
func (h *horizon) bestSlot(item Item, settings Settings, from, to int) (candidate, bool) {
	var best candidate
	found := false
	firstDay := -1
	for i := from; i <= to; i++ {
		day := h.days[i]
		if !h.allowedOn(item, day.Date) || item.NeedsMe && day.Budget < item.Minutes {
			continue
		}
		for _, start := range h.starts(day, item, settings) {
			if firstDay < 0 {
				firstDay = i
			}
			fit := preferenceFit(item.Preferred, day.Weekday, start, start+item.Minutes)
			c := candidate{day: i, start: start, fit: fit, cost: float64(i-firstDay) - fit*settings.PreferenceDays}
			if !found || c.cost < best.cost || c.cost == best.cost && (c.day < best.day || c.day == best.day && c.start < best.start) {
				best, found = c, true
			}
		}
		// A later day can only win through preference; stop once it cannot.
		if found && float64(i+1-firstDay)-settings.PreferenceDays >= best.cost {
			break
		}
	}
	return best, found
}

// starts lists the item's candidate starts on a day: each gap's start, the
// step grid inside it, and the start of each preferred window.
func (h *horizon) starts(day Day, item Item, settings Settings) []int {
	var out []int
	for _, gap := range h.usable(day, item) {
		if gap.Minutes() < item.Minutes {
			continue
		}
		last := gap.End - item.Minutes
		add := func(start int) {
			if start >= gap.Start && start <= last && !slices.Contains(out, start) {
				out = append(out, start)
			}
		}
		add(gap.Start)
		for start := (gap.Start/settings.Step + 1) * settings.Step; start <= last; start += settings.Step {
			add(start)
		}
		for _, window := range item.Preferred {
			if window.on(day.Weekday) {
				add(window.StartMinute)
				add(window.EndMinute - item.Minutes)
			}
		}
	}
	slices.Sort(out)
	return out
}

// preferenceFit is the strongest share of the block inside a preferred
// window, weighted by the window's strength.
func preferenceFit(windows []Window, weekday, start, end int) float64 {
	best := 0.0
	for _, window := range windows {
		if !window.on(weekday) {
			continue
		}
		inside := min(end, window.EndMinute) - max(start, window.StartMinute)
		if inside <= 0 {
			continue
		}
		strength := window.Strength
		if strength <= 0 {
			strength = 0.5
		}
		best = max(best, min(strength, 1)*float64(inside)/float64(end-start))
	}
	return best
}

// split places an item too long for any one gap across the earliest gaps,
// each block at least MinChunk minutes (or what is left).
func (h *horizon) split(item Item, settings Settings, from, to int) ([]Block, bool) {
	left := item.Minutes
	var blocks []Block
	for i := from; i <= to && left > 0; i++ {
		day := h.days[i]
		if !h.allowedOn(item, day.Date) {
			continue
		}
		budget := day.Budget
		for _, gap := range h.usable(day, item) {
			size := min(gap.Minutes(), left)
			if item.NeedsMe {
				size = min(size, budget)
			}
			if size < min(settings.MinChunk, left) {
				continue
			}
			blocks = append(blocks, Block{Date: day.Date, Start: gap.Start, Minutes: size})
			left -= size
			budget -= size
			if left == 0 {
				break
			}
		}
	}
	return blocks, left == 0 && len(blocks) > 1
}
