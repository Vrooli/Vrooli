package control

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// Observation event shapes on the live stream. A snapshot is the first read of
// a modality, a change is a later differing read, a gap is an honest reason a
// modality cannot be followed here, and health reports a transport transition.
const (
	ObservationKindSnapshot = "snapshot"
	ObservationKindChange   = "change"
	ObservationKindGap      = "gap"
	ObservationKindHealth   = "health"
	// ObservationKindGuidance is published once when a caller starts a live
	// stream, carrying only the declared guidance for the transports that serve
	// the selected modalities. It is delivery to that caller, not catalog dump.
	ObservationKindGuidance = "guidance"
	// ModalityGuidance is the event modality for the one-time guidance event.
	ModalityGuidance = "guidance"
	// ModalitySelection and ObservationKindSelection announce the active
	// observation selection on a session stream and whenever it changes live.
	ModalitySelection        = "selection"
	ObservationKindSelection = "selection"
)

// ObservationEvent is one event on the live observation stream. It names the
// modality it belongs to and its shape, so a caller can merge several selected
// modalities into one ordered channel without knowing which transport produced
// which.
type ObservationEvent struct {
	Modality   string          `json:"modality"`
	Kind       string          `json:"kind"`
	DeviceID   string          `json:"device_id"`
	Transport  string          `json:"transport,omitempty"`
	ObservedAt time.Time       `json:"observed_at"`
	Data       json.RawMessage `json:"data,omitempty"`
	Reason     string          `json:"reason,omitempty"`
	NextAction string          `json:"next_action,omitempty"`
}

