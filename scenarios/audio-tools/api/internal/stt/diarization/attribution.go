package diarization

import (
	"fmt"
	"math"
	"sort"
)

const (
	minimumCompetingSpeakerWordCoverage  = 0.20
	maximumDiarizationTailOverrunSeconds = 0.02
)

func BoundTurns(duration float64, turns []Turn) ([]Turn, bool) {
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return nil, len(turns) > 0
	}
	valid := make([]Turn, 0, len(turns))
	incomplete := false
	for _, turn := range turns {
		if math.IsNaN(turn.Start) || math.IsInf(turn.Start, 0) ||
			math.IsNaN(turn.End) || math.IsInf(turn.End, 0) ||
			turn.Start < 0 || turn.End <= turn.Start || turn.Speaker < 1 || turn.Speaker > 8 ||
			turn.Start >= duration || turn.End > duration+maximumDiarizationTailOverrunSeconds {
			incomplete = true
			continue
		}
		if turn.End > duration {
			turn.End = duration
			incomplete = true
		}
		valid = append(valid, turn)
	}
	return valid, incomplete
}

func WordSpeaker(start, end float64, turns []Turn) string {
	return WordSpeakerWithConflicts(start, end, turns, ConcurrentIntervals(turns))
}

type ConcurrentInterval struct {
	start float64
	end   float64
}

type speakerIntervalEvent struct {
	position float64
	speaker  int
	delta    int
}

// concurrentSpeakerIntervals returns disjoint ranges where distinct speaker
// IDs are simultaneously active. One sweep per recording avoids comparing
// every turn pair for every word in a long transcript.
func ConcurrentIntervals(turns []Turn) []ConcurrentInterval {
	events := make([]speakerIntervalEvent, 0, len(turns)*2)
	for _, turn := range turns {
		if turn.Speaker < 1 || turn.End <= turn.Start {
			continue
		}
		events = append(events,
			speakerIntervalEvent{position: turn.Start, speaker: turn.Speaker, delta: 1},
			speakerIntervalEvent{position: turn.End, speaker: turn.Speaker, delta: -1},
		)
	}
	sort.Slice(events, func(i, j int) bool { return events[i].position < events[j].position })

	active := make(map[int]int)
	activeSpeakers := 0
	intervals := make([]ConcurrentInterval, 0)
	lastPosition := 0.0
	haveLast := false
	for i := 0; i < len(events); {
		position := events[i].position
		if haveLast && position > lastPosition && activeSpeakers >= 2 {
			if n := len(intervals); n > 0 && intervals[n-1].end == lastPosition {
				intervals[n-1].end = position
			} else {
				intervals = append(intervals, ConcurrentInterval{start: lastPosition, end: position})
			}
		}
		for i < len(events) && events[i].position == position {
			event := events[i]
			wasActive := active[event.speaker] > 0
			active[event.speaker] += event.delta
			isActive := active[event.speaker] > 0
			switch {
			case !wasActive && isActive:
				activeSpeakers++
			case wasActive && !isActive:
				activeSpeakers--
			}
			i++
		}
		lastPosition, haveLast = position, true
	}
	return intervals
}

func WordSpeakerWithConflicts(start, end float64, turns []Turn, concurrent []ConcurrentInterval) string {
	if end < start {
		return ""
	}
	if end == start {
		candidate := 0
		for _, turn := range turns {
			if turn.Start <= start && turn.End >= end {
				if candidate != 0 && candidate != turn.Speaker {
					return ""
				}
				candidate = turn.Speaker
			}
		}
		return SpeakerID(candidate)
	}
	bestOverlap := 0.0
	bestSpeaker := 0
	tied := false
	for _, turn := range turns {
		overlap := min(end, turn.End) - max(start, turn.Start)
		if overlap <= 0 {
			continue
		}
		switch {
		case overlap > bestOverlap+1e-6:
			bestOverlap, bestSpeaker, tied = overlap, turn.Speaker, false
		case math.Abs(overlap-bestOverlap) <= 1e-6 && turn.Speaker != bestSpeaker:
			tied = true
		}
	}
	if bestSpeaker == 0 || tied || bestOverlap/(end-start) < 0.5 {
		return ""
	}
	concurrentDuration := 0.0
	firstConcurrent := sort.Search(len(concurrent), func(i int) bool { return concurrent[i].end > start })
	for _, interval := range concurrent[firstConcurrent:] {
		if interval.start >= end {
			break
		}
		concurrentDuration += max(0.0, min(end, interval.end)-max(start, interval.start))
	}
	if concurrentDuration/(end-start)+1e-6 >= minimumCompetingSpeakerWordCoverage {
		return ""
	}
	return SpeakerID(bestSpeaker)
}

func SpeakerID(speaker int) string {
	if speaker < 1 || speaker > 8 {
		return ""
	}
	return fmt.Sprintf("speaker_%d", speaker)
}
