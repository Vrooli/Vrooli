package control

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

const (
	agentSessionMaxStreamEvents = 16
	agentSessionCDPWindow       = 4 * time.Second
	agentSessionCDPQuiet        = 350 * time.Millisecond
	agentSessionInlineImageMax  = 4 * 1024 * 1024
)

// compactAgentSessionObservation projects one selected live modality into a
// bounded, agent-readable summary. Every projector reports an honest reason
// and next action when the selected transport cannot serve it; state and
// semantics are direct reads, logs/property reuse the declared reader
// interfaces, console/network share the live CDP read channel, and screenshot
// reuses the evidence-owning capture flow.
func (s *Service) compactAgentSessionObservation(ctx context.Context, deviceID, actor, modality string, input AgentSessionObserveInput) AgentSessionObservationItem {
	item := AgentSessionObservationItem{Modality: modality}
	view, _ := strategy.Observation(modality)
	switch modality {
	case strategy.ModalityState:
		state, err := s.ReadDeviceState(ctx, deviceID)
		if err != nil {
			item.Status = "unavailable"
			item.Reason = err.Error()
			item.NextAction = view.Verb
			return item
		}
		data := map[string]any{}
		put := func(key string, value any) {
			if value != nil && value != "" && value != false && value != 0 {
				data[key] = value
			}
		}
		put("foreground_package", state.ForegroundPackage)
		put("screen_state", state.ScreenState)
		put("lock_state", state.LockState)
		put("orientation", state.Orientation)
		put("thermal_status", state.ThermalStatus)
		put("display_width", state.DisplayWidth)
		put("display_height", state.DisplayHeight)
		put("display_density", state.DisplayDensity)
		if state.BatteryLevel != nil {
			data["battery_level"] = *state.BatteryLevel
		}
		if state.Charging != nil {
			data["charging"] = *state.Charging
		}
		if len(state.Unavailable) > 0 {
			data["unavailable"] = state.Unavailable
		}
		data["observed_at"] = time.Now().UTC()
		item.Status = "available"
		item.Data = data
		return item
	case strategy.ModalitySemantics:
		snapshot, err := s.ObserveSemantics(ctx, deviceID, actor, "", "")
		if err != nil {
			item.Status = "unavailable"
			item.Reason = err.Error()
			item.NextAction = view.Endpoint
			return item
		}
		item.Status = "available"
		item.Data = compactSemanticSnapshot(snapshot)
		return item
	case strategy.ModalityLogs:
		return s.projectSessionLogs(ctx, deviceID, input)
	case strategy.ModalityProperty:
		return s.projectSessionProperties(ctx, deviceID)
	case strategy.ModalityConsole, strategy.ModalityNetwork:
		return s.projectSessionCDP(ctx, deviceID, modality, input)
	case strategy.ModalityScreenshot:
		return s.projectSessionScreenshot(ctx, deviceID, actor, input)
	default:
		item.Status = "not_projected"
		item.Reason = fmt.Sprintf("compact observation summary is not implemented for modality %q; use device follow for the live event stream", modality)
		if view.Verb != "" {
			item.NextAction = view.Verb
		} else {
			item.NextAction = view.Endpoint
		}
		return item
	}
}

func compactSemanticSnapshot(snapshot strategy.SemanticSnapshot) map[string]any {
	actionable := 0
	controls := make([]map[string]any, 0, agentSessionControlLimit)
	for _, element := range snapshot.Elements {
		if element.Enabled && (element.Clickable || element.Focusable || element.Editable) {
			actionable++
		}
		if len(controls) >= agentSessionControlLimit {
			continue
		}
		if !element.Enabled || (!element.Clickable && !element.Focusable && !element.Editable && element.Text == "") {
			continue
		}
		control := map[string]any{}
		put := func(key string, value any) {
			if value != nil && value != "" && value != false {
				control[key] = value
			}
		}
		put("text", element.Text)
		put("description", element.Description)
		put("resource_id", element.ResourceID)
		put("ref", element.Ref)
		put("class", element.Class)
		if element.Bounds[2] > element.Bounds[0] && element.Bounds[3] > element.Bounds[1] {
			control["bounds"] = element.Bounds
		}
		put("clickable", element.Clickable)
		put("focusable", element.Focusable)
		put("focused", element.Focused)
		put("enabled", element.Enabled)
		put("editable", element.Editable)
		put("scrollable", element.Scrollable)
		if element.Selected != nil {
			control["selected"] = *element.Selected
		}
		if element.Checked != nil {
			control["checked"] = *element.Checked
		}
		if element.TextRedacted {
			control["text_redacted"] = true
		}
		controls = append(controls, control)
	}
	omitted := 0
	if len(snapshot.Elements) > 0 {
		shown := len(controls)
		if shown < len(snapshot.Elements) {
			omitted = len(snapshot.Elements) - shown
		}
	}
	data := map[string]any{
		"element_count":    len(snapshot.Elements),
		"actionable_count": actionable,
		"truncated":        snapshot.Truncated,
		"controls":         controls,
		"omitted":          omitted,
		"observed_at":      snapshot.ObservedAt,
	}
	if snapshot.Source != "" {
		data["source"] = snapshot.Source
	}
	return data
}