// NormalizeObservationModalities validates a requested live selection against
// the declared catalog, defaults to `state`, and returns a stable, de-duplicated
// list. An unknown modality, or one the catalog does not mark live, fails closed
// with the valid set or the one-shot acquisition instead of guessing.
func NormalizeObservationModalities(requested []string) ([]string, error) {
	if len(requested) == 0 {
		return []string{strategy.ModalityState}, nil
	}
	seen := make(map[string]bool, len(requested))
	out := make([]string, 0, len(requested))
	for _, raw := range requested {
		name := strings.ToLower(strings.TrimSpace(raw))
		if name == "" {
			continue
		}
		view, ok := strategy.Observation(name)
		if !ok {
			return nil, fmt.Errorf("unknown observation modality %q; valid modalities are %s", name, strings.Join(strategy.ObservationModalities(), ", "))
		}
		if !view.Live {
			acquisition := view.Verb
			if acquisition == "" {
				acquisition = view.Endpoint
			}
			if acquisition == "" {
				return nil, fmt.Errorf("modality %q has no live channel and no one-shot acquisition", name)
			}
			return nil, fmt.Errorf("modality %q has no live channel; read it once with %s", name, acquisition)
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	if len(out) == 0 {
		return []string{strategy.ModalityState}, nil
	}
	return out, nil
}

// StreamOptions carries the bounded per-modality arguments a selected live
// channel needs (for example the exact package a log stream follows). It is
// data, not a mode: a modality that needs an argument declares it and the
// stream fails closed when it is missing.
type StreamOptions struct {
	Interval    time.Duration
	PackageName string
	// CDPEndpoint is an optional loopback CDP endpoint (a ws(s) debugger URL, or
	// an http(s) origin whose /json/list is read) that the console and network
	// modalities follow. When empty the device's current WebView attachment is
	// read, or for a local desktop transport a running browser's
	// DevToolsActivePort is discovered. It never opens or closes an attachment
	// and never mutates the page — the stream is a read.
	CDPEndpoint string
}

// StreamObservations runs a live, modality-selectable observation stream for one
// device until ctx is cancelled or publish returns an error. The selection is
// validated against the catalog; availability and the exact reason a modality
// cannot be followed are projected from the device's own declarations, so a
// selected-but-unavailable modality yields an honest gap event rather than a
// silently missing channel. It takes no lease: like the state observer, it is a
// read-only observation path on the selected transports.
func (s *Service) StreamObservations(ctx context.Context, deviceID string, modalities []string, options StreamOptions, publish func(ObservationEvent) error) error {
	selection, err := NormalizeObservationModalities(modalities)
	if err != nil {
		return err
	}
	// A selected modality that needs an argument fails closed before streaming,
	// so a caller never gets a plausible-looking empty channel.
	if err := ValidateObservationStreamSelection(selection, options); err != nil {
		return err
	}
	interval := options.Interval
	if interval <= 0 {
		interval = time.Second
	}
	if interval < 250*time.Millisecond {
		interval = 250 * time.Millisecond
	}
	options.Interval = interval
	// Project the catalog against the retained declaration once, so availability
	// and the gap reason come from data rather than a per-modality branch.
	surface, err := s.ObservationSurface(ctx, deviceID)
	if err != nil {
		return err
	}
	if guidance := observationStreamGuidance(surface, selection); len(guidance) > 0 {
		payload, marshalErr := json.Marshal(struct {
			References []strategy.GuidanceRef `json:"references"`
		}{References: guidance})
		if marshalErr != nil {
			return marshalErr
		}
		if err := publish(ObservationEvent{
			Modality: ModalityGuidance, Kind: ObservationKindGuidance,
			DeviceID: deviceID, ObservedAt: time.Now().UTC(), Data: payload,
		}); err != nil {
			return err
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	events := make(chan ObservationEvent, 64)

	var wg sync.WaitGroup
	// console and network share one CDP connection, so they are served by a
	// single source instead of one per modality (a debug surface allows one
	// page client).
	var cdpModalities []string
	for _, modality := range selection {
		if modality == strategy.ModalityConsole || modality == strategy.ModalityNetwork {
			cdpModalities = append(cdpModalities, modality)
			continue
		}
		status, transport := selectObservationTransport(surface, modality)
		wg.Add(1)
		go func(modality, transport string, status strategy.ObservationStatus) {
			defer wg.Done()
			s.runObservationSource(runCtx, deviceID, modality, transport, status, options, events)
		}(modality, transport, status)
	}
	if len(cdpModalities) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.streamCDP(runCtx, deviceID, cdpModalities, options, events)
		}()
	}
	go func() { wg.Wait(); close(events) }()

	for {
		select {
		case <-ctx.Done():
			return nil
		case event, open := <-events:
			if !open {
				return nil
			}
			if err := publish(event); err != nil {
				return err
			}
		}
	}
}

// observationStreamGuidance returns the deduplicated declared guidance for the
// transports that serve the selected modalities. A caller starting a stream
// receives only the docs for the path it chose, once.
func observationStreamGuidance(surface []TransportObservation, selection []string) []strategy.GuidanceRef {
	selected := make(map[string]bool, len(selection))
	for _, modality := range selection {
		selected[modality] = true
	}
	byPath := map[string]strategy.GuidanceRef{}
	for _, transport := range surface {
		serves := false
		for _, observation := range transport.Observations {
			if selected[observation.Modality] {
				serves = true
				break
			}
		}
		if !serves {
			continue
		}
		for _, reference := range transport.Guidance {
			if _, seen := byPath[reference.Path]; !seen {
				byPath[reference.Path] = reference
			}
		}
	}
	if len(byPath) == 0 {
		return nil
	}
	paths := make([]string, 0, len(byPath))
	for path := range byPath {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	out := make([]strategy.GuidanceRef, 0, len(paths))
	for _, path := range paths {
		out = append(out, byPath[path])
	}
	return out
}

// ValidateObservationStreamSelection fails closed when a selected live modality
// requires an argument that was not supplied. It is exported so an HTTP handler
// can refuse the request before it commits a streaming response; the stream
// repeats the check so a direct caller cannot bypass it.
func ValidateObservationStreamSelection(selection []string, options StreamOptions) error {
	for _, modality := range selection {
		if modality == strategy.ModalityLogs && strings.TrimSpace(options.PackageName) == "" {
			return fmt.Errorf("modality %q requires an exact package; pass ?package=<pkg> (device-control device follow --modality logs --package <pkg>)", modality)
		}
	}
	return nil
}

// selectObservationTransport returns the first transport where the modality is
// available, otherwise the first transport that declares the modality at all,
// plus that transport's projected status (which carries the reason). A live
// stream attempts the declared transport even when a retained declaration is
// stale, so it reports reality rather than refusing on an unprobed inventory.
func selectObservationTransport(surface []TransportObservation, modality string) (strategy.ObservationStatus, string) {
	var fallback strategy.ObservationStatus
	fallbackTransport := ""
	for _, transport := range surface {
		for _, status := range transport.Observations {
			if status.Modality != modality {
				continue
			}
			if status.Available {
				return status, transport.Transport
			}
			if fallback.Modality == "" {
				fallback, fallbackTransport = status, transport.Transport
			}
		}
	}
	return fallback, fallbackTransport
}

func (s *Service) runObservationSource(ctx context.Context, deviceID, modality, transport string, status strategy.ObservationStatus, options StreamOptions, events chan<- ObservationEvent) {
	// A modality with no direct device acquisition names the honest route and
	// never attempts a transport.
	if !status.Direct {
		s.emitObservation(ctx, events, ObservationEvent{
			Modality: modality, Kind: ObservationKindGap, DeviceID: deviceID,
			ObservedAt: time.Now().UTC(), Reason: observationGapReason(status), NextAction: status.NextAction,
		})
		return
	}
	if transport == "" {
		s.emitObservation(ctx, events, ObservationEvent{
			Modality: modality, Kind: ObservationKindGap, DeviceID: deviceID,
			ObservedAt: time.Now().UTC(), Reason: observationGapReason(status), NextAction: status.NextAction,
		})
		return
	}
	switch modality {
	case strategy.ModalityState:
		s.streamState(ctx, deviceID, transport, events)
	case strategy.ModalitySemantics:
		s.streamSemantics(ctx, deviceID, transport, options.Interval, events)
	case strategy.ModalityLogs:
		s.streamLogs(ctx, deviceID, transport, options.Interval, options.PackageName, events)
	case strategy.ModalityProperty:
		s.streamProperty(ctx, deviceID, transport, options.Interval, events)
	default:
		// A modality may be declared available and live without a device-side
		// streaming source yet; report that honestly instead of a silent channel.
		s.emitObservation(ctx, events, ObservationEvent{
			Modality: modality, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport,
			ObservedAt: time.Now().UTC(), Reason: "live follow is not implemented for this modality on a device transport",
			NextAction: observationAcquireHint(strategy.ObservationView{Verb: status.Verb, Endpoint: status.Endpoint}),
		})
	}
}

// errObservationStreamClosed is the internal signal a CDP emit uses to unwind
// the observer when the stream is already draining.
var errObservationStreamClosed = errors.New("observation stream closed")

// streamCDP follows the console and network modalities over one CDP session. It
// reads an attached WebView's CDP endpoint, or an explicit loopback endpoint the
// caller supplied, and emits one event per console/network occurrence tagged by
// its modality. It never opens or closes an attachment and never mutates the
// page: it is a read. When no CDP surface is available each selected modality
// gets an honest gap naming exactly how to acquire one, so a missing channel is
// never silent.
func (s *Service) streamCDP(ctx context.Context, deviceID string, modalities []string, options StreamOptions, events chan<- ObservationEvent) {
	selected := make(map[string]bool, len(modalities))
	for _, modality := range modalities {
		selected[modality] = true
	}
	var domains []string
	if selected[strategy.ModalityConsole] {
		domains = append(domains, "Runtime.enable", "Log.enable")
	}
	if selected[strategy.ModalityNetwork] {
		domains = append(domains, "Network.enable")
	}
	endpoint, ok, err := s.cdpEndpointForObservation(deviceID, options.CDPEndpoint)
	if err != nil {
		s.emitCDPGap(ctx, events, deviceID, modalities, err.Error(),
			"Pass a loopback `--cdp` endpoint of a browser or WebView started with remote debugging.")
		return
	}
	if !ok {
		s.emitCDPGap(ctx, events, deviceID, modalities,
			"no debug-enabled WebView is attached and no loopback browser session with remote debugging was discovered; console and network read a CDP surface",
			"Attach a WebView (`device-control device webview attach ...`), start Chrome/Chromium with `--remote-debugging-port=0` (optionally `--user-data-dir=<dir>`) on the local desktop, or pass a loopback `--cdp` endpoint.")
		return
	}
	wsURL, err := resolveCDPWebSocketURL(ctx, endpoint)
	if err != nil {
		s.emitCDPGap(ctx, events, deviceID, modalities, "the CDP endpoint is not reachable: "+err.Error(), "")
		return
	}
	err = observeCDP(ctx, wsURL, domains, func(observation CDPObservation) error {
		if !selected[observation.Modality] {
			return nil
		}
		payload, marshalErr := json.Marshal(map[string]any{"event": observation.Kind, "detail": json.RawMessage(observation.Data)})
		if marshalErr != nil {
			return nil
		}
		if !s.emitObservation(ctx, events, ObservationEvent{Modality: observation.Modality, Kind: ObservationKindChange, DeviceID: deviceID, Transport: "cdp", ObservedAt: time.Now().UTC(), Data: payload}) {
			return errObservationStreamClosed
		}
		return nil
	})
	if err != nil && !errors.Is(err, errObservationStreamClosed) && ctx.Err() == nil {
		s.emitCDPGap(ctx, events, deviceID, modalities, "the CDP session ended: "+err.Error(), "")
	}
}

func (s *Service) emitCDPGap(ctx context.Context, events chan<- ObservationEvent, deviceID string, modalities []string, reason, nextAction string) {
	for _, modality := range modalities {
		if !s.emitObservation(ctx, events, ObservationEvent{
			Modality: modality, Kind: ObservationKindGap, DeviceID: deviceID,
			ObservedAt: time.Now().UTC(), Reason: reason, NextAction: nextAction,
		}) {
			return
		}
	}
}

// streamState emits the current state snapshot on connect and then forwards the
// existing state change bus, tagged as the `state` modality. The shared observer
// starts and stops with the subscription.
func (s *Service) streamState(ctx context.Context, deviceID, transport string, events chan<- ObservationEvent) {
	if snapshot, ok := s.observationStateSnapshot(ctx, deviceID, transport); ok {
		if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityState, Kind: ObservationKindSnapshot, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Data: snapshot}) {
			return
		}
	}
	subscription, err := s.WatchDevice(deviceID, 64)
	if err != nil {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityState, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: "the device is not currently observable", NextAction: "Refresh the device and retry."})
		return
	}
	defer subscription.Cancel()
	for {
		select {
		case <-ctx.Done():
			return
		case event, open := <-subscription.Events:
			if !open {
				return
			}
			if event.DeviceID != deviceID {
				continue
			}
			data, err := json.Marshal(event)
			if err != nil {
				continue
			}
			if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityState, Kind: ObservationKindChange, DeviceID: deviceID, Transport: firstNonEmpty(event.Transport, transport), ObservedAt: event.ObservedAt, Data: data}) {
				return
			}
		}
	}
}

