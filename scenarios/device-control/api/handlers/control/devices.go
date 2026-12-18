package control

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/lifecycle"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

func (h *handler) listDevices(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("cached") == "true" {
		write(w, http.StatusOK, map[string]any{"devices": h.service.CachedDevices()})
		return
	}
	write(w, http.StatusOK, map[string]any{"devices": h.service.StoredDevices()})
}

func (h *handler) deviceRelations(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, map[string]any{"candidates": h.service.CorrelationCandidates(r.Context())})
}

func (h *handler) deviceDiagnostics(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, map[string]any{"devices": h.service.DiagnosticDevices(r.Context())})
}

func (h *handler) describeDevice(w http.ResponseWriter, r *http.Request) {
	device, err := h.service.DescribeDevice(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device": device})
}

func (h *handler) deviceState(w http.ResponseWriter, r *http.Request) {
	state, err := h.service.ReadDeviceState(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusConflict, "device_state_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, state)
}

func (h *handler) holdControllerState(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Actor      string                   `json:"actor"`
		LeaseToken string                   `json:"lease_token"`
		Transport  string                   `json:"transport"`
		State      strategy.ControllerState `json:"state"`
		HoldMS     int64                    `json:"hold_ms"`
		DeadlineMS int64                    `json:"deadline_ms,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "controller hold request is invalid")
		return
	}
	if in.HoldMS < 1 || in.HoldMS > 10_000 || in.DeadlineMS < 0 || in.DeadlineMS > 30_000 {
		writeError(w, http.StatusBadRequest, "invalid_request", "hold_ms must be 1..10000 and deadline_ms must be 0..30000")
		return
	}
	result, err := h.service.HoldControllerState(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.Transport, in.State, time.Duration(in.HoldMS)*time.Millisecond, time.Duration(in.DeadlineMS)*time.Millisecond)
	if err != nil {
		write(w, http.StatusConflict, map[string]any{"result": result, "error": map[string]any{"code": "controller_state_failed", "message": err.Error()}})
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) clearControllerState(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Actor      string `json:"actor"`
		LeaseToken string `json:"lease_token"`
		Transport  string `json:"transport"`
		DeadlineMS int64  `json:"deadline_ms,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "controller clear request is invalid")
		return
	}
	if in.DeadlineMS < 0 || in.DeadlineMS > 30_000 {
		writeError(w, http.StatusBadRequest, "invalid_request", "deadline_ms must be 0..30000")
		return
	}
	result, err := h.service.ClearControllerState(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.Transport, time.Duration(in.DeadlineMS)*time.Millisecond)
	if err != nil {
		write(w, http.StatusConflict, map[string]any{"result": result, "error": map[string]any{"code": "controller_clear_failed", "message": err.Error()}})
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) tvHardware(w http.ResponseWriter, r *http.Request) {
	result, err := h.service.InspectTVHardware(r.Context(), mux.Vars(r)["id"], r.URL.Query().Get("transport"))
	if err != nil {
		write(w, http.StatusConflict, map[string]any{"status": "unavailable", "message": err.Error()})
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) selectTVInput(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Actor      string `json:"actor"`
		LeaseToken string `json:"lease_token"`
		Transport  string `json:"transport"`
		InputID    string `json:"input_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "TV input selection request is invalid")
		return
	}
	result, err := h.service.SelectTVInput(r.Context(), internal.TVInputSelectionRequest{DeviceID: mux.Vars(r)["id"], Actor: in.Actor, LeaseToken: in.LeaseToken, Transport: in.Transport, InputID: in.InputID})
	if err != nil {
		write(w, http.StatusConflict, map[string]any{"result": result, "error": map[string]any{"code": "tv_input_selection_failed", "message": err.Error()}})
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) deviceSemantics(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Actor      string `json:"actor"`
		LeaseToken string `json:"lease_token"`
		Transport  string `json:"transport"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "semantic observation request is invalid")
		return
	}
	result, err := h.service.ObserveSemantics(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.Transport)
	if err != nil {
		writeError(w, http.StatusConflict, "semantic_observation_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, result)
}

// Neither a URL nor a read capability authorizes a scan. Keep endpoint
// selection server-side and reject ambiguous or unbounded input.
func readDeviceRequest(w http.ResponseWriter, r *http.Request, request any) bool {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if r.URL.RawQuery != "" || err != nil || !singleRequestObject(data) || d.Decode(request) != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "Send one valid device request in the body.")
		return false
	}
	return true
}

// encoding/json accepts repeated struct keys (including case variants) and
// silently applies the last one. A second scope must not broaden consent.
func singleRequestObject(data []byte) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	if first, _ := d.Token(); first != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || name != strings.ToLower(name) || seen[name] || d.Decode(new(json.RawMessage)) != nil {
			return false
		}
		seen[name] = true
	}
	last, err := d.Token()
	return err == nil && last == json.Delim('}') && d.Decode(new(any)) == io.EOF
}

