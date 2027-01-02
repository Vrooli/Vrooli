package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	internalflows "github.com/vrooli/vrooli/scenarios/device-control/api/internal/flows"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
)

// listObservations returns the queryable observation catalog: every modality an
// agent may read, with its gating capability, executor interface, acquisition
// shape, live channel and the exact verb or endpoint that acquires it. It is the
// machine-readable twin of the observation reference and never probes a device.
// It also lists the supported observation_preference orderings for the agent
// loop, so the routing policy is discoverable from the same read. Read-only.
func (h *handler) listObservations(w http.ResponseWriter, _ *http.Request) {
	write(w, http.StatusOK, map[string]any{
		"observations":            strategy.ObservationCatalog(),
		"modalities":              strategy.ObservationModalities(),
		"observation_preferences": internalflows.ObservationPreferences(),
	})
}

// deviceObservations projects the observation catalog against one device's
// per-transport declarations, so "what can I observe on this target, in which
// shape, and how" is one data query instead of a per-transport re-derivation.
// Read-only; it never probes and never takes a lease.
func (h *handler) deviceObservations(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	surface, err := h.service.ObservationSurface(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "device_not_found", err.Error())
		return
	}
	write(w, http.StatusOK, map[string]any{"device_id": id, "transports": surface})
}

// deviceObservationStream runs the live, modality-selectable observation stream
// over SSE. The selection is validated against the catalog (an unknown or
// non-live modality is refused before streaming), and a selected-but-unavailable
// modality yields an honest gap event rather than a silently missing channel.
func (h *handler) deviceObservationStream(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	query := r.URL.Query()
	selection, err := internal.NormalizeObservationModalities(query["modality"])
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_modality", err.Error())
		return
	}
	streamOptions := internal.StreamOptions{PackageName: strings.TrimSpace(query.Get("package")), CDPEndpoint: strings.TrimSpace(query.Get("cdp"))}
	// Refuse an argument-bearing selection before committing the streaming
	// response, so a caller gets a clean error instead of an empty stream.
	if err := internal.ValidateObservationStreamSelection(selection, streamOptions); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_selection", err.Error())
		return
	}
	interval := time.Second
	if raw := strings.TrimSpace(query.Get("interval_ms")); raw != "" {
		ms, parseErr := strconv.Atoi(raw)
		if parseErr != nil || ms < 250 || ms > 60000 {
			writeError(w, http.StatusBadRequest, "invalid_interval", "interval_ms must be between 250 and 60000")
			return
		}
		interval = time.Duration(ms) * time.Millisecond
	}
	streamOptions.Interval = interval
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("Connection", "keep-alive")
	response := http.NewResponseController(w)
	_ = response.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if response.Flush() != nil {
		return
	}
	publish := func(event internal.ObservationEvent) error {
		payload, err := json.Marshal(event)
		if err != nil {
			return nil
		}
		_ = response.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, err := w.Write(append(append([]byte("data: "), payload...), '\n', '\n')); err != nil {
			return err
		}
		if response.Flush() != nil {
			return io.EOF
		}
		return nil
	}
	err = h.service.StreamObservations(r.Context(), id, selection, streamOptions, publish)
	if err != nil && !errors.Is(err, io.EOF) {
		// The stream has already started, so the status is fixed; the client
		// sees the error as a broken stream rather than a JSON envelope.
		return
	}
}
