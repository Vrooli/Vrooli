package bootstrap

import (
	"github.com/vrooli/vrooli/packages/capacity"
	"reflect"
	"testing"

	"audio-tools/internal/catalog"
	"audio-tools/internal/stt/chain"
	"audio-tools/testsupport/virtualreplay"
)

func TestSTTBackendResourcesProjectDeclaredLocalEngines(t *testing.T) {
	registry := catalog.DefaultEngines()
	want := make([]string, 0)
	for _, engine := range registry.Engines() {
		if engine.Kind == catalog.EngineKindLocalResource && engine.Resource != "" {
			want = append(want, engine.Resource)
		}
	}
	if got := sttBackendResources(registry); !reflect.DeepEqual(got, want) {
		t.Fatalf("STT recovery resources = %v, want manifest projection %v", got, want)
	}
	if got := sttBackendResources(nil); got != nil {
		t.Fatalf("nil registry resources = %v, want nil", got)
	}
}

func TestLocalSTTEngineAdaptersProjectCatalogEngineIDs(t *testing.T) {
	whisper := virtualreplay.NewVirtualReplayProvider()
	got := declaredLocalSTTEngineProvidersFor(catalog.All(), localSTTAdapters(Env{}, whisper, new(capacity.HostBroker)))
	want := 0
	for _, provider := range catalog.All() {
		if provider.Status != catalog.StatusActive || provider.Tier != catalog.TierLocal {
			continue
		}
		for _, engineID := range provider.EngineIDs {
			want++
			adapter, ok := got[engineID]
			if !ok || adapter == nil {
				t.Errorf("declared engine %q for provider %q has no runtime adapter", engineID, provider.ID)
			}
		}
	}
	if len(got) != want {
		t.Fatalf("runtime engine map has %d entries, catalog declares %d local engines", len(got), want)
	}
}

func TestLocalSTTEngineAdapterCanBeAddedByDeclaration(t *testing.T) {
	adapter := virtualreplay.NewVirtualReplayProvider()
	declarations := []catalog.Provider{{
		ID: "new-provider", Status: catalog.StatusActive,
		Tier: catalog.TierLocal, STTEvalAdapterID: "sherpa-stream",
		EngineIDs: []string{"new-streaming-engine"},
	}}
	got := declaredLocalSTTEngineProvidersFor(declarations, map[string]localSTTAdapter{
		"sherpa-stream": func(catalog.Provider) sttchain.Provider { return adapter },
	})
	if got["new-streaming-engine"] != adapter {
		t.Fatalf("new declaration resolved to %v, want its registered adapter", got["new-streaming-engine"])
	}
}

func TestSpeakerRecoveryOnlyTargetsTheManagedVerifier(t *testing.T) {
	t.Setenv("AUDIO_TTS_BACKEND", "sherpa-onnx")
	t.Setenv("VROOLI_VARIANT", "live")
	r := catalog.DefaultEngines()
	for _, tc := range []struct {
		name, resource, override string
		enabled                  bool
		want                     string
	}{
		{"managed", "http://speaker:11452", "", true, "speaker-verification"},
		{"custom", "http://speaker:11452", "http://other:11452", true, ""},
		{"disabled", "http://speaker:11452", "", false, ""},
		{"unconfigured", "", "", true, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("SPEAKER_VERIFICATION_URL", tc.resource)
			t.Setenv("AUDIO_SPEAKER_VERIFICATION_URL", tc.override)
			env := Load()
			if got := env.speakerRecoveryResource(r, tc.enabled); got != tc.want {
				t.Fatalf("recovery target %q, want %q", got, tc.want)
			}
		})
	}
}