func emptyDeviceRequest(w http.ResponseWriter, r *http.Request) bool {
	if r.ContentLength == 0 && r.URL.RawQuery == "" {
		return true
	}
	return readDeviceRequest(w, r, &struct{}{})
}

func (h *handler) discoverDevices(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Scope    string   `json:"scope"`
		DeviceID string   `json:"device_id"`
		Timeout  int      `json:"timeout_seconds"`
		Services []string `json:"services"`
	}
	if !readDeviceRequest(w, r, &in) {
		return
	}
	if in.Timeout < 0 || in.Timeout > 30 || (in.Scope == "nearby" && in.DeviceID != "") || (in.Scope != "nearby" && len(in.Services) > 0) {
		writeError(w, http.StatusBadRequest, "invalid_request", "Choose a discovery scope and a timeout up to 30 seconds.")
		return
	}
	if in.Timeout == 0 {
		in.Timeout = 10
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(in.Timeout)*time.Second)
	defer cancel()
	if in.Scope != "nearby" {
		devices, err := h.service.DiscoverDevices(ctx, in.Scope, in.DeviceID)
		if errors.Is(err, internal.ErrDeviceTargetUnavailable) {
			writeError(w, http.StatusConflict, "device_unavailable", "That receiver is no longer available. Search again to choose a device.")
			return
		}
		if errors.Is(err, internal.ErrDiscoveryScope) {
			writeError(w, http.StatusBadRequest, "invalid_scope", err.Error())
			return
		}
		if err != nil {
			writeError(w, http.StatusServiceUnavailable, "discovery_unavailable", "Device discovery did not finish. Check the selected connection and try again.")
			return
		}
		write(w, http.StatusOK, map[string]any{"devices": devices})
		return
	}
	services, err := h.service.DiscoverLAN(ctx, in.Services...)
	if errors.Is(err, internal.ErrDiscoveryScope) {
		writeError(w, http.StatusBadRequest, "invalid_scope", err.Error())
		return
	}
	if err != nil && len(services) == 0 {
		write(w, http.StatusServiceUnavailable, map[string]any{"services": services, "health": "unreachable", "reason": err.Error()})
		return
	}
	rungs := h.service.NearbyChecks(services, err)
	response := map[string]any{"services": services, "report": map[string]any{"kind": "google-tv", "rungs": rungs, "first_next_action": internal.FirstOnboardingAction(rungs)}}
	if err != nil {
		response["health"] = "degraded"
		response["reason"] = err.Error()
	}
	write(w, http.StatusOK, response)
}

type pairRequest struct {
	PairingID string `json:"pairing_id"`
	PIN       string `json:"pin"`
}

