package control

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func waitSessionObservation(t *testing.T, events <-chan ObservationEvent, predicate func(ObservationEvent) bool) ObservationEvent {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case event := <-events:
			if predicate(event) {
				return event
			}
		case <-deadline:
			t.Fatal("timed out waiting for the expected session observation event")
		}
	}
}

func TestAgentSessionObservationStreamSwitchesSelectionLive(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx := context.Background()
	session, err := service.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "stream-device", Goal: "Inspect", Modalities: []string{"semantics"},
	})
	require.NoError(t, err)
	stream, err := service.PrepareAgentSessionObservationStream(ctx, "operator", session.ID, AgentSessionFollowInput{IntervalMS: 250})
	require.NoError(t, err)

	streamCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan ObservationEvent, 64)
	done := make(chan error, 1)
	go func() {
		done <- stream.Run(streamCtx, func(event ObservationEvent) error {
			select {
			case events <- event:
				return nil
			case <-streamCtx.Done():
				return streamCtx.Err()
			}
		})
	}()

	selection := waitSessionObservation(t, events, func(event ObservationEvent) bool {
		return event.Modality == ModalitySelection && event.Kind == ObservationKindSelection
	})
	require.Contains(t, string(selection.Data), "semantics")
	snapshot := waitSessionObservation(t, events, func(event ObservationEvent) bool {
		return event.Modality == strategy.ModalitySemantics && event.Kind == ObservationKindSnapshot
	})
	require.Contains(t, string(snapshot.Data), "sign_in")

	// Changing the selection through the ordinary observe path must replace the
	// live source without reconnecting the session stream.
	_, err = service.ObserveAgentSession(ctx, "operator", session.ID, []string{"state"})
	require.NoError(t, err)
	selection = waitSessionObservation(t, events, func(event ObservationEvent) bool {
		return event.Modality == ModalitySelection && strings.Contains(string(event.Data), "state")
	})
	require.Contains(t, string(selection.Data), "state")
	stateSnapshot := waitSessionObservation(t, events, func(event ObservationEvent) bool {
		return event.Modality == strategy.ModalityState && event.Kind == ObservationKindSnapshot
	})
	require.Contains(t, string(stateSnapshot.Data), "com.example.app")

	cancel()
	require.NoError(t, <-done)
}

func TestAgentSessionObservationStreamRefusesInvalidSelectionBeforeStreaming(t *testing.T) {
	service, _ := newObservationStreamService(t)
	ctx := context.Background()
	session, err := service.CreateAgentSession(ctx, AgentSessionCreateInput{
		Owner: "operator", DeviceID: "stream-device", Goal: "Inspect", Modalities: []string{"state"},
	})
	require.NoError(t, err)
	_, err = service.PrepareAgentSessionObservationStream(ctx, "operator", session.ID, AgentSessionFollowInput{Modalities: []string{"unknown"}})
	require.ErrorContains(t, err, "unknown observation modality")
	_, err = service.PrepareAgentSessionObservationStream(ctx, "operator", session.ID, AgentSessionFollowInput{Modalities: []string{"logs"}})
	require.ErrorContains(t, err, "package")
	_, err = service.PrepareAgentSessionObservationStream(ctx, "other", session.ID, AgentSessionFollowInput{})
	require.ErrorIs(t, err, ErrAgentSessionNotFound)
	_, err = service.ControlAgentSession("operator", session.ID, "cancel")
	require.NoError(t, err)
	_, err = service.PrepareAgentSessionObservationStream(ctx, "operator", session.ID, AgentSessionFollowInput{})
	require.ErrorIs(t, err, ErrAgentSessionState)
}

type semanticRefFixture struct {
	*observationStreamFixture
}

func (f *semanticRefFixture) ObserveSemantics(context.Context) (strategy.SemanticSnapshot, error) {
	return strategy.SemanticSnapshot{
		Source: "fixture_reference", ObservedAt: time.Now().UTC(),
		Elements: []strategy.SemanticElement{{
			Text: "Save", Ref: "e12", Bounds: [4]int{10, 20, 110, 60},
			Clickable: true, Enabled: true,
		}},
	}, nil
}

func TestAgentSessionObserveCarriesGuidanceForSelectedModalities(t *testing.T) {
	service := newSurfaceService(t)
	session, err := service.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "surface-device", Goal: "Inspect", Modalities: []string{"semantics"},
	})
	require.NoError(t, err)
	observation, err := service.ObserveAgentSession(context.Background(), "operator", session.ID, nil)
	require.NoError(t, err)
	require.Len(t, observation.References, 2)
	require.Equal(t, "docs/guides/connecting-a-device.md", observation.References[0].Path)
}

func TestAgentSessionCompactSemanticsCarriesRefAndBounds(t *testing.T) {
	fixture := &semanticRefFixture{observationStreamFixture: &observationStreamFixture{
		Strategy: fakes.New("semantic-ref-fixture", strategy.StatusAvailable, strategy.CapSemanticTree),
	}}
	service := New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(context.Background()))
	session, err := service.CreateAgentSession(context.Background(), AgentSessionCreateInput{
		Owner: "operator", DeviceID: "stream-device", Goal: "Save", Modalities: []string{"semantics"},
	})
	require.NoError(t, err)
	observation, err := service.ObserveAgentSession(context.Background(), "operator", session.ID, nil)
	require.NoError(t, err)
	controls := observation.Modalities[0].Data["controls"].([]map[string]any)
	require.Len(t, controls, 1)
	require.Equal(t, "e12", controls[0]["ref"])
	require.Equal(t, [4]int{10, 20, 110, 60}, controls[0]["bounds"])
}
