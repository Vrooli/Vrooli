package sttchain

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// fakeLocalEngine is a minimal Provider used to assert engine-id resolution
// without standing up real backends.
type fakeLocalEngine struct {
	id                string
	available         bool
	availabilityCalls int
}

type observedLocalEngine struct {
	fakeLocalEngine
	serviceable        bool
	availabilityCall   int
	serviceabilityCall int
}

func (f *observedLocalEngine) IsAvailable(context.Context) bool {
	f.availabilityCall++
	return f.available
}

func (f *observedLocalEngine) IsServiceable(context.Context) bool {
	f.serviceabilityCall++
	return f.serviceable
}

func (f *fakeLocalEngine) Type() ProviderTier { return TierLocal }
func (f *fakeLocalEngine) IsAvailable(context.Context) bool {
	f.availabilityCalls++
	return f.available
}
func (f *fakeLocalEngine) Model() string { return f.id }
func (f *fakeLocalEngine) Traits() ProviderTraits {
	return ProviderTraits{Stream: true, Strategies: []StrategyKind{StrategyPassthrough}}
}

func (f *fakeLocalEngine) Transcribe(context.Context, Request) (*Result, error) { return nil, nil }
func (f *fakeLocalEngine) TranscribeStreaming(context.Context, StreamStart, <-chan AudioChunk) (<-chan StreamEvent, error) {
	return nil, nil
}

func TestResolveLocalEngine_ByEngineID(t *testing.T) {
	whisper := &fakeLocalEngine{id: "whisper-local", available: true}
	kyutai := &fakeLocalEngine{id: "kyutai", available: true}
	c := &Chain{
		localEngines: map[string]Provider{"whisper-local": whisper, "kyutai": kyutai},
		enableLocal:  true,
	}

	require.Equal(t, Provider(kyutai), c.resolveLocalEngine("kyutai"))
	require.Equal(t, Provider(whisper), c.resolveLocalEngine("whisper-local"))
	// Only an empty ID selects the default local provider.
	c.local = NewLocalProvider(nil)
	require.Equal(t, Provider(c.local), c.resolveLocalEngine(""))
	require.Nil(t, c.resolveLocalEngine("does-not-exist"))
}

func TestStreamCandidates_PicksEngineSpecificLocalProvider(t *testing.T) {
	whisper := &fakeLocalEngine{id: "whisper-local", available: true}
	kyutai := &fakeLocalEngine{id: "kyutai", available: true}
	c := &Chain{
		localEngines: map[string]Provider{"whisper-local": whisper, "kyutai": kyutai},
		enableLocal:  true,
	}

	got, err := c.StreamCandidates(context.Background(), StreamStart{EngineID: "kyutai"}, false)
	if err != nil {
		t.Fatal(err)
	}
	require.Len(t, got, 1)
	require.Equal(t, "kyutai", got[0].Model())

	got, err = c.StreamCandidates(context.Background(), StreamStart{EngineID: "whisper-local"}, false)
	if err != nil {
		t.Fatal(err)
	}
	require.Len(t, got, 1)
	require.Equal(t, "whisper-local", got[0].Model())
}

func TestStreamCandidates_DropsUnavailableEngine(t *testing.T) {
	kyutai := &fakeLocalEngine{id: "kyutai", available: false} // resource down
	c := &Chain{
		localEngines: map[string]Provider{"kyutai": kyutai},
		enableLocal:  true,
	}
	got, err := c.StreamCandidates(context.Background(), StreamStart{EngineID: "kyutai"}, false)
	if err != nil {
		t.Fatal(err)
	}
	require.Empty(t, got, "an unavailable engine must not be a candidate")
}

func TestLocalEngineAvailable(t *testing.T) {
	kyutai := &fakeLocalEngine{id: "kyutai", available: true}
	c := &Chain{localEngines: map[string]Provider{"kyutai": kyutai}, enableLocal: true}
	require.True(t, c.LocalEngineAvailable(context.Background(), "kyutai"))

	c.enableLocal = false
	require.False(t, c.LocalEngineAvailable(context.Background(), "kyutai"), "disabled local tier is never available")
}

func TestLocalEngineServiceableDoesNotUseLifecycleAvailability(t *testing.T) {
	provider := &observedLocalEngine{
		fakeLocalEngine: fakeLocalEngine{id: "whisper-local", available: true},
		serviceable:     false,
	}
	c := NewChain(Options{LocalEngines: map[string]Provider{"whisper-local": provider}, EnableLocal: true})

	require.False(t, c.LocalEngineServiceable(context.Background(), "whisper-local"))
	require.Equal(t, 0, provider.availabilityCall, "read-only inventory must not invoke lifecycle-reconciling IsAvailable")
	require.Equal(t, 1, provider.serviceabilityCall)
}

func TestLocalEngineServiceableFailsClosedWithoutReadOnlyProbe(t *testing.T) {
	provider := &fakeLocalEngine{id: "future-engine", available: true}
	c := NewChain(Options{LocalEngines: map[string]Provider{"future-engine": provider}, EnableLocal: true})

	require.False(t, c.LocalEngineServiceable(context.Background(), "future-engine"))
	require.Zero(t, provider.availabilityCalls, "unqualified providers must not run potentially lifecycle-changing availability probes")
}
