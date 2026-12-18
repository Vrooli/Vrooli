package control

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
)

// fleetDispatchRequest is a typed device-control verb to run on a trusted node
// through the Bridge dispatch gate. The verb and args are typed tokens; nothing
// here is a shell string.
type fleetDispatchRequest struct {
	NodeID         string   `json:"node_id"`
	Verb           string   `json:"verb"`
	Args           []string `json:"args,omitempty"`
	DeviceID       string   `json:"device_id,omitempty"`
	LeaseToken     string   `json:"lease_token,omitempty"`
	TimeoutSeconds int64    `json:"timeout_seconds,omitempty"`
	RequestID      string   `json:"request_id,omitempty"`
}

// dispatchFleetJob runs a device-control verb on a node and returns the durable
// run's terminal result. When the caller names only a device, the node is
// resolved from the device's host: a verb runs wherever the device lives. A
// remote request is refused when Bridge dispatch is not configured; it is never
// run locally.
func (h *handler) dispatchFleetJob(w http.ResponseWriter, r *http.Request) {
	var in fleetDispatchRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	nodeID := strings.TrimSpace(in.NodeID)
	if nodeID == "" && strings.TrimSpace(in.DeviceID) != "" {
		resolved, ok := h.service.DeviceHostNode(in.DeviceID)
		if !ok {
			writeError(w, http.StatusBadRequest, "device_has_no_host_node", "the device is not reachable through a trusted node; run the verb locally")
			return
		}
		nodeID = resolved
	}
	if nodeID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "a target node, or a device reachable through a node, is required")
		return
	}
	run, err := h.service.DispatchDeviceVerb(r.Context(), internal.FleetJob{
		NodeID: nodeID, Verb: in.Verb, Args: in.Args,
		DeviceID: in.DeviceID, LeaseToken: in.LeaseToken,
		TimeoutSeconds: in.TimeoutSeconds, RequestID: in.RequestID,
	})
	if err != nil {
		if errors.Is(err, internal.ErrFleetDispatchUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "fleet_dispatch_unavailable", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "fleet_dispatch_failed", err.Error())
		return
	}
	write(w, http.StatusOK, run)
}

// remoteDeviceStateRequest names a device and the lease that authorizes a read
// from the node that hosts it.
type remoteDeviceStateRequest struct {
	DeviceID   string `json:"device_id"`
	LeaseToken string `json:"lease_token"`
	Actor      string `json:"actor"`
}

// remoteDeviceState reads a device's live state from the node that hosts it. A
// device reachable only through a trusted node is read there, under the lease
// Device Control holds; the node returns the state as JSON. Read-only.
func (h *handler) remoteDeviceState(w http.ResponseWriter, r *http.Request) {
	var in remoteDeviceStateRequest
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	state, err := h.service.RemoteDeviceState(r.Context(), in.DeviceID, in.Actor, in.LeaseToken)
	if err != nil {
		if errors.Is(err, internal.ErrFleetDispatchUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "fleet_dispatch_unavailable", err.Error())
			return
		}
		writeError(w, http.StatusConflict, "remote_device_state_unavailable", err.Error())
		return
	}
	write(w, http.StatusOK, state)
}

// listFleetNodes returns the placement inventory: this host, any operator-
// declared nodes, and the trusted fleet read from Bridge, each with the
// execution substrates it offers. Read-only.
func (h *handler) listFleetNodes(w http.ResponseWriter, r *http.Request) {
	inventory := h.service.PlacementInventory(r.Context())
	write(w, http.StatusOK, map[string]any{"nodes": inventory.Nodes})
}

// listFleetDevices aggregates each node's device inventory: the local host
// directly and every trusted fleet node through the dispatch lane. Read-only;
// a node that cannot be read is reported unavailable rather than dropped.
func (h *handler) listFleetDevices(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, map[string]any{"nodes": h.service.FleetDevices(r.Context())})
}

// fleetArtifact streams the bytes a dispatched run produced, from the ref the
// run returned. Read-only; the bytes are not retained.
func (h *handler) fleetArtifact(w http.ResponseWriter, r *http.Request) {
	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	if ref == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "a ref query parameter is required")
		return
	}
	artifact, err := h.service.FetchFleetArtifact(r.Context(), ref)
	if err != nil {
		if errors.Is(err, internal.ErrFleetArtifactsUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "fleet_artifacts_unavailable", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "fleet_artifact_failed", err.Error())
		return
	}
	mediaType := artifact.MediaType
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mediaType)
	w.Header().Set("X-Artifact-Ref", artifact.Ref)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(artifact.Data)
}
