package stt

import sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"

// skipSpeakerVerification keeps every voice eligible when a caller asks for
// diarization. Target-speaker filtering and multi-speaker attribution are
// incompatible policies for the same transcription request.
func skipSpeakerVerification(request *sttv1.TranscribeRequest) bool {
	return request != nil && (request.GetSkipSpeakerVerification() || request.GetDiarizeSpeakers())
}

// recordingNeedsCheckpointing selects the local timed-transcription path for
// diarization, whose speaker turns must be joined to word timestamps.
func recordingNeedsCheckpointing(request *sttv1.TranscribeRequest, explicitlyCheckpointed bool, sealedUploadID string) bool {
	return explicitlyCheckpointed || sealedUploadID != "" || (request != nil && request.GetDiarizeSpeakers())
}
