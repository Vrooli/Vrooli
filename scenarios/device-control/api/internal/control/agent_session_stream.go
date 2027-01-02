package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// AgentSessionFollowInput selects the initial live observation channels for a
// session stream. Supplying modalities updates the session's persistent
// selection, matching observe; later selection changes from another connection
// (observe, configure) are picked up live without reconnecting.
type AgentSessionFollowInput struct {
	Modalities  []string `json:"modalities,omitempty"`
	Package     string   `json:"package,omitempty"`
	CDPEndpoint string   `json:"cdp_endpoint,omitempty"`
	IntervalMS  int      `json:"interval_ms,omitempty"`
}

// AgentSessionObservationStream is a prepared live feed for the observation
// modalities selected on one interactive session. Preparation validates the
// session, selection and required arguments before any streaming response is
// committed; Run follows the session selection and restarts its underlying
// source when the selection or an argument-bearing context value changes.
type AgentSessionObservationStream struct {
	service             *Service
	owner               string
	sessionID           string
	deviceID            string
	actor               string
	explicitPackage     string
	explicitCDPEndpoint string
	interval            time.Duration
}

// PrepareAgentSessionObservationStream validates and durably applies an
// optional initial modality selection for a live session observation stream.
func (s *Service) PrepareAgentSessionObservationStream(ctx context.Context, owner, id string, input AgentSessionFollowInput) (AgentSessionObservationStream, error) {
	record, err := s.agentSession(owner, id)
	if err != nil {
		return AgentSessionObservationStream{}, err
	}
	record.mu.Lock()
	state := record.session.State
	deviceID := record.session.DeviceID
	modalities := append([]string(nil), record.session.Modalities...)
	sessionContext := make(map[string]string, len(record.session.Context))
	for key, value := range record.session.Context {
		sessionContext[key] = value
	}
	record.mu.Unlock()
	if state == AgentSessionCancelled {
		return AgentSessionObservationStream{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	if len(input.Modalities) > 0 {
		normalized, normalizeErr := NormalizeSessionObservationModalities(input.Modalities)
		if normalizeErr != nil {
			return AgentSessionObservationStream{}, normalizeErr
		}
		modalities = normalized
	}
	if input.IntervalMS != 0 && (input.IntervalMS < 250 || input.IntervalMS > 60000) {
		return AgentSessionObservationStream{}, fmt.Errorf("interval_ms must be between 250 and 60000")
	}
	interval := time.Second
	if input.IntervalMS > 0 {
		interval = time.Duration(input.IntervalMS) * time.Millisecond
	}
	explicitPackage := strings.TrimSpace(input.Package)
	explicitCDP := strings.TrimSpace(input.CDPEndpoint)
	options := StreamOptions{
		Interval:    interval,
		PackageName: firstNonEmpty(explicitPackage, sessionContext["logs_package"], sessionContext["package"]),
		CDPEndpoint: firstNonEmpty(explicitCDP, sessionContext["cdp_endpoint"]),
	}
	if err := ValidateObservationStreamSelection(modalities, options); err != nil {
		return AgentSessionObservationStream{}, err
	}
	resolvedDevice, _, err := s.ensureAgentSessionDevice(ctx, owner, deviceID)
	if err != nil {
		return AgentSessionObservationStream{}, err
	}
	record.mu.Lock()
	if record.session.State == AgentSessionCancelled {
		record.mu.Unlock()
		return AgentSessionObservationStream{}, fmt.Errorf("%w: session is cancelled", ErrAgentSessionState)
	}
	changed := !slices.Equal(record.session.Modalities, modalities)
	if changed {
		record.session.Modalities = modalities
		record.appendEventLocked("modalities_changed", map[string]any{"modalities": modalities})
	}
	record.mu.Unlock()
	if changed {
		if err := s.persistAgentSession(record); err != nil {
			return AgentSessionObservationStream{}, fmt.Errorf("persist agent session: %w", err)
		}
	}
	return AgentSessionObservationStream{
		service: s, owner: owner, sessionID: id, deviceID: resolvedDevice,
		actor: agentSessionActorPrefix + id, explicitPackage: explicitPackage,
		explicitCDPEndpoint: explicitCDP, interval: interval,
	}, nil
}

// Run streams the selected modalities until ctx is cancelled, the session is
// cancelled, or publish fails. A live selection or context change seamlessly
// replaces the source and emits a selection event naming the new modalities.
func (stream AgentSessionObservationStream) Run(ctx context.Context, publish func(ObservationEvent) error) error {
selectionLoop:
	for {
		if err := ctx.Err(); err != nil {
			return nil
		}
		// Subscribe first, then read the latest session snapshot. Events that
		// happened before the read are reflected in the snapshot; events after
		// the subscription arrive on the channel and are safe no-ops when the
		// snapshot already includes them.
		_, sessionEvents, unsubscribe, err := stream.service.SubscribeAgentSession(stream.owner, stream.sessionID, 0)
		if err != nil {
			return err
		}
		record, err := stream.service.agentSession(stream.owner, stream.sessionID)
		if err != nil {
			unsubscribe()
			return err
		}
		record.mu.Lock()
		state := record.session.State
		modalities := append([]string(nil), record.session.Modalities...)
		sessionContext := make(map[string]string, len(record.session.Context))
		for key, value := range record.session.Context {
			sessionContext[key] = value
		}
		record.mu.Unlock()
		if state == AgentSessionCancelled {
			unsubscribe()
			return nil
		}
		deviceID, _, err := stream.service.ensureAgentSessionDevice(ctx, stream.owner, stream.deviceID)
		if err != nil {
			unsubscribe()
			return err
		}
		options := StreamOptions{
			Interval:    stream.interval,
			PackageName: firstNonEmpty(stream.explicitPackage, sessionContext["logs_package"], sessionContext["package"]),
			CDPEndpoint: firstNonEmpty(stream.explicitCDPEndpoint, sessionContext["cdp_endpoint"]),
		}
		payload, err := json.Marshal(map[string]any{"modalities": modalities})
		if err != nil {
			unsubscribe()
			return err
		}
		if err := publish(ObservationEvent{Modality: ModalitySelection, Kind: ObservationKindSelection, DeviceID: deviceID, ObservedAt: time.Now().UTC(), Data: payload}); err != nil {
			unsubscribe()
			return err
		}
		// A modality that gained an unsatisfied argument requirement (for example
		// a live switch to logs without a package) yields an honest gap while the
		// valid channels continue; a caller never gets a silently empty channel.
		valid := make([]string, 0, len(modalities))
		for _, modality := range modalities {
			if modality == strategy.ModalityLogs && strings.TrimSpace(options.PackageName) == "" {
				view, _ := strategy.Observation(strategy.ModalityLogs)
				if err := publish(ObservationEvent{
					Modality: modality, Kind: ObservationKindGap, DeviceID: deviceID,
					ObservedAt: time.Now().UTC(), Reason: "the logs modality requires an exact package",
					NextAction: firstNonEmpty(view.Verb, view.Follow),
				}); err != nil {
					unsubscribe()
					return err
				}
				continue
			}
			valid = append(valid, modality)
		}
		streamCtx, cancel := context.WithCancel(ctx)
		var errCh chan error
		if len(valid) > 0 {
			errCh = make(chan error, 1)
			go func(selection []string, opts StreamOptions, target string) {
				errCh <- stream.service.StreamObservations(streamCtx, target, selection, opts, publish)
			}(valid, options, deviceID)
		}
		for {
			select {
			case <-ctx.Done():
				cancel()
				if errCh != nil {
					<-errCh
				}
				unsubscribe()
				return nil
			case streamErr, open := <-errCh:
				if !open {
					errCh = nil
					continue
				}
				cancel()
				unsubscribe()
				if ctx.Err() != nil || errors.Is(streamErr, context.Canceled) || errors.Is(streamErr, io.EOF) {
					return nil
				}
				return streamErr
			case event, open := <-sessionEvents:
				if !open {
					cancel()
					if errCh != nil {
						<-errCh
					}
					return nil
				}
				switch event.Type {
				case "cancelled":
					cancel()
					if errCh != nil {
						<-errCh
					}
					unsubscribe()
					return nil
				case "modalities_changed", "configured":
					record.mu.Lock()
					nextState := record.session.State
					nextModalities := append([]string(nil), record.session.Modalities...)
					nextContext := make(map[string]string, len(record.session.Context))
					for key, value := range record.session.Context {
						nextContext[key] = value
					}
					record.mu.Unlock()
					if nextState == AgentSessionCancelled {
						cancel()
						if errCh != nil {
							<-errCh
						}
						unsubscribe()
						return nil
					}
					nextOptions := StreamOptions{
						Interval:    options.Interval,
						PackageName: firstNonEmpty(stream.explicitPackage, nextContext["logs_package"], nextContext["package"]),
						CDPEndpoint: firstNonEmpty(stream.explicitCDPEndpoint, nextContext["cdp_endpoint"]),
					}
					if !slices.Equal(nextModalities, modalities) || nextOptions.PackageName != options.PackageName || nextOptions.CDPEndpoint != options.CDPEndpoint {
						cancel()
						if errCh != nil {
							<-errCh
						}
						unsubscribe()
						continue selectionLoop
					}
				}
			}
		}
	}
}
