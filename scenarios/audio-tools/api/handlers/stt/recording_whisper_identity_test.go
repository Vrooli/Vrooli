package stt

import (
	"strings"
	"testing"

	"audio-tools/internal/recordingjobs"
	"github.com/stretchr/testify/require"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	"google.golang.org/protobuf/proto"
)

func TestRecordingWhisperIdentitySurvivesCheckpointAndGenerationChange(t *testing.T) {
	first := strings.Repeat("a", 64)
	replacement := strings.Repeat("b", 64)
	model := strings.Repeat("c", 64)
	runtime := strings.Repeat("d", 64)
	for _, tc := range []struct {
		name        string
		generations []string
		status      string
		spans       []recordingWhisperSpan
	}{
		{
			name: "same generation coalesces", generations: []string{first, first}, status: "verified",
			spans: []recordingWhisperSpan{{0, 1920000, first, model, runtime}},
		},
		{
			name: "replacement keeps both identities", generations: []string{first, replacement}, status: "mixed",
			spans: []recordingWhisperSpan{{0, 960000, first, model, runtime}, {960000, 1920000, replacement, model, runtime}},
		},
		{
			name: "legacy prefix stays unknown", generations: []string{"", replacement}, status: "incomplete",
			spans: []recordingWhisperSpan{{960000, 1920000, replacement, model, runtime}},
		},
		{
			name: "legacy continuation keeps original proof", generations: []string{first, ""}, status: "incomplete",
			spans: []recordingWhisperSpan{{0, 960000, first, model, runtime}},
		},
		{
			name: "legacy gap remains unverified even after current proof resumes", generations: []string{first, "", first}, status: "incomplete",
			spans: []recordingWhisperSpan{{0, 960000, first, model, runtime}, {1920000, 2880000, first, model, runtime}},
		},
		{name: "unmanaged keeps compatibility", generations: []string{"", ""}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			output := &sttv1.TranscribeResponse{}
			for i, generation := range tc.generations {
				part := &sttv1.TranscribeResponse{Text: "accepted speech", ProviderId: "whisper-stt", ModelId: "whisper-small"}
				if generation != "" {
					part.PolicyDetails = map[string]string{
						managedWhisperGenerationKey: generation, managedWhisperModelDigestKey: model, managedWhisperRuntimeDigestKey: runtime,
					}
				}
				window := recordingjobs.Window{StartSample: int64(i) * 960000, EndSample: int64(i+1) * 960000}
				require.NoError(t, mergeRecordingWindow(output, part, window))
				saved, err := proto.Marshal(output)
				require.NoError(t, err)
				output = &sttv1.TranscribeResponse{}
				require.NoError(t, proto.Unmarshal(saved, output))
			}
			details := output.GetPolicyDetails()
			require.Equal(t, tc.status, details[recordingWhisperIdentityKey])
			require.Equal(t, tc.spans, savedRecordingWhisperSpans(details[recordingWhisperSpansKey], int64(len(tc.generations))*960000))
			require.NotContains(t, details, managedWhisperGenerationKey)
			require.Equal(t, len(tc.generations), strings.Count(output.GetText(), "accepted speech"))
		})
	}
}
