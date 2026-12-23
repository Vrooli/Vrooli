package control

import (
	"context"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

// observationStreamFixture declares a semantic tree, a state reader and an
// application log reader, and implements the live observer seams.
type observationStreamFixture struct {
	*fakes.Strategy
	semanticCalls int
}

func (f *observationStreamFixture) Enumerate(context.Context) ([]strategy.Device, error) {
	return []strategy.Device{{
		ID: "stream-device", Name: "Stream Device", StrategyID: f.ID(), Transport: "usb",
		Health: strategy.StatusAvailable, ObservedAt: time.Now().UTC(), IdentityKey: "stream-device-identity",
		Transports: []strategy.DeviceTransport{{
			StrategyID: f.ID(), Name: "usb", Health: strategy.StatusAvailable,
			Capabilities: map[string]strategy.Capability{
				strategy.CapSemanticTree: {Name: strategy.CapSemanticTree, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
				strategy.CapDeviceLogs:   {Name: strategy.CapDeviceLogs, Status: strategy.StatusAvailable, StateClass: strategy.EventBearing},
				strategy.CapProperty:     {Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing},
			},
			Properties: []strategy.PropertyDescriptor{{Name: "volume", ValueType: "number"}},
		}},
	}}, nil
}

func (f *observationStreamFixture) ReadApplicationLogs(_ context.Context, packageName string) ([]byte, error) {
	return []byte("I/App(" + packageName + "): started"), nil
}

func (f *observationStreamFixture) GetProperty(context.Context, string) (any, error) {
	return float64(0.5), nil
}

func (f *observationStreamFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	f.semanticCalls++
	return strategy.SemanticSnapshot{
		Elements:   []strategy.SemanticElement{{ResourceID: "com.example:id/sign_in", Text: "Sign in", Clickable: true}},
		ObservedAt: time.Now().UTC(),
		Source:     "fixture",
	}, nil
}

func (f *observationStreamFixture) ReadState(context.Context) (strategy.DeviceState, error) {
	return strategy.DeviceState{ForegroundPackage: "com.example.app", ScreenState: "on"}, nil
}

func (f *observationStreamFixture) ObserveState(ctx context.Context, sink strategy.StateChangeSink) error {
	sink.Publish(strategy.StateChangeEvent{
		DeviceID: "stream-device", Transport: "usb", Attribute: "foreground_package",
		NewValue: "com.example.app", ObservedAt: time.Now().UTC(), StateClass: strategy.StateBearing,
	})
	<-ctx.Done()
	return ctx.Err()
}

func newObservationStreamService(t *testing.T) (*Service, *observationStreamFixture) {
	t.Helper()
	fixture := &observationStreamFixture{Strategy: fakes.New("stream-fixture", strategy.StatusAvailable, strategy.CapSemanticTree)}
	fixture.Declaration.Properties = []strategy.PropertyDescriptor{{Name: "volume", ValueType: "number"}}
	fixture.Declaration.Capabilities[strategy.CapProperty] = strategy.Capability{Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	return service, fixture
}

func TestNormalizeObservationModalitiesIsExplicitAndDefaultsToState(t *testing.T) {
	got, err := NormalizeObservationModalities(nil)
	require.NoError(t, err)
	require.Equal(t, []string{strategy.ModalityState}, got)

	got, err = NormalizeObservationModalities([]string{"semantics", " Semantics ", "console"})
	require.NoError(t, err)
	require.Equal(t, []string{"semantics", "console"}, got)

	// An unknown modality fails closed with the valid vocabulary.
	_, err = NormalizeObservationModalities([]string{"cdp"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "valid modalities")

	// A declared but non-live modality points at its one-shot acquisition.
	_, err = NormalizeObservationModalities([]string{"screenshot"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "no live channel")
}

// The semantics modality streams a snapshot from the adapter's semantic observer
// without a lease, and the digest keeps a repeat read quiet.
func TestStreamObservationsEmitsSemanticsSnapshots(t *testing.T) {
	service, fixture := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"semantics"}, StreamOptions{Interval: 250 * time.Millisecond}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalitySemantics {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, ObservationKindSnapshot, got.Kind)
	require.Equal(t, "stream-device", got.DeviceID)
	require.Equal(t, "usb", got.Transport)
	require.Contains(t, string(got.Data), "sign_in")
	require.Positive(t, fixture.semanticCalls)
}

// The state modality emits the current value on connect, so a follower sees the
// present state immediately instead of waiting for the first change.
func TestStreamObservationsEmitsInitialStateSnapshot(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"state"}, StreamOptions{Interval: 250 * time.Millisecond}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityState && event.Kind == ObservationKindSnapshot {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, ObservationKindSnapshot, got.Kind)
	require.Contains(t, string(got.Data), "com.example.app")
}

// The state modality forwards the existing state bus as change events.
func TestStreamObservationsEmitsStateChanges(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"state"}, StreamOptions{Interval: 250 * time.Millisecond}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityState && event.Kind == ObservationKindChange {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, ObservationKindChange, got.Kind)
	require.Contains(t, string(got.Data), "foreground_package")
}

// A selected-but-unavailable modality yields an honest gap event, not a silently
// missing channel.
func TestStreamObservationsReportsDeclaredGap(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"console"}, StreamOptions{Interval: 250 * time.Millisecond}, func(event ObservationEvent) error {
		got = event
		return io.EOF
	})
	require.True(t, errors.Is(err, io.EOF))
	require.Equal(t, "console", got.Modality)
	require.Equal(t, ObservationKindGap, got.Kind)
	require.NotEmpty(t, got.Reason)
	require.NotEmpty(t, got.NextAction)
}