func (h *handler) startPairDevice(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Pairing requires the device owner.")
		return
	}
	if !emptyDeviceRequest(w, r) {
		return
	}
	id := mux.Vars(r)["id"]
	pairingID, err := h.service.BeginPairDevice(r.Context(), owner, id)
	if err != nil {
		writeError(w, http.StatusConflict, "pairing_start_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"pairing_started": true, "pairing_id": pairingID, "device_id": id, "transport": "android-tv-remote"})
}

func (h *handler) finishPairDevice(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Pairing requires the device owner.")
		return
	}
	var in pairRequest
	if !readDeviceRequest(w, r, &in) {
		return
	}
	if in.PairingID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "A pairing ID is required.")
		return
	}
	id := mux.Vars(r)["id"]
	if strings.HasSuffix(r.URL.Path, "/cancel") {
		if err := h.service.CancelPairDevice(owner, id, in.PairingID); err != nil {
			writeError(w, http.StatusConflict, "pairing_close_failed", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	result, err := h.service.CompletePairDevice(r.Context(), owner, id, in.PairingID, []byte(strings.TrimSpace(in.PIN)))
	if err != nil {
		writeError(w, http.StatusConflict, "pairing_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"paired": true, "device_id": id, "outcome": result.Outcome, "transport": result.Transport, "detail": result.Detail})
}

func (h *handler) actuateDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		internal.DirectActuation
		Actor      string `json:"actor"`
		LeaseToken string `json:"lease_token"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "actuation request is invalid")
		return
	}
	record, err := h.service.ActuateDevice(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.DirectActuation)
	if err != nil {
		writeError(w, http.StatusConflict, leaseErrorCode(err), err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"audit": record, "interactive": true, "evidence_backed": false})
}

func (h *handler) appLifecycle(w http.ResponseWriter, r *http.Request) {
	var in internal.AppLifecycleOperation
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "app lifecycle request is invalid")
		return
	}
	response, err := h.service.ExecuteAppLifecycle(r.Context(), mux.Vars(r)["id"], in)
	if err != nil {
		code, status := "app_lifecycle_failed", http.StatusConflict
		if strings.Contains(err.Error(), "requires explicit confirmation") {
			code, status = "confirmation_required", http.StatusPreconditionRequired
		} else if errors.As(err, new(*strategy.UnsupportedCapabilityError)) || errors.As(err, new(*strategy.AvailabilityError)) {
			code = "capability_unavailable"
		}
		write(w, status, map[string]any{"status": "failed", "code": code, "message": err.Error(), "response": response})
		return
	}
	write(w, http.StatusOK, response)
}

func (h *handler) confirmRelation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CandidateID string `json:"candidate_id"`
		Force       bool   `json:"force"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "relation confirmation request is invalid")
		return
	}
	confirmation, err := h.service.ConfirmRelation(r.Context(), in.CandidateID, in.Force)
	if err != nil {
		writeError(w, http.StatusConflict, "relation_confirm_failed", err.Error())
		return
	}
	write(w, http.StatusOK, confirmation)
}

func (h *handler) volumeDevice(w http.ResponseWriter, r *http.Request) {
	var in internal.VolumeRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "volume request is invalid")
		return
	}
	in.Device = mux.Vars(r)["id"]
	result, err := h.service.ExecuteVolume(r.Context(), in)
	if err != nil {
		status := http.StatusConflict
		code := "volume_operation_failed"
		var typed *internal.VolumeError
		if errors.As(err, &typed) && typed.Class == "invalid_input" {
			status, code = http.StatusBadRequest, "invalid_request"
		}
		write(w, status, map[string]any{"result": result, "error": map[string]any{"code": code, "message": safeVolumeError(err)}})
		return
	}
	write(w, http.StatusOK, result)
}

func safeVolumeError(err error) string {
	if err == nil {
		return "volume operation failed"
	}
	var typed *internal.VolumeError
	if errors.As(err, &typed) {
		return typed.Message
	}
	var availability *strategy.AvailabilityError
	if errors.As(err, &availability) && availability.Reason != "" {
		return availability.Reason
	}
	if errors.Is(err, internal.ErrVolumeSessionLost) {
		return "volume session was refreshed once but the transport did not complete the operation"
	}
	return "volume operation failed; inspect the typed result and next action"
}

