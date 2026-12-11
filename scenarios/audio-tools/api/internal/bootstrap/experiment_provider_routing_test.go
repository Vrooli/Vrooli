//go:build audio_lab

package bootstrap

import (
	"slices"
	"testing"

	intcorpus "audio-tools/internal/corpus"
	"audio-tools/internal/providercatalog"
	"github.com/stretchr/testify/require"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
)

func TestQualityEvidenceClipIDsMatchesRecipeSelection(t *testing.T) {
	clips := []intcorpus.Clip{
		{ID: "selected-vctk", Tags: []string{"vctk-heldout"}},
		{ID: "other-dataset", Tags: []string{"other"}},
	}
	recipe := &experimentv1.ExperimentRecipe{
		ClipIds:  []string{"other-dataset", "selected-vctk"},
		LongForm: &experimentv1.LongFormRecipe{TagContains: "vctk"},
	}
	require.Equal(t, []string{"selected-vctk"}, qualityEvidenceClipIDs(clips, recipe))
	require.Equal(t, []string{"selected-vctk"}, qualityEvidenceClipIDs(clips, &experimentv1.ExperimentRecipe{
		LongForm: &experimentv1.LongFormRecipe{TagContains: "vctk"},
	}))
}

func TestExperimentProviderFactoryCoversDeclaredLocalSTTEngines(t *testing.T) {
	factory := evalProviderFactory(Env{}, nil)
	for _, provider := range providercatalog.Default().Active() {
		if provider.Kind != providercatalog.KindLocalResource || !slices.Contains(provider.Capabilities, providercatalog.CapabilitySTT) {
			continue
		}
		if provider.STTEvalAdapterID == "" {
			t.Errorf("active local STT provider %q has no declared experiment adapter", provider.ID)
			continue
		}
		for _, engineID := range provider.EngineIDs {
			resolved, ok := providercatalog.ProviderIDForEngine(engineID)
			if !ok || resolved != provider.ID {
				t.Errorf("catalog engine %q resolved to %q, want provider %q", engineID, resolved, provider.ID)
				continue
			}
			if factory(engineID) == nil {
				t.Errorf("declared engine %q for provider %q has no experiment adapter", engineID, provider.ID)
				continue
			}
		}
	}
	if factory("unregistered-engine") != nil {
		t.Fatal("unknown engine unexpectedly selected an experiment adapter")
	}
}
