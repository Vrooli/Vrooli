package stt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"audio-tools/internal/audioformat"
	"audio-tools/internal/recordingjobs"
	"github.com/google/uuid"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/proto"
)

var (
	errCheckpointSource = errors.New("decoded source does not match the saved checkpoint")
	errCheckpointTimes  = errors.New("transcription did not return valid window timings")
	errCheckpointWrite  = errors.New("transcript checkpoint persistence failed")
	errCheckpointSTT    = errors.New("local transcription failed")
)

func (h *connectHandler) transcribeCheckpointedRecording(ctx context.Context, work recordingjobs.Work, input *sttv1.TranscribeRequest) ([]byte, string) {
	return h.transcribeCheckpointedSource(ctx, work, input, bytes.NewReader(input.GetAudio()))
}

func (h *connectHandler) transcribeCheckpointedSource(ctx context.Context, work recordingjobs.Work, input *sttv1.TranscribeRequest, source io.Reader) ([]byte, string) {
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
	var decoded int64
	err := recordingjobs.DecodeWindows(ctx, engine, codec, source, func(window recordingjobs.Window) error {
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
			return errCheckpointSTT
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
	})
	if err != nil {
		switch err {
		case recordingjobs.ErrNoQuietBoundary:
			return nil, "checkpoint_boundary_unavailable"
		case recordingjobs.ErrRecordingLength:
			return nil, "recording_too_long"
		case errCheckpointSource, errCheckpointTimes:
			return nil, "invalid_transcript_checkpoint"
		case errCheckpointWrite:
			return nil, "checkpoint_save_failed"
		case errCheckpointSTT:
			return nil, "local_transcription_failed"
		default:
			return nil, "invalid_recording"
		}
	}
	if decoded == 0 || decoded != cursor {
		return nil, "invalid_transcript_checkpoint"
	}
	result, err := proto.Marshal(&output)
	if err != nil {
		return nil, "invalid_transcript"
	}
	return result, ""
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
		times, ok := recordingWindowTimes(part, float64(window.StartSample)/rate, float64(window.EndSample-window.StartSample)/rate)
		if ok {
			out.WordTimestamps = append(out.WordTimestamps, times...)
		} else {
			// The source position is independent of the provider's word timing.
			// Retain its transcript and suppress captions for the incomplete clock.
			out.WordTimestamps = nil
			out.PolicyDetails = map[string]string{"recording_word_timing": "unavailable"}
		}
	}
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
	return strings.Map(func(char rune) rune {
		if unicode.IsLetter(char) || unicode.IsNumber(char) {
			return unicode.ToLower(char)
		}
		return -1
	}, text)
}
