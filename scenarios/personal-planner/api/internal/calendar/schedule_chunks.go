package calendar

import (
	"fmt"
	"personal-planner/internal/placement"
	"sort"
	"time"
)

const maximumProposedSessionMinutes = 480

// planWorkPolicy finds legal reservations for the current item in the shared
// horizon. Only placed effort changes the draft, and setup never counts as work.
func planWorkPolicy(horizon []proposalHorizonDay, item ProposedPlacement, requested, remaining int, release time.Time, rules sessionRules) []ProposedPlacement {
	if remaining <= 0 {
		item.Reason = "There is no unassigned effort with a known estimate."
		return []ProposedPlacement{item}
	}
	if !rules.split && remaining > rules.maximum {
		item.Reason = fmt.Sprintf("%d work minutes must stay together but exceed the %d-minute session maximum.", remaining, rules.maximum)
		return []ProposedPlacement{item}
	}
	if remaining < rules.minimum && !rules.shortFinal {
		item.Reason = fmt.Sprintf("%d work minutes remain, below the %d-minute minimum. A shorter final session is disabled.", remaining, rules.minimum)
		return []ProposedPlacement{item}
	}
	minimum := rules.minimum
	if !rules.split {
		minimum = remaining
	}
	longest := 0
	var placements []ProposedPlacement
	for index := range horizon {
		day := &horizon[index]
		start := 0
		if index == 0 {
			start = requested
		}
		start = sessionReleaseStart(*day, start, release)
		free := sessionWindows(*day, start)
		for _, slot := range free {
			longest = max(longest, slot.End-slot.Start)
		}
		chunks, work := choosePolicyChunks(free, day.freeMinutes, remaining, minimum, rules, !rules.shortFinal && index+1 < len(horizon))
		for _, chunk := range chunks {
			placements = append(placements, bookPolicyChunk(day, item, chunk, rules.setup))
		}
		remaining -= work
		if remaining == 0 {
			return placements
		}
	}
	if !rules.split {
		item.Reason = fmt.Sprintf("%d work minutes must stay in one session with %d minutes of setup. The longest usable interval is %d minutes.", minimum, rules.setup, longest)
	} else {
		item.Reason = fmt.Sprintf("%d work minutes remain unplaced. Minimum chunk: %d minutes, with %d minutes of setup per session. The longest usable interval is %d minutes.", remaining, minimum, rules.setup, longest)
	}
	return append(placements, item)
}

func sessionReleaseStart(day proposalHorizonDay, start int, release time.Time) int {
	if release.IsZero() {
		return start
	}
	localRelease := release.In(day.schedule.location)
	releaseDate := localRelease.Format(civilDayLayout)
	if releaseDate > day.date {
		return 1440
	}
	if releaseDate == day.date {
		start = max(start, localRelease.Hour()*60+localRelease.Minute())
	}
	for start < 1440 && placementInstant(day.date, start, day.schedule.location).Before(release) {
		start++
	}
	return start
}

func sessionWindows(day proposalHorizonDay, start int) []capacityInterval {
	return placement.Subtract(day.schedule.windows, append(append([]capacityInterval(nil), day.schedule.occupied...), capacityInterval{Start: 0, End: start}))
}

func bookPolicyChunk(day *proposalHorizonDay, item ProposedPlacement, chunk capacityInterval, setup int) ProposedPlacement {
	duration := chunk.End - chunk.Start
	item.State, item.LocalDate, item.StartMinutes = "feasible", day.date, chunk.Start
	item.DurationMinutes, item.SetupMinutes = duration, setup
	day.schedule.reserve(Allocation{StartMinutes: chunk.Start, DurationMinutes: duration, SetupMinutes: setup})
	day.freeMinutes -= duration + setup
	return item
}

func choosePolicyChunks(free []capacityInterval, budget, remaining, minimum int, rules sessionRules, laterDay bool) ([]capacityInterval, int) {
	// A preferred length can create extra setup. Keep it when it covers at
	// least as much work as the wider legal sessions.
	chunks, effort := chooseDayChunks(sessionCandidates(free, minimum, rules.maximum, rules.setup), budget, remaining, minimum, rules.setup, laterDay)
	chunks, effort = addShortFinal(free, chunks, effort, budget, remaining, rules)
	preferred := min(rules.maximum, max(minimum, rules.preferred))
	if rules.split && rules.preferred > 0 && preferred < rules.maximum {
		firstChoice, preferredEffort := chooseDayChunks(sessionCandidates(free, minimum, preferred, rules.setup), budget, remaining, minimum, rules.setup, laterDay)
		firstChoice, preferredEffort = addShortFinal(free, firstChoice, preferredEffort, budget, remaining, rules)
		if preferredEffort >= effort {
			return firstChoice, preferredEffort
		}
	}
	return chunks, effort
}

func addShortFinal(free, chunks []capacityInterval, effort, budget, remaining int, rules sessionRules) ([]capacityInterval, int) {
	left := remaining - effort
	if !rules.shortFinal || left <= 0 || left >= rules.minimum || budget-effort-len(chunks)*rules.setup < left+rules.setup {
		return chunks, effort
	}
	earliest := 0
	if len(chunks) > 0 {
		earliest = chunks[len(chunks)-1].End + rules.setup
	}
	for _, slot := range free {
		start := max(earliest, slot.Start)
		if slot.End-start >= left+rules.setup {
			return append(chunks, capacityInterval{Start: start, End: start + left}), remaining
		}
	}
	return chunks, effort
}

// Partition long windows so a split task can have more than one session in
// the same usable interval. A legal tail borrows work minutes from the prior
// slot when filling that slot would leave too little room for another setup.
func sessionCandidates(free []capacityInterval, minimum, maximum, setup int) []capacityInterval {
	var candidates []capacityInterval
	for _, slot := range free {
		for start := slot.Start; slot.End-start >= minimum+setup && maximum >= minimum; {
			work := min(maximum, slot.End-start-setup)
			if tail := slot.End - start - work - setup; tail > 0 && tail < minimum+setup && work+tail >= 2*minimum+setup {
				work -= minimum + setup - tail
			}
			candidates = append(candidates, capacityInterval{Start: start, End: start + work + setup})
			start += work + setup
		}
	}
	return candidates
}

// Each chosen interval receives the minimum before extra effort is distributed.
func chooseDayChunks(candidates []capacityInterval, budget, remaining, minimum, setup int, laterDay bool) ([]capacityInterval, int) {
	if remaining < minimum || budget < minimum+setup {
		return nil, 0
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		return candidates[i].End-candidates[i].Start > candidates[j].End-candidates[j].Start
	})
	count, effort, supply := 0, 0, 0
	for index, slot := range candidates {
		n := index + 1
		if n > budget/(minimum+setup) || n > remaining/minimum {
			break
		}
		supply += slot.End - slot.Start - setup
		possible := min(supply, budget-n*setup, remaining)
		if left := remaining - possible; laterDay && left > 0 && left < minimum && remaining-minimum >= n*minimum {
			possible = remaining - minimum
		}
		if possible > effort {
			count, effort = n, possible
		}
		if possible == remaining {
			break
		}
	}
	chunks := candidates[:count]
	sort.Slice(chunks, func(i, j int) bool { return chunks[i].Start < chunks[j].Start })
	extra := effort - count*minimum
	for index, slot := range chunks {
		topUp := min(extra, slot.End-slot.Start-setup-minimum)
		chunks[index].End = slot.Start + minimum + topUp
		extra -= topUp
	}
	return chunks, effort
}
