package agentaccess

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/sessionpermission"
)

var observationRevalidationInterval = 2 * time.Second

// ObservationEvent is one console or network event observed in a managed
// browser session. Data is the bounded, projected DevTools detail; no raw CDP
// message, endpoint or session handle is returned.
type ObservationEvent struct {
	SessionID  string          `json:"session_id"`
	Modality   string          `json:"modality"`
	Kind       string          `json:"kind"`
	ObservedAt time.Time       `json:"observed_at"`
	Data       json.RawMessage `json:"data,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	NextAction string          `json:"next_action,omitempty"`
}

// StreamObservations follows console and/or network events for one browser
// session. It authorizes one observe admission before the stream is opened,
// then rechecks ownership, human takeover, caller identity and profile drift
// while events flow. It never holds the entry operation lock for the stream
// lifetime, so a human can take control or another observation can run.
// Managed Playwright sessions read through the driver's private CDP session;
// selected tabs read through the Vrooli Chrome extension's approved debugger
// attachment and the same bounded event contract.
func (b *Broker) StreamObservations(
	ctx context.Context,
	sessionID string,
	modalities []string,
	onOpen func(),
	emit func(ObservationEvent) error,
) error {
	normalized, err := driver.NormalizeObservationModalities(modalities)
	if err != nil {
		return err
	}
	e, err := b.get(sessionID)
	if err != nil {
		return err
	}
	if err := b.lockEntry(ctx, e); err != nil {
		return err
	}

	lastRevalidation := time.Now()
	var verify func(context.Context) error
	publish := func(observation driver.SessionObservation) error {
		if err := b.observationStillAllowed(ctx, e, &lastRevalidation, len(observation.Data)+len(observation.Kind)+32, verify); err != nil {
			return err
		}
		return emit(ObservationEvent{
			SessionID: sessionID, Modality: observation.Modality, Kind: observation.Kind,
			ObservedAt: time.Now().UTC(), Data: observation.Data,
		})
	}
	opened := func(url string) error {
		if err := b.observationStillAllowed(ctx, e, &lastRevalidation, 0, verify); err != nil {
			return err
		}
		e.opMu.Lock()
		defer e.opMu.Unlock()
		if e.closed || e.revoking.Load() {
			return ErrSessionNotOwned
		}
		if time.Now().Before(e.humanControlUntil) {
			return errSessionBusy
		}
		if url != "" {
			e.tabURL = url
		}
		b.record(e, TraceEvent{Kind: "observation", OccurredAt: time.Now().UTC(), URL: safeOrigin(e.tabURL)})
		_ = b.recordActionEvidence(ctx, e, "observe", "completed")
		lastRevalidation = time.Now()
		if onOpen != nil {
			onOpen()
		}
		return nil
	}

	if e.session == nil {
		tab := e.attachedTab
		if tab == nil {
			e.opMu.Unlock()
			return errors.New("selected tab is not connected")
		}
		streamer, ok := tab.(tabObservationStreamer)
		if !ok {
			e.opMu.Unlock()
			return errObservationUnavailable
		}
		currentURL, err := tab.CurrentURL(ctx)
		if err != nil {
			e.opMu.Unlock()
			return err
		}
		if !e.profile.AllowsURL(currentURL) {
			e.opMu.Unlock()
			return sessionpermission.ErrDenied
		}
		if err := b.authorize(ctx, e, sessionpermission.ActionRequest{Kind: "observe", CurrentURL: currentURL, TargetURL: currentURL}); err != nil {
			e.opMu.Unlock()
			return err
		}
		if err := ensureAttachedTabActive(e); err != nil {
			e.opMu.Unlock()
			return err
		}
		if err := b.verifySelectedTabObservationResult(ctx, e, currentURL); err != nil {
			e.opMu.Unlock()
			return err
		}
		observationURL := currentURL
		verify = func(ctx context.Context) error {
			return b.verifySelectedTabObservationResult(ctx, e, observationURL)
		}
		// Release the operation lock before streaming so human takeover and other
		// observations are never blocked for the life of the stream.
		e.opMu.Unlock()
		return streamer.StreamObservations(ctx, normalized, func(url string) error {
			if url != "" {
				observationURL = url
			}
			return opened(observationURL)
		}, publish)
	}
	// Release the operation lock before streaming so human takeover and other
	// observations are never blocked for the life of the stream.
	e.opMu.Unlock()
	return e.session.StreamObservations(ctx, normalized, func(state *driver.NavigationStateResponse) error {
		url := ""
		if state != nil {
			url = state.URL
		}
		return opened(url)
	}, publish)
}

// observationStillAllowed checks the cheap live ownership and human-takeover
// state on every event, and re-resolves caller identity/profile drift at most
// once per interval. It never consumes another action-budget admission. An
// optional verify callback rechecks selected-tab consent at the same cadence.
func (b *Broker) observationStillAllowed(ctx context.Context, e *entry, last *time.Time, chargeBytes int, verify func(context.Context) error) error {
	b.mu.RLock()
	owned := b.entries[e.sessionID] == e && !e.closed && !e.revoking.Load()
	b.mu.RUnlock()
	if !owned {
		return ErrSessionNotOwned
	}
	e.opMu.Lock()
	busy := time.Now().Before(e.humanControlUntil)
	if !busy && chargeBytes > 0 {
		b.addEvidenceBytes(e, chargeBytes)
	}
	e.opMu.Unlock()
	if busy {
		return errSessionBusy
	}
	if time.Since(*last) < observationRevalidationInterval {
		return nil
	}
	if b.caller == nil {
		return ErrSessionNotOwned
	}
	caller, err := b.caller.BrowserCallerID(ctx)
	if err != nil || caller != e.callerID {
		return ErrSessionNotOwned
	}
	if b.profiles != nil && e.permissionRef != "" {
		profile, _, err := b.profiles.Resolve(ctx, e.permissionRef)
		if err != nil {
			return ErrSessionNotOwned
		}
		if profile.ID == "" {
			profile.ID = e.permissionRef
		}
		if !reflect.DeepEqual(profile, e.profile) {
			return sessionpermission.ErrDenied
		}
	}
	if verify != nil {
		if err := verify(ctx); err != nil {
			return err
		}
	}
	*last = time.Now()
	return nil
}