func (h *handler) mergeDevice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		MemberID string `json:"member_id"`
		Claim    string `json:"claim"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "merge request is invalid")
		return
	}
	device, err := h.service.MergeDevices(r.Context(), mux.Vars(r)["id"], in.MemberID, in.Claim)
	if err != nil {
		writeError(w, http.StatusConflict, "identity_merge_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device": device, "merged": true})
}

func (h *handler) splitDevice(w http.ResponseWriter, r *http.Request) {
	devices, err := h.service.SplitDevice(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusConflict, "identity_split_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"devices": devices, "split": true})
}

func (h *handler) deviceEvents(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	subscription, err := h.service.WatchDevice(id, 32)
	if err != nil {
		writeError(w, http.StatusConflict, "device_unavailable", "Refresh this device before observing events.")
		return
	}
	defer subscription.Cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Connection", "keep-alive")
	response := http.NewResponseController(w)
	_ = response.SetWriteDeadline(time.Now().Add(3 * time.Second))
	if response.Flush() != nil {
		return
	}
	closing := lifecycle.Closing(r.Context())
	for {
		select {
		case <-closing:
			return
		case <-r.Context().Done():
			return
		case event, open := <-subscription.Events:
			if !open {
				return
			}
			if event.DeviceID != id {
				continue
			}
			payload, err := json.Marshal(event)
			if err != nil {
				continue
			}
			_ = response.SetWriteDeadline(time.Now().Add(3 * time.Second))
			if _, err := w.Write(append(append([]byte("data: "), payload...), '\n', '\n')); err != nil || response.Flush() != nil {
				return
			}
		}
	}
}

type webViewAttachRequest struct {
	Actor      string `json:"actor"`
	LeaseToken string `json:"lease_token"`
	Package    string `json:"package"`
	Transport  string `json:"transport,omitempty"`
}

func (h *handler) attachWebView(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in webViewAttachRequest
	if !readDeviceRequest(w, r, &in) {
		return
	}
	endpoint, err := h.service.AttachWebView(r.Context(), mux.Vars(r)["id"], in.Actor, in.LeaseToken, in.Package, in.Transport)
	if err != nil {
		var recovery *internal.WebViewAttachmentRecoveryError
		if errors.As(err, &recovery) {
			write(w, http.StatusConflict, map[string]any{"attachment_id": recovery.AttachmentID, "error": map[string]any{"code": "webview_cleanup_pending", "message": "The attachment needs owner cleanup before it can run again."}})
			return
		}
		writeError(w, http.StatusConflict, leaseErrorCode(err), "Check the device lease and open a single debug-enabled WebView in the requested app.")
		return
	}
	// The engine resolves the private forward from this one-use attachment.
	// A caller cannot choose or retain a raw debugging connection.
	write(w, http.StatusOK, map[string]any{"endpoint": map[string]string{
		"attachment_id": endpoint.AttachmentID, "renderer_id": endpoint.RendererID, "renderer_url": endpoint.RendererURL,
	}})
}

type webViewRecoveryRequest struct {
	LeaseToken   string `json:"lease_token"`
	AttachmentID string `json:"attachment_id,omitempty"`
}

func (h *handler) forgetWebViewOwnershipConflict(w http.ResponseWriter, r *http.Request) {
	var in webViewRecoveryRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "WebView recovery request is invalid")
		return
	}
	if err := h.service.ForgetWebViewOwnershipConflict(r.Context(), mux.Vars(r)["id"], in.LeaseToken, in.AttachmentID); err != nil {
		writeError(w, http.StatusConflict, leaseErrorCode(err), err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"forgotten": true, "forward_action": "none"})
}

func (h *handler) listWebViewAttachmentRecoveries(w http.ResponseWriter, r *http.Request) {
	var in webViewRecoveryRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "WebView recovery request is invalid")
		return
	}
	items, err := h.service.ListWebViewAttachmentRecoveries(r.Context(), mux.Vars(r)["id"], in.LeaseToken)
	if err != nil {
		writeError(w, http.StatusForbidden, leaseErrorCode(err), "WebView recovery requires the original live device lease")
		return
	}
	write(w, http.StatusOK, map[string]any{"attachments": items})
}

func (h *handler) forgetDevice(w http.ResponseWriter, r *http.Request) {
	forgotten, err := h.service.ForgetDevice(r.Context(), mux.Vars(r)["id"])
	if errors.Is(err, internal.ErrDeviceTargetBusy) {
		writeError(w, http.StatusConflict, "device_busy", "Release the active device session before removing this device.")
		return
	}
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "forget_failed", "Device removal could not be saved.")
		return
	}
	if !forgotten {
		writeError(w, http.StatusNotFound, "device_not_found", "unknown device "+mux.Vars(r)["id"])
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *handler) promoteDevice(w http.ResponseWriter, r *http.Request) {
	device, err := h.service.PromoteWireless(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusConflict, "wireless_promotion_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device": device, "transport": device.Transport})
}

func (h *handler) reconnectDevice(w http.ResponseWriter, r *http.Request) {
	if !emptyDeviceRequest(w, r) {
		return
	}
	device, err := h.service.ReconnectDevice(r.Context(), mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusConflict, "reconnect_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device": device, "transport": device.Transport})
}

type connectRequest struct {
	Kind string `json:"kind"`
}

type onboardNetworkRequest struct {
	Endpoint string `json:"endpoint"`
	AttachTo string `json:"attach_to,omitempty"`
}

// onboardNetworkDevice adopts a directly-addressable Android ADB endpoint
// (classic TCP 5555 for a TV/box, or Wireless Debugging/TLS) as a governed
// device. The durable identity is derived from the verified hardware serial, so
// the network address is never treated as the device identity.
func (h *handler) onboardNetworkDevice(w http.ResponseWriter, r *http.Request) {
	var in onboardNetworkRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	device, err := h.service.OnboardNetworkADB(r.Context(), in.Endpoint)
	if err != nil {
		writeError(w, http.StatusConflict, "network_onboarding_failed", err.Error())
		return
	}
	response := map[string]any{"device": device, "transport": device.Transport}
	if attachTo := strings.TrimSpace(in.AttachTo); attachTo != "" {
		confirmation, confirmErr := h.service.AttachNetworkTransport(r.Context(), device.ID, attachTo)
		if confirmErr != nil {
			response["attach_error"] = confirmErr.Error()
			response["next_actions"] = []string{"device-control device relations", "device-control device relation-confirm <candidate-id>"}
		} else {
			response["attached"] = confirmation
		}
	}
	write(w, http.StatusOK, response)
}

type pairWirelessRequest struct {
	Endpoint string `json:"endpoint,omitempty"`
	Code     string `json:"code"`
}

// pairWirelessDevice completes Android's one-time wireless-debugging pairing
// with the six-digit code shown on the phone, then adopts the paired phone as a
// governed device. The pairing address is discovered over mDNS when omitted.
func (h *handler) pairWirelessDevice(w http.ResponseWriter, r *http.Request) {
	var in pairWirelessRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	device, err := h.service.PairWireless(r.Context(), in.Endpoint, in.Code)
	if err != nil {
		writeError(w, http.StatusConflict, "wireless_pairing_failed", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device": device, "transport": device.Transport})
}

func (h *handler) connectDevice(w http.ResponseWriter, r *http.Request) {
	var in connectRequest
	if !readDeviceRequest(w, r, &in) {
		return
	}
	rungs := h.service.OnboardingLive(r.Context(), in.Kind)
	next := internal.FirstOnboardingAction(rungs)
	write(w, http.StatusOK, map[string]any{"kind": strings.ToLower(in.Kind), "rungs": rungs, "first_next_action": next})
}
