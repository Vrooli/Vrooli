package catalog_test

import (
	"audio-tools/internal/catalog"
	"testing"

	"github.com/stretchr/testify/require"

	"audio-tools/internal/stt/egress"
	"audio-tools/testsupport/stt/egress/mocks"
)

// stageNames builds a gate from the derived stages and returns the ordered
// stage names — the observable shape of the manifest-driven derivation.
func stageNames(stages []egress.Stage) []string {
	return egress.NewGate(stages...).Stages()
}

func TestEgressStages_ManifestDrivenStageSet(t *testing.T) {
	reg := catalog.DefaultEngines() // whisper-local (confidence signals) + kyutai (none)
	iso := &mocks.FakeSpeakerIsolation{}

	// Whisper: text (hallucination) + signal (confidence) + audio (speaker).
	whisper := stageNames(egress.Stages(reg, "whisper-local", egress.EgressParams{
		HallucinationFilterEnabled: true,
		IsHallucination:            func(string) bool { return false },
		SpeakerIsolation:           iso,
	}))
	require.Equal(t, []string{"hallucination", "confidence", "speaker"}, whisper)

	// Kyutai declares no confidence signals -> signal-domain stage is skipped.
	kyutai := stageNames(egress.Stages(reg, "kyutai", egress.EgressParams{
		HallucinationFilterEnabled: true,
		IsHallucination:            func(string) bool { return false },
		SpeakerIsolation:           iso,
	}))
	require.Equal(t, []string{"hallucination", "speaker"}, kyutai)

	// No isolation wired -> no audio-domain stage; hallucination filter off ->
	// no text-domain stage. Whisper keeps only the signal stage.
	none := stageNames(egress.Stages(reg, "whisper-local", egress.EgressParams{
		HallucinationFilterEnabled: false,
	}))
	require.Equal(t, []string{"confidence"}, none)
}
