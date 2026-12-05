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
	sorted := append([]diarization.Turn(nil), turns...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].Start == sorted[j].Start {
			return sorted[i].Speaker < sorted[j].Speaker
		}
		return sorted[i].Start < sorted[j].Start
	})
	result.DiarizationTurns = make([]*sttv1.DiarizationTurn, 0, len(sorted))
	for _, turn := range sorted {
		result.DiarizationTurns = append(result.DiarizationTurns, &sttv1.DiarizationTurn{
			SpeakerId: speakerID(turn.Speaker), StartSeconds: turn.Start, EndSeconds: turn.End,
		})
	}
	for _, word := range result.WordTimestamps {
		if word != nil {
			word.SpeakerId = diarizedWordSpeaker(word.StartSeconds, word.EndSeconds, sorted)
		}
	}
	setRecordingPolicyDetail(result, diarizationOutcomeKey, diarizationAvailable)
	setRecordingPolicyDetail(result, "recording_speaker_attribution", wordAttributionState(result.WordTimestamps))
}

func wordAttributionState(words []*sttv1.WordTimestamp) string {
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
	return speakerID(bestSpeaker)
}

func speakerID(speaker int) string {
	if speaker < 1 || speaker > 8 {
		return ""
	}
	return fmt.Sprintf("speaker_%d", speaker)
}
