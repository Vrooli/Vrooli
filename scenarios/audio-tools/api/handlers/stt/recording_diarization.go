package stt

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"sort"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/stt/diarization"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

const (
	diarizationOutcomeKey  = "speaker_diarization"
	diarizationUnavailable = "unavailable"
	diarizationAvailable   = "available"
	diarizationPartial     = "partial"
	diarizationTurnsOnly   = "turns_only"

	// Treat a word as ambiguous when a concurrent, distinct speaker turn
	// overlaps at least one fifth of its interval. Smaller overlaps can come
	// from turn-boundary jitter and do not outweigh a strong primary overlap.
	minimumCompetingSpeakerWordCoverage = 0.20
	// Diarization models can round a final frame slightly past the source end.
	// Permit and clamp at most 20 ms; longer intervals are withheld.
	maximumDiarizationTailOverrunSeconds = 0.02
)

func (h *connectHandler) diarizeRecording(ctx context.Context, codec audioformat.Codec, source io.Reader, indexed io.ReaderAt, size int64) ([]diarization.Turn, error) {
	if h.deps.Diarization == nil || source == nil || indexed == nil || size <= 0 {
		return nil, diarization.ErrUnavailable
	}
	if codec == audioformat.CodecWAV {
		return h.deps.Diarization.Diarize(ctx, io.NewSectionReader(indexed, 0, size), "recording.wav")
	}

	spool, err := os.CreateTemp("", "audio-tools-diarization-*.pcm")
	if err != nil {
		return nil, fmt.Errorf("create diarization audio spool: %w", err)
	}
	defer func() {
		_ = spool.Close()
		_ = os.Remove(spool.Name())
	}()

	prepared, err := audioformat.PreparePCMDecodeSource(source, indexed, size)
	if err != nil {
		return nil, err
	}
	engine := h.deps.Engine
	if engine == nil {
		engine = audioformat.New()
	}
	var dataBytes int64
	err = recordingjobs.DecodeWindows(ctx, engine, codec, prepared, func(window recordingjobs.Window) error {
		if len(window.Audio) == 0 || int64(len(window.Audio))%audioformat.CanonicalBytesPerSample != 0 {
			return errors.New("diarization decoder produced invalid canonical PCM")
		}
		written, err := spool.Write(window.Audio)
		dataBytes += int64(written)
		if err != nil {
			return err
		}
		if written != len(window.Audio) {
			return io.ErrShortWrite
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("normalize recording for speaker diarization: %w", err)
	}
	if dataBytes == 0 {
		return nil, errors.New("diarization decoder produced empty audio")
	}
	header, err := audioformat.WAVHeaderForCanonicalPCM(dataBytes)
	if err != nil {
		return nil, err
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	wav := io.MultiReader(bytes.NewReader(header), io.NewSectionReader(spool, 0, dataBytes))
	return h.deps.Diarization.Diarize(ctx, wav, "recording.wav")
}

func attachDiarization(result *sttv1.TranscribeResponse, turns []diarization.Turn) {
	if result == nil {
		return
	}
	sorted, incomplete := boundDiarizationTurns(result.GetDurationSeconds(), turns)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Start == sorted[j].Start {
			return sorted[i].Speaker < sorted[j].Speaker
		}
		return sorted[i].Start < sorted[j].Start
	})
	concurrent := concurrentSpeakerIntervals(sorted)
	result.DiarizationTurns = make([]*sttv1.DiarizationTurn, 0, len(sorted))
	for _, turn := range sorted {
		result.DiarizationTurns = append(result.DiarizationTurns, &sttv1.DiarizationTurn{
			SpeakerId: speakerID(turn.Speaker), StartSeconds: turn.Start, EndSeconds: turn.End,
		})
	}
	for _, word := range result.WordTimestamps {
		if word != nil {
			word.SpeakerId = diarizedWordSpeakerWithConflicts(word.StartSeconds, word.EndSeconds, sorted, concurrent)
		}
	}
	outcome := diarizationAvailable
	if incomplete {
		outcome = diarizationPartial
	}
	setRecordingPolicyDetail(result, diarizationOutcomeKey, outcome)
	setRecordingPolicyDetail(result, "recording_speaker_attribution", wordAttributionState(result.WordTimestamps, len(sorted) > 0))
}

func boundDiarizationTurns(duration float64, turns []diarization.Turn) ([]diarization.Turn, bool) {
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return nil, len(turns) > 0
	}
	valid := make([]diarization.Turn, 0, len(turns))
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

func wordAttributionState(words []*sttv1.WordTimestamp, hasTurns bool) string {
	if !hasTurns {
		return diarizationUnavailable
	}
	count, attributed := 0, 0
	for _, word := range words {
		if word == nil {
			continue
		}
		count++
		if word.GetSpeakerId() != "" {
			attributed++
		}
	}
	switch {
	case count == 0:
		return diarizationTurnsOnly
	case attributed == 0:
		return diarizationTurnsOnly
	case attributed < count:
		return diarizationPartial
	default:
		return diarizationAvailable
	}
}

func markDiarizationUnavailable(result *sttv1.TranscribeResponse) {
	if result == nil {
		return
	}
	setRecordingPolicyDetail(result, diarizationOutcomeKey, diarizationUnavailable)
	setRecordingPolicyDetail(result, "recording_speaker_attribution", diarizationUnavailable)
}

func diarizedWordSpeaker(start, end float64, turns []diarization.Turn) string {
	return diarizedWordSpeakerWithConflicts(start, end, turns, concurrentSpeakerIntervals(turns))
}

type speakerInterval struct {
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
func concurrentSpeakerIntervals(turns []diarization.Turn) []speakerInterval {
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
	intervals := make([]speakerInterval, 0)
	lastPosition := 0.0
	haveLast := false
	for i := 0; i < len(events); {
		position := events[i].position
		if haveLast && position > lastPosition && activeSpeakers >= 2 {
			if n := len(intervals); n > 0 && intervals[n-1].end == lastPosition {
				intervals[n-1].end = position
			} else {
				intervals = append(intervals, speakerInterval{start: lastPosition, end: position})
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

func diarizedWordSpeakerWithConflicts(start, end float64, turns []diarization.Turn, concurrent []speakerInterval) string {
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
		return speakerID(candidate)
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
	return speakerID(bestSpeaker)
}

func speakerID(speaker int) string {
	if speaker < 1 || speaker > 8 {
		return ""
	}
	return fmt.Sprintf("speaker_%d", speaker)
}
