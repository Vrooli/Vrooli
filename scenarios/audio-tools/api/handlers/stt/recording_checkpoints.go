package stt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/recordingjobs"
	"audio-tools/internal/stt/ingress"
	"github.com/google/uuid"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
	"google.golang.org/protobuf/proto"
)

var (
	errCheckpointSource = errors.New("decoded source does not match the saved checkpoint")
	errCheckpointTimes  = errors.New("transcription did not return valid window timings")
	errCheckpointWrite  = errors.New("transcript checkpoint persistence failed")
	errCheckpointSTT    = errors.New("local transcription failed")
)

func (h *connectHandler) transcribeCheckpointedRecording(ctx context.Context, work recordingjobs.Work, input *sttv1.TranscribeRequest) ([]byte, string) {
	source := bytes.NewReader(input.GetAudio())
	return h.transcribeCheckpointedSource(ctx, work, input, source, source, source.Size())
}

func (h *connectHandler) transcribeCheckpointedSource(ctx context.Context, work recordingjobs.Work, input *sttv1.TranscribeRequest, source io.Reader, indexed io.ReaderAt, size int64) ([]byte, string) {
	var output sttv1.TranscribeResponse
	cursor := work.Checkpoint.Samples
	if cursor > 0 && (len(work.Checkpoint.Result) == 0 || proto.Unmarshal(work.Checkpoint.Result, &output) != nil) {
		return nil, "invalid_transcript_checkpoint"
	}
	engine := h.deps.Engine
	if engine == nil {
		engine = audioformat.New()
	}
	codec, _ := audioformat.FromProto(input.GetFormat())
	if input.GetDenoiseEnabled() {
		enhanced, enhancedBytes, err := ingress.DenoiseRecordingSource(ctx, engine, codec, source, indexed, size)
		if err != nil {
			if errors.Is(err, audioformat.ErrFfmpegRequired) {
				return nil, "denoising_unavailable"
			}
			return nil, checkpointFailure(err)
		}
		defer func() {
			_ = enhanced.Close()
			_ = os.Remove(enhanced.Name())
		}()
		source, indexed, size, codec = enhanced, enhanced, enhancedBytes, audioformat.CodecPCMS16LE
	}
	var canonical *io.SectionReader
	// The durable transcript records the original media clock. Compare it
	// before seeking so an inconsistent or legacy checkpoint still passes
	// through the existing whole-source window checks.
	if cursor > 0 && output.GetDurationSeconds() == float64(cursor)/audioformat.CanonicalSampleRate {
		var err error
		canonical, err = audioformat.IndexedCanonicalPCM(codec, indexed, size)
		if err != nil {
			return nil, checkpointFailure(err)
		}
	}
	if canonical == nil && !codec.IsCanonicalPCM() {
		prepared, err := audioformat.PreparePCMDecodeSource(source, indexed, size)
		if err != nil {
			return nil, checkpointFailure(err)
		}
		source = prepared
	}
	var decoded int64
	visit := func(window recordingjobs.Window) error {
		decoded = window.EndSample
		if window.EndSample <= cursor {
			return nil
		}
		if window.StartSample != cursor {
			return errCheckpointSource
		}
		operationID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(work.ID+"/"+strconv.FormatInt(cursor, 10))).String()
		part, err := h.transcribeRecordingPart(ctx, &sttv1.TranscribeRequest{
			Audio: window.Audio, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
			Language: input.Language, InitialPrompt: input.InitialPrompt, SkipSpeakerVerification: input.SkipSpeakerVerification,
		}, work.ModelID, operationID)
		if err != nil {
			return errors.Join(errCheckpointSTT, err)
		}
		if err := mergeRecordingWindow(&output, part, window); err != nil {
			return err
		}
		result, err := proto.Marshal(&output)
		if err != nil {
			return errCheckpointTimes
		}
		if err := h.deps.RecordingJobs.Repository.SaveCheckpoint(ctx, work, recordingjobs.Checkpoint{Samples: window.EndSample, Result: result}, time.Now()); err != nil {
			return errCheckpointWrite
		}
		cursor = window.EndSample
		return nil
	}
	var err error
	if canonical == nil {
		err = recordingjobs.DecodeWindows(ctx, engine, codec, source, visit)
	} else {
		decoded = cursor
		err = recordingjobs.DecodeIndexedPCMWindows(ctx, engine, canonical, cursor, visit)
	}
	if err != nil {
		return nil, checkpointFailure(err)
	}
	if decoded == 0 || decoded != cursor {
		return nil, "invalid_transcript_checkpoint"
	}
	if input.GetDiarizeSpeakers() {
		if indexed == nil || size <= 0 {
			markDiarizationUnavailable(&output)
		} else {
			turns, diarizeErr := h.diarizeRecording(ctx, codec, io.NewSectionReader(indexed, 0, size), indexed, size)
			if diarizeErr != nil {
				markDiarizationUnavailable(&output)
			} else {
				attachDiarization(&output, turns)
			}
		}
	}
	result, err := proto.Marshal(&output)
	if err != nil {
		return nil, "invalid_transcript"
	}
	return result, ""
}

func checkpointFailure(err error) string {
	if errors.Is(err, errCheckpointSTT) {
		return recordingTranscriptionFailure(err)
	}
	switch err {
	case recordingjobs.ErrNoQuietBoundary:
		return "checkpoint_boundary_unavailable"
	case recordingjobs.ErrRecordingLength:
		return "recording_too_long"
	case audioformat.ErrSourceRequiresSeek:
		return "recording_source_requires_seek"
	case errCheckpointSource, errCheckpointTimes, recordingjobs.ErrCheckpointOffset:
		return "invalid_transcript_checkpoint"
	case errCheckpointWrite:
		return "checkpoint_save_failed"
	default:
		return "invalid_recording"
	}
}

