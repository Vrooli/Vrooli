package control

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/operator"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/routecapture"
)

func writeAgentSessionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, routecapture.ErrDecisionNotFound):
		writeError(w, http.StatusNotFound, "route_decision_not_found", err.Error())
	case errors.Is(err, routecapture.ErrRuntimeNotApplicable):
		writeError(w, http.StatusBadRequest, "route_runtime_not_applicable", err.Error())
	case errors.Is(err, routecapture.ErrRuntimeConflict):
		writeError(w, http.StatusBadRequest, "route_runtime_conflict", err.Error())
	case errors.Is(err, routecapture.ErrRuntimeUnavailable):
		writeError(w, http.StatusBadRequest, "route_runtime_unavailable", err.Error())
	case errors.Is(err, routecapture.ErrDecisionNotRouted) || errors.Is(err, routecapture.ErrInvalidRequest) || errors.Is(err, routecapture.ErrCaptureUnavailable):
		writeError(w, http.StatusBadRequest, "invalid_route_capture", err.Error())
	case errors.Is(err, internal.ErrAgentSessionNotFound):
		writeError(w, http.StatusNotFound, "agent_session_not_found", err.Error())
	case errors.Is(err, internal.ErrAgentSessionStale):
		writeError(w, http.StatusConflict, "agent_session_stale", err.Error())
	case errors.Is(err, internal.ErrAgentSessionState):
		writeError(w, http.StatusConflict, "agent_session_state", err.Error())
	default:
		writeError(w, http.StatusBadRequest, "agent_session_failed", err.Error())
	}
}

func (h *handler) listAgentSessions(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	write(w, http.StatusOK, map[string]any{"sessions": h.service.ListAgentSessions(owner)})
}

func (h *handler) createAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionCreateInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "session request is not valid JSON: "+err.Error())
		return
	}
	if supplied := strings.TrimSpace(input.Owner); supplied != "" && supplied != owner {
		writeError(w, http.StatusForbidden, "owner_mismatch", "A session owner is the authenticated operator; it cannot be supplied by another caller.")
		return
	}
	input.Owner = owner
	session, err := h.service.CreateAgentSession(r.Context(), input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusCreated, map[string]any{"session": session})
}

func (h *handler) getAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	session, err := h.service.GetAgentSession(owner, mux.Vars(r)["id"])
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"session": session})
}

func (h *handler) observeAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var body internal.AgentSessionObserveInput
	if r.Body != nil {
		decoder := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
		if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_request", "observation request is not valid JSON: "+err.Error())
			return
		}
	}
	observation, err := h.service.ObserveAgentSessionInput(r.Context(), owner, mux.Vars(r)["id"], body)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	session, getErr := h.service.GetAgentSession(owner, mux.Vars(r)["id"])
	if getErr != nil {
		writeAgentSessionError(w, getErr)
		return
	}
	write(w, http.StatusOK, map[string]any{"observation": observation, "session": session})
}