// sessionObservationAdapter resolves the transport that declares and serves a
// modality through the same projected surface and selection rules the live
// stream uses, so the session projector never invents a separate transport
// policy.
func (s *Service) sessionObservationAdapter(ctx context.Context, deviceID, modality string) (strategy.Strategy, string, strategy.ObservationStatus, error) {
	view, _ := strategy.Observation(modality)
	surface, err := s.ObservationSurface(ctx, deviceID)
	if err != nil {
		return nil, "", strategy.ObservationStatus{}, err
	}
	status, transport := selectObservationTransport(surface, modality)
	if !status.Direct {
		reason := observationGapReason(status)
		if reason == "" {
			reason = view.Requirement
		}
		return nil, "", status, errors.New(reason)
	}
	if transport == "" {
		reason := observationGapReason(status)
		if reason == "" {
			reason = fmt.Sprintf("no transport declares the %s modality", modality)
		}
		return nil, "", status, errors.New(reason)
	}
	adapter, ok := s.strategyForFlow(deviceID, transport)
	if !ok {
		return nil, "", status, fmt.Errorf("selected transport %q is unavailable", transport)
	}
	return adapter, transport, status, nil
}

func (s *Service) projectSessionLogs(ctx context.Context, deviceID string, input AgentSessionObserveInput) AgentSessionObservationItem {
	item := AgentSessionObservationItem{Modality: strategy.ModalityLogs}
	view, _ := strategy.Observation(strategy.ModalityLogs)
	pkg := strings.TrimSpace(input.Package)
	if pkg == "" {
		item.Status = "needs_argument"
		item.Reason = `the logs modality requires an exact package; pass package=<pkg> or set the session context key package (or logs_package)`
		item.NextAction = view.Verb
		return item
	}
	adapter, transport, status, err := s.sessionObservationAdapter(ctx, deviceID, strategy.ModalityLogs)
	if err != nil {
		item.Status = "unavailable"
		item.Reason = err.Error()
		item.NextAction = firstNonEmpty(status.NextAction, view.Verb)
		return item
	}
	reader, ok := adapter.(strategy.ApplicationLogReader)
	if !ok {
		item.Status = "unavailable"
		item.Reason = "this transport does not expose an application log reader"
		item.NextAction = "Use a transport that declares `device-logs` and implements `ApplicationLogReader`."
		return item
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	data, err := reader.ReadApplicationLogs(readCtx, pkg)
	if err != nil {
		item.Status = "unavailable"
		item.Reason = "application log read failed: " + err.Error()
		item.NextAction = view.Verb
		return item
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	rawLines := strings.Split(text, "\n")
	lines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	truncated := false
	if len(lines) > agentSessionMaxLogLines {
		lines = lines[len(lines)-agentSessionMaxLogLines:]
		truncated = true
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if cut, cutOff := truncateObservationText(line, agentSessionMaxLogLineLen); cutOff {
			truncated = true
			line = cut
		}
		out = append(out, line)
	}
	item.Status = "available"
	item.Data = map[string]any{
		"package": pkg, "line_count": len(lines), "lines": out, "truncated": truncated,
		"transport": transport, "observed_at": time.Now().UTC(),
	}
	return item
}

func (s *Service) projectSessionProperties(ctx context.Context, deviceID string) AgentSessionObservationItem {
	item := AgentSessionObservationItem{Modality: strategy.ModalityProperty}
	view, _ := strategy.Observation(strategy.ModalityProperty)
	adapter, transport, status, err := s.sessionObservationAdapter(ctx, deviceID, strategy.ModalityProperty)
	if err != nil {
		item.Status = "unavailable"
		item.Reason = err.Error()
		item.NextAction = firstNonEmpty(status.NextAction, view.Verb)
		return item
	}
	reader, ok := adapter.(strategy.PropertyReader)
	if !ok {
		item.Status = "unavailable"
		item.Reason = "this transport does not expose a property reader"
		item.NextAction = "Use a transport that declares `property` and implements `PropertyReader`."
		return item
	}
	readCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	declaration, err := adapter.Describe(readCtx)
	if err != nil {
		item.Status = "unavailable"
		item.Reason = "the transport declaration could not be read"
		return item
	}
	names := make([]string, 0, len(declaration.Properties))
	for _, property := range declaration.Properties {
		if name := strings.TrimSpace(property.Name); name != "" {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		item.Status = "unavailable"
		item.Reason = "this transport declares no properties"
		return item
	}
	truncated := false
	if len(names) > agentSessionMaxProperty {
		names = names[:agentSessionMaxProperty]
		truncated = true
	}
	values := map[string]any{}
	unavailable := map[string]string{}
	for _, name := range names {
		value, readErr := reader.GetProperty(readCtx, name)
		if readErr != nil {
			unavailable[name] = readErr.Error()
			continue
		}
		values[name] = boundObservationValue(value, 0)
	}
	if len(values) == 0 {
		item.Status = "unavailable"
		item.Reason = "no declared property could be read"
		item.Data = map[string]any{"unavailable": unavailable}
		return item
	}
	item.Status = "available"
	data := map[string]any{
		"properties": values, "count": len(values), "truncated": truncated,
		"transport": transport, "observed_at": time.Now().UTC(),
	}
	if len(unavailable) > 0 {
		data["unavailable"] = unavailable
	}
	item.Data = data
	return item
}

func (s *Service) projectSessionCDP(ctx context.Context, deviceID, modality string, input AgentSessionObserveInput) AgentSessionObservationItem {
	item := AgentSessionObservationItem{Modality: modality}
	view, _ := strategy.Observation(modality)
	streamCtx, cancel := context.WithTimeout(ctx, agentSessionCDPWindow)
	defer cancel()
	var events []ObservationEvent
	var gap *ObservationEvent
	var quietTimer *time.Timer
	defer func() {
		if quietTimer != nil {
			quietTimer.Stop()
		}
	}()
	limitReached := false
	publish := func(event ObservationEvent) error {
		if event.Modality == ModalityGuidance {
			return nil
		}
		if event.Kind == ObservationKindGap || event.Kind == ObservationKindHealth {
			copied := event
			gap = &copied
			return errObservationStreamClosed
		}
		events = append(events, event)
		if len(events) >= agentSessionMaxStreamEvents {
			limitReached = true
			return errObservationStreamClosed
		}
		if len(events) == 1 {
			quietTimer = time.AfterFunc(agentSessionCDPQuiet, cancel)
		}
		return nil
	}
	err := s.StreamObservations(streamCtx, deviceID, []string{modality}, StreamOptions{CDPEndpoint: input.CDPEndpoint}, publish)
	if gap != nil {
		item.Status = "unavailable"
		item.Reason = gap.Reason
		if item.Reason == "" {
			item.Reason = fmt.Sprintf("%s observation is unavailable", modality)
		}
		item.NextAction = firstNonEmpty(gap.NextAction, view.Verb)
		return item
	}
	if len(events) == 0 {
		item.Status = "unavailable"
		item.Reason = fmt.Sprintf("no %s event was observed within %s", modality, agentSessionCDPWindow)
		item.NextAction = view.Verb
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, errObservationStreamClosed) {
			item.Reason = err.Error()
		}
		return item
	}
	out := make([]map[string]any, 0, len(events))
	for _, event := range events {
		entry := map[string]any{"kind": event.Kind}
		var payload struct {
			Event  string          `json:"event"`
			Detail json.RawMessage `json:"detail"`
		}
		if json.Unmarshal(event.Data, &payload) == nil && (payload.Event != "" || len(payload.Detail) > 0) {
			if payload.Event != "" {
				entry["event"] = payload.Event
			}
			if len(payload.Detail) > 0 {
				entry["detail"] = boundObservationJSON(payload.Detail)
			}
		} else if len(event.Data) > 0 {
			entry["detail"] = boundObservationJSON(event.Data)
		}
		out = append(out, entry)
	}
	item.Status = "available"
	item.Data = map[string]any{
		"events": out, "event_count": len(out), "truncated": limitReached,
		"observed_at": time.Now().UTC(),
	}
	return item
}

func (s *Service) projectSessionScreenshot(ctx context.Context, deviceID, actor string, input AgentSessionObserveInput) AgentSessionObservationItem {
	item := AgentSessionObservationItem{Modality: strategy.ModalityScreenshot}
	view, _ := strategy.Observation(strategy.ModalityScreenshot)
	timeout := 25 * time.Second
	if input.ImageTimeout > 0 {
		timeout = time.Duration(input.ImageTimeout) * time.Millisecond
	}
	captureCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	result, err := s.Capture(captureCtx, CaptureRequest{Device: deviceID, Kind: strategy.ModalityScreenshot, Actor: actor})
	if err != nil {
		item.Status = "unavailable"
		item.Reason = err.Error()
		item.NextAction = view.Verb
		return item
	}
	if result.Disposition != "passed" || len(result.Evidence) == 0 {
		item.Status = "unavailable"
		item.Reason = "screenshot capture did not pass"
		if len(result.Chapters) > 0 {
			item.Reason = result.Chapters[len(result.Chapters)-1].Message
		}
		item.NextAction = view.Verb
		return item
	}
	ref := result.Evidence[0]
	data := map[string]any{
		"evidence_id": ref.ID, "kind": ref.Kind, "sha256": ref.SHA256,
		"size_bytes": ref.SizeBytes, "redaction_verified": ref.RedactionVerified,
		"observed_at": time.Now().UTC(),
	}
	if ref.Capture != nil {
		data["width"] = ref.Capture.Width
		data["height"] = ref.Capture.Height
		if ref.Capture.FreshnessMS != nil {
			data["freshness_ms"] = *ref.Capture.FreshnessMS
		}
		if ref.Capture.CaptureAt != nil {
			data["captured_at"] = *ref.Capture.CaptureAt
		}
		if ref.Capture.Transport != "" {
			data["transport"] = ref.Capture.Transport
		}
	}
	if input.InlineImage {
		stream, _, openErr := s.OpenArtifact(ctx, ref.ID)
		if openErr != nil {
			data["inline_error"] = "evidence could not be read: " + openErr.Error()
		} else {
			raw, readErr := io.ReadAll(io.LimitReader(stream, agentSessionInlineImageMax+1))
			stream.Close()
			switch {
			case readErr != nil:
				data["inline_error"] = "evidence read failed: " + readErr.Error()
			case len(raw) > agentSessionInlineImageMax:
				data["inline_error"] = fmt.Sprintf("evidence exceeds the %d-byte inline bound; fetch it by evidence_id", agentSessionInlineImageMax)
			default:
				mediaType := http.DetectContentType(raw)
				data["media_type"] = mediaType
				data["inline_image"] = "data:" + mediaType + ";base64," + base64.StdEncoding.EncodeToString(raw)
			}
		}
	} else {
		item.NextAction = "Fetch the image from /api/v1/evidence/{id} or request inline_image=true for a bounded data URL."
	}
	item.Status = "available"
	item.Data = data
	return item
}

func truncateObservationText(value string, max int) (string, bool) {
	if len(value) <= max {
		return value, false
	}
	return value[:max] + "…", true
}

func boundObservationJSON(raw json.RawMessage) any {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		cut, _ := truncateObservationText(string(raw), 400)
		return cut
	}
	return boundObservationValue(value, 0)
}

func boundObservationValue(value any, depth int) any {
	if depth > 4 {
		return nil
	}
	switch typed := value.(type) {
	case string:
		cut, _ := truncateObservationText(typed, 400)
		return cut
	case []any:
		if len(typed) > 20 {
			typed = typed[:20]
		}
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, boundObservationValue(item, depth+1))
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		count := 0
		for key, item := range typed {
			if count >= 32 {
				break
			}
			out[key] = boundObservationValue(item, depth+1)
			count++
		}
		return out
	case float64, bool, nil:
		return typed
	default:
		return fmt.Sprint(typed)
	}
}