func mergeRecordingWindow(out, part *sttv1.TranscribeResponse, window recordingjobs.Window) error {
	const rate = float64(audioformat.CanonicalSampleRate)
	text := strings.TrimSpace(part.GetText())
	if part.GetProviderId() != "" {
		if out.GetProviderId() != "" && (out.GetProviderId() != part.GetProviderId() || out.GetModelId() != part.GetModelId()) {
			return errCheckpointTimes
		}
		out.ProviderId, out.ModelId, out.ProviderTier = part.GetProviderId(), part.GetModelId(), part.GetProviderTier()
	}
	if out.GetPolicyDetails()["recording_word_timing"] != "unavailable" {
		start, duration := float64(window.StartSample)/rate, float64(window.EndSample-window.StartSample)/rate
		partial := part.GetPolicyDetails()["word_timing"] == "partial"
		times, ok := recordingWindowTimes(part, start, duration)
		if partial {
			times, ok = recordingWindowPartialTimes(part, start, duration)
		}
		if ok {
			if len(out.WordTimestamps) != 0 {
				// Keep the window boundary with the timed text. The caption
				// renderer distinguishes this from provider subword spacing.
				for _, word := range times {
					if checkpointLexemes(word.Word) != "" {
						word.Word = "\n" + word.Word
						break
					}
				}
			}
			out.WordTimestamps = append(out.WordTimestamps, times...)
			if partial {
				setRecordingPolicyDetail(out, "recording_word_timing", "partial")
			}
		} else {
			// The source position is independent of the provider's word timing.
			// Retain its transcript and suppress captions for the incomplete clock.
			out.WordTimestamps = nil
			setRecordingPolicyDetail(out, "recording_word_timing", "unavailable")
		}
	}
	mergeRecordingSpeakerDisposition(out, part, window.StartSample > 0)
	mergeRecordingWhisperIdentity(out, part, window)
	if out.GetDetectedLanguage() == "" {
		out.DetectedLanguage = part.GetDetectedLanguage()
	}
	if text != "" {
		if out.GetText() != "" {
			out.Text += "\n"
		}
		out.Text += text
	}
	out.Filtered = out.GetText() == "" && part.GetFiltered()
	out.FilterReason = ""
	if out.Filtered {
		out.FilterReason = part.GetFilterReason()
	}
	out.DurationSeconds = float64(window.EndSample) / rate
	out.LatencyMs += part.GetLatencyMs()
	return nil
}

func recordingWindowPartialTimes(part *sttv1.TranscribeResponse, start, duration float64) ([]*sttv1.WordTimestamp, bool) {
	words := make([]*sttv1.WordTimestamp, 0, len(part.GetWordTimestamps()))
	previousStart := 0.0
	for _, word := range part.GetWordTimestamps() {
		if word == nil || math.IsNaN(word.StartSeconds) || math.IsNaN(word.EndSeconds) ||
			word.StartSeconds < previousStart || word.EndSeconds < word.StartSeconds || word.EndSeconds > duration+0.02 {
			return nil, false
		}
		previousStart = word.StartSeconds
		word = proto.CloneOf(word)
		word.StartSeconds = start + min(word.StartSeconds, duration)
		word.EndSeconds = start + min(word.EndSeconds, duration)
		words = append(words, word)
	}
	return words, true
}

func setRecordingPolicyDetail(out *sttv1.TranscribeResponse, key, value string) {
	if out.PolicyDetails == nil {
		out.PolicyDetails = make(map[string]string)
	}
	out.PolicyDetails[key] = value
}

func mergeRecordingSpeakerDisposition(out, part *sttv1.TranscribeResponse, hasPrefix bool) {
	next := part.GetPolicyDetails()[speakerExtractionDispositionKey]
	if !hasPrefix {
		if next != "" {
			setRecordingPolicyDetail(out, speakerExtractionDispositionKey, next)
		}
		return
	}
	previous := out.GetPolicyDetails()[speakerExtractionDispositionKey]
	switch {
	case previous == next:
		return
	case previous == "" || next == "" || previous == "incomplete":
		// A prefix written by an older worker and a window with extraction
		// disabled both lack a per-window result. Avoid claiming full coverage.
		setRecordingPolicyDetail(out, speakerExtractionDispositionKey, "incomplete")
	default:
		setRecordingPolicyDetail(out, speakerExtractionDispositionKey, "mixed")
	}
}

func recordingWindowTimes(part *sttv1.TranscribeResponse, start, duration float64) ([]*sttv1.WordTimestamp, bool) {
	var timedText strings.Builder
	previousStart := 0.0
	words := make([]*sttv1.WordTimestamp, 0, len(part.GetWordTimestamps()))
	for _, word := range part.GetWordTimestamps() {
		if word == nil || math.IsNaN(word.StartSeconds) || math.IsNaN(word.EndSeconds) ||
			word.StartSeconds < previousStart || word.EndSeconds < word.StartSeconds || word.EndSeconds > duration+0.02 {
			return nil, false
		}
		previousStart = word.StartSeconds
		timedText.WriteString(word.GetWord())
		word = proto.CloneOf(word)
		word.StartSeconds = start + min(word.StartSeconds, duration)
		word.EndSeconds = start + min(word.EndSeconds, duration)
		words = append(words, word)
	}
	return words, checkpointLexemes(part.GetText()) == checkpointLexemes(timedText.String())
}

func checkpointLexemes(text string) string {
	// Match the caption export's NFKC, lowercase and L/M/N policy.
	text = cases.Lower(language.Und).String(norm.NFKC.String(text))
	return strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsMark(char) || unicode.IsNumber(char) {
			return char
		}
		return -1
	}, text)
}