func (h *handler) actAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var body struct {
		Actions          []internal.AgentSessionAction `json:"actions"`
		ExpectedRevision int64                         `json:"expected_revision"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "action batch is not valid JSON: "+err.Error())
		return
	}
	result, err := h.service.ActOnAgentSession(r.Context(), owner, mux.Vars(r)["id"], body.Actions, body.ExpectedRevision)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, result)
}

func (h *handler) runAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionRunInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "session run request is not valid JSON: "+err.Error())
		return
	}
	session, err := h.service.StartAgentSessionRun(r.Context(), owner, mux.Vars(r)["id"], input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusAccepted, map[string]any{"session": session})
}

func (h *handler) controlAgentSession(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		owner, ok := operator.Authorize(r)
		if !ok {
			writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
			return
		}
		session, err := h.service.ControlAgentSession(owner, mux.Vars(r)["id"], action)
		if err != nil {
			writeAgentSessionError(w, err)
			return
		}
		write(w, http.StatusOK, map[string]any{"session": session})
	}
}

func (h *handler) steerAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionSteerInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "steering request is not valid JSON: "+err.Error())
		return
	}
	session, err := h.service.SteerAgentSession(owner, mux.Vars(r)["id"], input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"session": session})
}

func (h *handler) configureAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionConfigureInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "session configuration is not valid JSON: "+err.Error())
		return
	}
	session, err := h.service.ConfigureAgentSession(owner, mux.Vars(r)["id"], input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"session": session})
}

func (h *handler) planAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionPlannerProbeInput
	if r.Body != nil {
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil && !errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_request", "planner probe request is not valid JSON: "+err.Error())
			return
		}
	}
	probe, err := h.service.ProbeAgentSessionPlannerInput(r.Context(), owner, mux.Vars(r)["id"], input)
	if err != nil {
		if probe.Evidence != nil || probe.ContextError != "" || probe.LatencyMS > 0 {
			write(w, http.StatusBadRequest, map[string]any{
				"status": "failed", "code": "agent_session_failed", "message": err.Error(), "probe": probe,
			})
			return
		}
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"probe": probe})
}

func (h *handler) switchAgentSessionRuntime(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	var input internal.AgentSessionRuntimeInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "runtime switch request is not valid JSON: "+err.Error())
		return
	}
	session, err := h.service.SwitchAgentSessionRuntime(owner, mux.Vars(r)["id"], input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	write(w, http.StatusOK, map[string]any{"session": session})
}

// followAgentSession streams the session's selected observation modalities
// live over SSE. The initial selection and required arguments are validated
// before the streaming response commits; selection changes made through
// observe or configure are picked up live on the same connection.
func (h *handler) followAgentSession(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	query := r.URL.Query()
	input := internal.AgentSessionFollowInput{
		Modalities:  query["modality"],
		Package:     strings.TrimSpace(query.Get("package")),
		CDPEndpoint: strings.TrimSpace(query.Get("cdp")),
	}
	if raw := strings.TrimSpace(query.Get("interval_ms")); raw != "" {
		ms, parseErr := strconv.Atoi(raw)
		if parseErr != nil || ms < 250 || ms > 60000 {
			writeError(w, http.StatusBadRequest, "invalid_interval", "interval_ms must be between 250 and 60000")
			return
		}
		input.IntervalMS = ms
	}
	stream, err := h.service.PrepareAgentSessionObservationStream(r.Context(), owner, mux.Vars(r)["id"], input)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unavailable", "Streaming is unavailable on this response.")
		return
	}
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
		payload, marshalErr := json.Marshal(event)
		if marshalErr != nil {
			return nil
		}
		_ = response.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if _, writeErr := fmt.Fprintf(w, "data: %s\n\n", payload); writeErr != nil {
			return writeErr
		}
		if flushErr := response.Flush(); flushErr != nil {
			return io.EOF
		}
		return nil
	}
	if err := stream.Run(r.Context(), publish); err != nil && !errors.Is(err, io.EOF) {
		// The response has already started, so the error ends the stream rather
		// than turning into a JSON envelope.
		return
	}
	flusher.Flush()
}

func (h *handler) agentSessionEvents(w http.ResponseWriter, r *http.Request) {
	owner, ok := operator.Authorize(r)
	if !ok {
		writeError(w, http.StatusForbidden, "owner_required", "Open Device Control from an authorized operator session.")
		return
	}
	id := mux.Vars(r)["id"]
	var after int64
	if raw := strings.TrimSpace(r.Header.Get("Last-Event-ID")); raw != "" {
		after, _ = strconv.ParseInt(raw, 10, 64)
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("after")); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			after = parsed
		}
	}
	backlog, events, unsubscribe, err := h.service.SubscribeAgentSession(owner, id, after)
	if err != nil {
		writeAgentSessionError(w, err)
		return
	}
	defer unsubscribe()
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unavailable", "Streaming is unavailable on this response.")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	writeEvent := func(event internal.AgentSessionEvent) bool {
		raw, err := json.Marshal(event)
		if err != nil {
			return false
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", event.Sequence, event.Type, raw); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	for _, event := range backlog {
		if !writeEvent(event) {
			return
		}
	}
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := io.WriteString(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case event, open := <-events:
			if !open {
				return
			}
			if !writeEvent(event) {
				return
			}
		}
	}
}