func TestStreamObservationsRefusesUnknownModalityBeforeStreaming(t *testing.T) {
	service, _ := newObservationStreamService(t)
	err := service.StreamObservations(context.Background(), "stream-device", []string{"cdp"}, StreamOptions{Interval: time.Second}, func(ObservationEvent) error {
		t.Fatal("no event should be published for an unknown modality")
		return nil
	})
	require.Error(t, err)
}

// Streaming an unknown device fails closed before any source starts, so a caller
// never gets a silent empty channel for a device that does not exist.
func TestStreamObservationsGapsWhenDeviceUnavailable(t *testing.T) {
	service := New(strategyregistry.New())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := service.StreamObservations(ctx, "missing-device", []string{"state"}, StreamOptions{Interval: time.Second}, func(ObservationEvent) error { return nil })
	require.Error(t, err, "an unknown device must fail closed")
}

// The logs modality streams a bounded application-log snapshot for one exact
// package, so an agent can follow the normal logs live.
func TestStreamObservationsEmitsLogSnapshots(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"logs"}, StreamOptions{Interval: 250 * time.Millisecond, PackageName: "com.example.app"}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityLogs && event.Kind == ObservationKindSnapshot {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, ObservationKindSnapshot, got.Kind)
	require.Equal(t, "usb", got.Transport)
	require.Contains(t, string(got.Data), "com.example.app")
}

// A logs follow without a package fails closed before any channel opens.
func TestStreamObservationsRequiresPackageForLogs(t *testing.T) {
	service, _ := newObservationStreamService(t)
	err := service.StreamObservations(context.Background(), "stream-device", []string{"logs"}, StreamOptions{}, func(ObservationEvent) error {
		t.Fatal("no event should be published without a package")
		return nil
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "package")
}

// The property modality streams a snapshot of every declared property on the
// first read, so a follower of a TV or receiver sees its current state live.
func TestStreamObservationsEmitsPropertySnapshots(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var got ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"property"}, StreamOptions{Interval: 250 * time.Millisecond}, func(event ObservationEvent) error {
		if event.Modality == strategy.ModalityProperty && event.Kind == ObservationKindSnapshot {
			got = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF), "stream should stop when the consumer stops: %v", err)
	require.Equal(t, ObservationKindSnapshot, got.Kind)
	require.Contains(t, string(got.Data), "volume")
}

// Starting a caller's live stream delivers the declared guidance for the
// transports serving the selected modalities once, before any snapshot, and only
// those references rather than every transport's documentation.
func TestStreamObservationsDeliversCallerScopedGuidanceOnce(t *testing.T) {
	fixture := &observationStreamFixture{Strategy: fakes.New("stream-fixture", strategy.StatusAvailable, strategy.CapSemanticTree)}
	fixture.ProfileValue = strategy.Profile{
		Platform: strategy.PlatformAndroid, DeviceClasses: []string{strategy.ClassPhone},
		DiscoveryScopes: []string{strategy.ScopeAndroid}, TransportKind: strategy.TransportKindADB,
		Guidance: []strategy.GuidanceRef{
			{Title: "Connect", Path: "docs/guides/connecting-a-device.md", Kind: strategy.GuidanceGuide},
		},
	}
	fixture.Declaration.Capabilities[strategy.CapProperty] = strategy.Capability{Name: strategy.CapProperty, Status: strategy.StatusAvailable, StateClass: strategy.StateBearing}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var guidance []ObservationEvent
	var snapshot ObservationEvent
	err := service.StreamObservations(ctx, "stream-device", []string{"semantics"}, StreamOptions{Interval: 250 * time.Millisecond}, func(event ObservationEvent) error {
		switch {
		case event.Modality == ModalityGuidance:
			guidance = append(guidance, event)
		case event.Modality == strategy.ModalitySemantics && event.Kind == ObservationKindSnapshot:
			snapshot = event
			return io.EOF
		}
		return nil
	})
	require.True(t, errors.Is(err, io.EOF))
	require.Len(t, guidance, 1)
	require.Equal(t, ObservationKindGuidance, guidance[0].Kind)
	require.Equal(t, "stream-device", guidance[0].DeviceID)
	require.Contains(t, string(guidance[0].Data), "docs/guides/connecting-a-device.md")
	require.NotEmpty(t, snapshot.Kind)
}
