package audiotools

import (
	"testing"

	"github.com/stretchr/testify/require"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
)

func TestPublishedFeatureSlugs(t *testing.T) {
	require.Equal(t, []string{
		"audio-provider-routing",
		"tts-cache",
		"tts-paragraph-split",
		"tts-summarization",
		"voice-enrollment",
		"voice-input",
		"voice-output",
		"voice-speaker-verification",
		"voice-streaming",
	}, AllFeatureSlugs())
	require.Equal(t, "voice-streaming", FeatureSlug(commonv1.AudioToolsFeature_AUDIO_TOOLS_FEATURE_VOICE_STREAMING))
	require.Empty(t, FeatureSlug(commonv1.AudioToolsFeature_AUDIO_TOOLS_FEATURE_UNSPECIFIED))
	require.Empty(t, FeatureSlug(commonv1.AudioToolsFeature(1000)))
}
