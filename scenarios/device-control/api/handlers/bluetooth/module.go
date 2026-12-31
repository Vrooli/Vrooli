// Package bluetooth exposes the host Bluetooth adapter surface for pairing a
// controller inside Device Control. Discovery is bounded and auto-stops; pairing
// is one explicit request for one device and never scans in the background.
package bluetooth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/mux"

	hostbluetooth "github.com/vrooli/vrooli/scenarios/device-control/api/internal/bluetooth"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
)

const (
	discoveryWindow = 60 * time.Second
	pairTimeout     = 45 * time.Second
)

var Endpoints = []module.EndpointDescriptor{
	{ID: "bluetooth_status", Path: "/api/v1/bluetooth", Method: "GET", Summary: "Read the host Bluetooth adapter state and discovery window", Category: "bluetooth", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "bluetooth_devices", Path: "/api/v1/bluetooth/devices", Method: "GET", Summary: "List nearby and paired Bluetooth devices, controllers first", Category: "bluetooth", RESTException: module.ThirdPartyJSONREST("GET")},
	{ID: "bluetooth_discovery", Path: "/api/v1/bluetooth/discovery", Method: "POST", Summary: "Start or stop a bounded Bluetooth discovery window", Category: "bluetooth", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "bluetooth_pair", Path: "/api/v1/bluetooth/pair", Method: "POST", Summary: "Pair, trust and connect one Bluetooth device by address", Category: "bluetooth", RESTException: module.ThirdPartyJSONREST("POST")},
	{ID: "bluetooth_forget", Path: "/api/v1/bluetooth/devices/{address}", Method: "DELETE", Summary: "Remove one paired Bluetooth device from the host adapter", Category: "bluetooth", RESTException: module.ThirdPartyJSONREST("DELETE")},
}

type handler struct {
	backend hostbluetooth.Backend
	mu      sync.Mutex
	timer   *time.Timer
	active  bool
	window  time.Duration
}

// Module mounts the Bluetooth routes with the real host backend.
func Module(backend hostbluetooth.Backend) module.Module {
	return moduleWithWindow(backend, discoveryWindow)
}

func moduleWithWindow(backend hostbluetooth.Backend, window time.Duration) module.Module {
	if backend == nil {
		backend = hostbluetooth.NewBlueZ()
	}
	if window <= 0 {
		window = discoveryWindow
	}
	h := &handler{backend: backend, window: window}
	return module.Module{Name: "bluetooth", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/bluetooth", h.status).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/bluetooth/devices", h.devices).Methods(http.MethodGet)
		r.HandleFunc("/api/v1/bluetooth/discovery", h.discovery).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/bluetooth/pair", h.pair).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/bluetooth/devices/{address}", h.forget).Methods(http.MethodDelete)
	}}
}

func authorize(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := operator.Authorize(r); !ok {
		writeProblem(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return false
	}
	return true
}

func (h *handler) status(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	info, err := h.backend.Adapter(r.Context())
	if err != nil {
		writeBluetoothError(w, err)
		return
	}
	active, until := h.discoveryState()
	writeJSON(w, http.StatusOK, map[string]any{
		"adapter": info, "discovering": active || info.Discovering,
		"auto_stop_seconds": int(h.window / time.Second), "auto_stop_at": until,
	})
}

func (h *handler) discoveryState() (bool, *time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.active {
		return false, nil
	}
	until := time.Now().UTC().Add(h.window)
	return true, &until
}

func (h *handler) devices(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	devices, err := h.backend.Devices(r.Context())
	if err != nil {
		writeBluetoothError(w, err)
		return
	}
	includeAll := r.URL.Query().Get("all") == "1" || strings.EqualFold(r.URL.Query().Get("all"), "true")
	filtered := make([]hostbluetooth.Device, 0, len(devices))
	for _, device := range devices {
		if includeAll || device.Controller || device.Paired {
			filtered = append(filtered, device)
		}
	}
	active, until := h.discoveryState()
	writeJSON(w, http.StatusOK, map[string]any{
		"devices": filtered, "all": includeAll, "discovering": active, "auto_stop_at": until,
	})
}

func (h *handler) discovery(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var input struct {
		Action string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
		writeProblem(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON")
		return
	}
	switch strings.ToLower(strings.TrimSpace(input.Action)) {
	case "start":
		if err := h.backend.StartDiscovery(r.Context()); err != nil {
			writeBluetoothError(w, err)
			return
		}
		h.mu.Lock()
		if h.timer != nil {
			h.timer.Stop()
		}
		h.active = true
		h.timer = time.AfterFunc(h.window, h.stopOnTimeout)
		h.mu.Unlock()
	case "stop":
		if err := h.backend.StopDiscovery(r.Context()); err != nil {
			writeBluetoothError(w, err)
			return
		}
		h.mu.Lock()
		if h.timer != nil {
			h.timer.Stop()
			h.timer = nil
		}
		h.active = false
		h.mu.Unlock()
	default:
		writeProblem(w, http.StatusBadRequest, "invalid_action", "action must be start or stop")
		return
	}
	info, err := h.backend.Adapter(r.Context())
	if err != nil {
		writeBluetoothError(w, err)
		return
	}
	active, until := h.discoveryState()
	writeJSON(w, http.StatusOK, map[string]any{
		"adapter": info, "discovering": active || info.Discovering,
		"auto_stop_seconds": int(h.window / time.Second), "auto_stop_at": until,
	})
}

func (h *handler) stopOnTimeout() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	h.mu.Lock()
	if h.timer != nil {
		h.timer = nil
	}
	active := h.active
	h.active = false
	h.mu.Unlock()
	if active {
		_ = h.backend.StopDiscovery(ctx)
	}
}

func (h *handler) pair(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var input struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid_request", "request body must be valid JSON")
		return
	}
	address, err := hostbluetooth.NormalizeAddress(input.Address)
	if err != nil {
		writeBluetoothError(w, err)
		return
	}
	pairCtx, cancel := context.WithTimeout(r.Context(), pairTimeout)
	defer cancel()
	device, err := h.backend.Pair(pairCtx, address)
	if err != nil {
		writeBluetoothError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device": device})
}

func (h *handler) forget(w http.ResponseWriter, r *http.Request) {
	if !authorize(w, r) {
		return
	}
	address, err := hostbluetooth.NormalizeAddress(mux.Vars(r)["address"])
	if err != nil {
		writeBluetoothError(w, err)
		return
	}
	if err := h.backend.Forget(r.Context(), address); err != nil {
		writeBluetoothError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"address": address, "forgotten": true})
}

func writeBluetoothError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, hostbluetooth.ErrInvalidAddress):
		writeProblem(w, http.StatusBadRequest, "invalid_address", err.Error())
	case errors.Is(err, hostbluetooth.ErrDeviceNotFound):
		writeProblem(w, http.StatusNotFound, "device_not_found", err.Error())
	case errors.Is(err, hostbluetooth.ErrPoweredOff):
		writeProblem(w, http.StatusConflict, "bluetooth_powered_off", err.Error())
	case errors.Is(err, hostbluetooth.ErrNoAdapter):
		writeProblem(w, http.StatusServiceUnavailable, "bluetooth_unavailable", err.Error())
	case errors.Is(err, hostbluetooth.ErrUnavailable):
		writeProblem(w, http.StatusServiceUnavailable, "bluetooth_unavailable", err.Error())
	default:
		message := strings.TrimSpace(err.Error())
		if message == "" {
			message = "Bluetooth operation failed"
		}
		writeProblem(w, http.StatusBadGateway, "bluetooth_failed", message)
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"status": "failed", "code": code, "message": message})
}
