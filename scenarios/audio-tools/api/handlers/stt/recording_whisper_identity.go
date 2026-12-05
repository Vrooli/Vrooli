package stt

import (
	"encoding/hex"
	"encoding/json"

	"audio-tools/internal/recordingjobs"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
)

const (
	managedWhisperGenerationKey    = "managed_whisper_generation"
	managedWhisperModelDigestKey   = "managed_whisper_selected_model_sha256"
	managedWhisperRuntimeDigestKey = "managed_whisper_runtime_sha256"
	recordingWhisperIdentityKey    = "recording_whisper_identity"
	recordingWhisperSpansKey       = "recording_whisper_spans"
)

// recordingWhisperSpan binds proof to a half-open interval of canonical
// recording samples. Adjacent windows with the same proof share one span.
type recordingWhisperSpan struct {
	StartSample         int64  `json:"start_sample"`
	EndSample           int64  `json:"end_sample"`
	Generation          string `json:"generation"`
	SelectedModelSHA256 string `json:"selected_model_sha256"`
	RuntimeSHA256       string `json:"runtime_sha256"`
}

func (s recordingWhisperSpan) valid() bool {
	if s.StartSample < 0 || s.EndSample <= s.StartSample {
		return false
	}
	for _, value := range [...]string{s.Generation, s.SelectedModelSHA256, s.RuntimeSHA256} {
		if len(value) != 64 {
			return false
		}
		if _, err := hex.DecodeString(value); err != nil {
			return false
		}
	}
	return true
}

func (s recordingWhisperSpan) sameIdentity(other recordingWhisperSpan) bool {
	return s.Generation == other.Generation && s.SelectedModelSHA256 == other.SelectedModelSHA256 &&
		s.RuntimeSHA256 == other.RuntimeSHA256
}

func savedRecordingWhisperSpans(raw string, committedSamples int64) []recordingWhisperSpan {
	if raw == "" {
		return nil
	}
	var spans []recordingWhisperSpan
	if err := json.Unmarshal([]byte(raw), &spans); err != nil {
		return nil
	}
	var end int64
	for _, span := range spans {
		if !span.valid() || span.StartSample < end || span.EndSample > committedSamples {
			return nil
		}
		end = span.EndSample
	}
	return spans
}

func mergeRecordingWhisperIdentity(out, part *sttv1.TranscribeResponse, window recordingjobs.Window) {
	spans := savedRecordingWhisperSpans(out.GetPolicyDetails()[recordingWhisperSpansKey], window.StartSample)
	next := recordingWhisperSpan{
		StartSample: window.StartSample, EndSample: window.EndSample,
		Generation:          part.GetPolicyDetails()[managedWhisperGenerationKey],
		SelectedModelSHA256: part.GetPolicyDetails()[managedWhisperModelDigestKey],
		RuntimeSHA256:       part.GetPolicyDetails()[managedWhisperRuntimeDigestKey],
	}
	if part.GetProviderId() == "whisper-stt" && next.valid() {
		if last := len(spans) - 1; last >= 0 && spans[last].EndSample == next.StartSample && spans[last].sameIdentity(next) {
			spans[last].EndSample = next.EndSample
		} else {
			spans = append(spans, next)
		}
	}
	if len(spans) == 0 {
		delete(out.PolicyDetails, recordingWhisperIdentityKey)
		delete(out.PolicyDetails, recordingWhisperSpansKey)
		return
	}

	// Every gap represents source samples with no verified inference. Legacy
	// prefixes remain readable and cannot become verified after a resume.
	status := "verified"
	if len(spans) > 1 {
		status = "mixed"
	}
	var end int64
	for _, span := range spans {
		if span.StartSample != end {
			status = "incomplete"
		}
		end = span.EndSample
	}
	if end != window.EndSample {
		status = "incomplete"
	}
	data, _ := json.Marshal(spans) // spans contain only strings and integers
	setRecordingPolicyDetail(out, recordingWhisperIdentityKey, status)
	setRecordingPolicyDetail(out, recordingWhisperSpansKey, string(data))
}
