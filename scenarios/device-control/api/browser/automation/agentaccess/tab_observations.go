package agentaccess

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

const (
	selectedTabMaxObservationDataBytes = 64 << 10
	selectedTabObservationBuffer       = 64
	selectedTabObservationStartTimeout = 10 * time.Second
)

var (
	errObservationUnavailable = errors.New("selected-tab console or network observation is unavailable; update the Vrooli Chrome extension observation support")
	errObservationInterrupted = errors.New("selected-tab observation was interrupted")
)

// tabObservationStreamer is the optional capability of an AttachedTab that can
// relay bounded console/network events. It carries no arbitrary CDP command or
// endpoint; only the fixed modalities and projected event contract cross the
// bridge socket.
type tabObservationStreamer interface {
	StreamObservations(ctx context.Context, modalities []string, ready func(url string) error, emit func(driver.SessionObservation) error) error
}

type tabObservationStream struct {
	messages chan bridgeMessage
	overflow chan struct{}
	once     sync.Once
}

func (s *tabObservationStream) deliver(msg bridgeMessage) {
	select {
	case s.messages <- msg:
	default:
		s.once.Do(func() { close(s.overflow) })
	}
}

func (t *webSocketTab) writeJSON(ctx context.Context, command map[string]any) error {
	t.writeMu.Lock()
	defer t.writeMu.Unlock()
	if t.revoked.Load() {
		return errors.New("selected-tab lease is revoked")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	deadline := time.Now().Add(3 * time.Second)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = t.conn.SetWriteDeadline(deadline)
	defer t.conn.SetWriteDeadline(time.Time{})
	return t.conn.WriteJSON(command)
}

func (t *webSocketTab) sendObservationStop(requestID string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = t.writeJSON(ctx, map[string]any{"type": "observation_stop", "request_id": requestID})
}

// StreamObservations starts one fixed-modality observation stream on the
// selected-tab socket. The extension checks the lease, view permission, URL
// scope, private content and document identity before it enables debugger
// domains; events are bounded projections, not raw CDP payloads.
func (t *webSocketTab) StreamObservations(
	ctx context.Context,
	modalities []string,
	ready func(url string) error,
	emit func(driver.SessionObservation) error,
) error {
	normalized, err := driver.NormalizeObservationModalities(modalities)
	if err != nil {
		return err
	}
	requestID := uuid.NewString()
	stream := &tabObservationStream{
		messages: make(chan bridgeMessage, selectedTabObservationBuffer),
		overflow: make(chan struct{}),
	}
	t.mu.Lock()
	if t.revoked.Load() {
		t.mu.Unlock()
		return errors.New("selected-tab lease is revoked")
	}
	if t.streams == nil {
		t.streams = make(map[string]*tabObservationStream)
	}
	t.streams[requestID] = stream
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		delete(t.streams, requestID)
		t.mu.Unlock()
	}()

	if err := t.writeJSON(ctx, map[string]any{
		"type": "observation_start", "request_id": requestID, "modalities": normalized,
	}); err != nil {
		return err
	}
	timer := time.NewTimer(selectedTabObservationStartTimeout)
	defer timer.Stop()
	var first bridgeMessage
	select {
	case first = <-stream.messages:
	case <-stream.overflow:
		t.sendObservationStop(requestID)
		return errors.New("selected-tab observation exceeded its buffer before starting")
	case <-t.done:
		return errors.New("selected-tab bridge disconnected")
	case <-timer.C:
		t.sendObservationStop(requestID)
		return errors.New("selected-tab observation start timed out")
	case <-ctx.Done():
		t.sendObservationStop(requestID)
		return nil
	}
	if first.Type != "observation_started" {
		return selectedTabObservationBridgeError(first)
	}
	if ready != nil {
		if err := ready(first.URL); err != nil {
			t.sendObservationStop(requestID)
			return err
		}
	}
	for {
		select {
		case msg := <-stream.messages:
			switch msg.Type {
			case "observation_event":
				observation, err := selectedTabObservationFromMessage(msg, normalized)
				if err != nil {
					t.sendObservationStop(requestID)
					return err
				}
				if observation == nil {
					continue
				}
				if err := emit(*observation); err != nil {
					t.sendObservationStop(requestID)
					return err
				}
			case "observation_stopped":
				return nil
			default:
				t.sendObservationStop(requestID)
				return selectedTabObservationBridgeError(msg)
			}
		case <-stream.overflow:
			t.sendObservationStop(requestID)
			return errors.New("selected-tab observation exceeded its buffer")
		case <-t.done:
			return errors.New("selected-tab bridge disconnected")
		case <-ctx.Done():
			t.sendObservationStop(requestID)
			return nil
		}
	}
}

func selectedTabObservationFromMessage(msg bridgeMessage, modalities []string) (*driver.SessionObservation, error) {
	modality := strings.ToLower(strings.TrimSpace(msg.Modality))
	if modality != driver.ObservationModalityConsole && modality != driver.ObservationModalityNetwork {
		return nil, errors.New("selected-tab observation event has an unsupported modality")
	}
	if !slices.Contains(modalities, modality) {
		return nil, nil
	}
	kind := strings.TrimSpace(msg.Kind)
	if kind == "" || len(kind) > 128 {
		return nil, errors.New("selected-tab observation event omitted a valid kind")
	}
	data := bytes.TrimSpace(msg.Data)
	if len(data) == 0 || len(data) > selectedTabMaxObservationDataBytes || !json.Valid(data) {
		return nil, errors.New("selected-tab observation event carried invalid or oversized data")
	}
	return &driver.SessionObservation{Modality: modality, Kind: kind, Data: append(json.RawMessage(nil), data...)}, nil
}

func selectedTabObservationBridgeError(msg bridgeMessage) error {
	switch msg.Type {
	case "denied":
		switch msg.Reason {
		case "private_content":
			return errPrivateInputRequired
		case "view_disabled", "url_scope", "control_disabled":
			return sessionpermission.ErrDenied
		default:
			return errors.New("selected-tab observation was denied")
		}
	case "error":
		switch msg.Error {
		case "page_changed":
			return errors.New("selected tab changed while observing")
		case "observation_interrupted":
			return errObservationInterrupted
		case "invalid_modalities":
			return errors.New("modality must select console and/or network")
		default:
			return errObservationUnavailable
		}
	default:
		return errors.New("selected-tab observation stream ended unexpectedly")
	}
}