// observationStateSnapshot reads the current state once on the selected transport
// without a lease, so a follower sees the present value immediately instead of
// waiting for the first change. It never fails the stream; a failed read simply
// leaves the initial snapshot absent.
func (s *Service) observationStateSnapshot(parent context.Context, deviceID, transport string) (json.RawMessage, bool) {
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return nil, false
	}
	reader, ok := adapter.(strategy.StateReader)
	if !ok {
		return nil, false
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	state, err := reader.ReadState(ctx)
	if err != nil || !hasObservedDeviceState(state) {
		return nil, false
	}
	data, err := json.Marshal(state)
	if err != nil {
		return nil, false
	}
	return data, true
}

// streamSemantics polls the accessibility tree at the requested interval and
// emits a snapshot on the first read and a change whenever the tree differs. The
// digest keeps the stream quiet when nothing moved.
func (s *Service) streamSemantics(ctx context.Context, deviceID, transport string, interval time.Duration, events chan<- ObservationEvent) {
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalitySemantics, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: "selected transport is unavailable"})
		return
	}
	observer, ok := adapter.(strategy.SemanticObserver)
	if !ok {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalitySemantics, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: "this transport does not expose a semantic observer", NextAction: "Use a transport that declares `semantic-tree` and implements `SemanticObserver`."})
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var previous string
	var lastError string
	first := true
	for {
		snapshot, err := observer.ObserveSemantics(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			// Report a failure once and again only when the reason changes, so a
			// persistent error does not flood the stream.
			message := "semantic observation failed: " + err.Error()
			if message != lastError {
				if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalitySemantics, Kind: ObservationKindHealth, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: message}) {
					return
				}
				lastError = message
			}
		} else if data, err := json.Marshal(snapshot); err == nil {
			lastError = ""
			digest := observationDigest(data)
			if first || digest != previous {
				kind := ObservationKindChange
				if first {
					kind = ObservationKindSnapshot
				}
				if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalitySemantics, Kind: kind, DeviceID: deviceID, Transport: transport, ObservedAt: snapshot.ObservedAt, Data: data}) {
					return
				}
				previous, first = digest, false
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// streamLogs polls the bounded application log for one exact package and emits
// a snapshot on the first read and a change whenever the retained window
// differs. The digest keeps the stream quiet when nothing new was emitted, and
// the exact package is required so the channel is unambiguous.
func (s *Service) streamLogs(ctx context.Context, deviceID, transport string, interval time.Duration, packageName string, events chan<- ObservationEvent) {
	packageName = strings.TrimSpace(packageName)
	if packageName == "" {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityLogs, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: "the logs modality requires an exact package"})
		return
	}
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityLogs, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: "selected transport is unavailable"})
		return
	}
	reader, ok := adapter.(strategy.ApplicationLogReader)
	if !ok {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityLogs, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: "this transport does not expose an application log reader", NextAction: "Use a transport that declares `device-logs` and implements `ApplicationLogReader`."})
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var previous, lastError string
	first := true
	for {
		data, err := reader.ReadApplicationLogs(ctx, packageName)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			message := "application log read failed: " + err.Error()
			if message != lastError {
				if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityLogs, Kind: ObservationKindHealth, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: message}) {
					return
				}
				lastError = message
			}
		} else if lastError != "" {
			lastError = ""
		}
		if err == nil {
			digest := observationDigest(data)
			if first || digest != previous {
				kind := ObservationKindChange
				if first {
					kind = ObservationKindSnapshot
				}
				payload, marshalErr := json.Marshal(map[string]any{"package": packageName, "log": string(data)})
				if marshalErr == nil {
					if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityLogs, Kind: kind, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Data: payload}) {
						return
					}
					previous, first = digest, false
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// streamProperty polls every property the transport declares and emits a
// snapshot on the first read and a change whenever a property value differs, so
// a follower of a TV or receiver sees its application, volume and power move
// live. A transport without a property actuator, or one that declares no
// properties, yields an honest gap instead of silence.
func (s *Service) streamProperty(ctx context.Context, deviceID, transport string, interval time.Duration, events chan<- ObservationEvent) {
	emitGap := func(reason, nextAction string) {
		s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityProperty, Kind: ObservationKindGap, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: reason, NextAction: nextAction})
	}
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		emitGap("selected transport is unavailable", "")
		return
	}
	actuator, ok := adapter.(strategy.PropertyReader)
	if !ok {
		emitGap("this transport does not expose a property reader", "Use a transport that declares `property` and implements `PropertyReader`.")
		return
	}
	declaration, err := adapter.Describe(ctx)
	if err != nil {
		emitGap("the transport declaration could not be read", "")
		return
	}
	names := make([]string, 0, len(declaration.Properties))
	for _, property := range declaration.Properties {
		if name := strings.TrimSpace(property.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		emitGap("this transport declares no properties", "")
		return
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	previous := make(map[string]string, len(names))
	lastError := ""
	first := true
	for {
		for _, name := range names {
			value, readErr := actuator.GetProperty(ctx, name)
			if readErr != nil {
				if ctx.Err() != nil {
					return
				}
				message := "property read failed for " + name + ": " + readErr.Error()
				if message != lastError {
					if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityProperty, Kind: ObservationKindHealth, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Reason: message}) {
						return
					}
					lastError = message
				}
				continue
			}
			payload, marshalErr := json.Marshal(map[string]any{"property": name, "value": value})
			if marshalErr != nil {
				continue
			}
			digest := observationDigest(payload)
			if !first && digest == previous[name] {
				continue
			}
			kind := ObservationKindChange
			if first {
				kind = ObservationKindSnapshot
			}
			if !s.emitObservation(ctx, events, ObservationEvent{Modality: strategy.ModalityProperty, Kind: kind, DeviceID: deviceID, Transport: transport, ObservedAt: time.Now().UTC(), Data: payload}) {
				return
			}
			previous[name] = digest
			lastError = ""
		}
		first = false
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// emitObservation sends one event unless the stream is already cancelled. It
// reports whether the caller may continue.
func (s *Service) emitObservation(ctx context.Context, events chan<- ObservationEvent, event ObservationEvent) bool {
	if event.ObservedAt.IsZero() {
		event.ObservedAt = time.Now().UTC()
	}
	select {
	case events <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func observationGapReason(status strategy.ObservationStatus) string {
	if strings.TrimSpace(status.Reason) != "" {
		return status.Reason
	}
	return "this modality is not available on the device's current transports"
}

func observationAcquireHint(view strategy.ObservationView) string {
	if view.Verb != "" {
		return "Read it once with " + view.Verb + "."
	}
	if view.Endpoint != "" {
		return "Read it once at " + view.Endpoint + "."
	}
	return ""
}

func observationDigest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
