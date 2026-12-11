package learningruns

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/module"
	"github.com/vrooli/api-core/schedule"
	"portal/internal/learningruns"
)

type Handler struct {
	service  *learningruns.Service
	verifier authn.TokenVerifier
	now      func() time.Time
}

type createRequest struct {
	RequestID       string          `json:"request_id"`
	Target          string          `json:"target"`
	WorkflowID      string          `json:"workflow_id"`
	WorkflowVersion json.RawMessage `json:"workflow_version"`
	DeviceID        string          `json:"device_id"`
	ContextKey      string          `json:"context_key"`
	FlowID          string          `json:"flow_id"`
	FlowVersion     json.RawMessage `json:"flow_version"`
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "learning_run_create", Path: "/api/v1/learning-runs", Method: http.MethodPost, Summary: "Admit or reconcile one governed learning run", Description: "Runs pinned Portal task contract with the authenticated subject and persists its report for reload.", Category: "learning", RESTException: &module.RESTException{Reason: module.RESTReasonThirdPartyShape, Note: "The Portal REST API returns an asynchronous durable run/report envelope."}},
	{ID: "learning_report_read", Path: "/api/v1/learning-reports/{id}", Method: http.MethodGet, Summary: "Read a durable learning report", Description: "Returns the authenticated subject's stored learning report after reload.", Category: "learning", RESTException: &module.RESTException{Reason: module.RESTReasonThirdPartyShape, Note: "The Portal REST API returns persisted JSON report data."}},
}

func Module(service *learningruns.Service, verifier authn.TokenVerifier, clk schedule.Clock) module.Module {
	if clk == nil {
		clk = schedule.System()
	}
	h := &Handler{service: service, verifier: verifier, now: clk.Now}
	return module.Module{Name: "learning-runs", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/learning-runs", h.create).Methods(http.MethodPost)
		r.HandleFunc("/api/v1/learning-reports/{id}", h.read).Methods(http.MethodGet)
	}}
}

func (h *Handler) actor(ctx context.Context, r *http.Request) (string, bool) {
	values := r.Header.Values("Authorization")
	if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || len(values[0]) <= 7 || len(values[0]) > 16384 || strings.ContainsAny(strings.TrimPrefix(values[0], "Bearer "), " \t\r\n") || h.verifier == nil {
		return "", false
	}
	p, err := h.verifier.Verify(ctx, strings.TrimPrefix(values[0], "Bearer "))
	if err != nil || !p.Verified || p.Kind != identity.ActorHuman || strings.TrimSpace(p.Subject) == "" || !p.ExpiresAt.After(h.now()) {
		return "", false
	}
	return p.Subject, true
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(r.Context(), r)
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	if r.ContentLength > 64*1024 {
		writeAPIError(w, http.StatusRequestEntityTooLarge, "request_too_large", "request too large")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64*1024)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var raw createRequest
	if err := dec.Decode(&raw); err != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	wf, err1 := parseVersion(raw.WorkflowVersion)
	flow, err2 := parseVersion(raw.FlowVersion)
	if err1 != nil || err2 != nil {
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid request")
		return
	}
	in := learningruns.Input{RequestID: raw.RequestID, Target: raw.Target, WorkflowID: raw.WorkflowID, WorkflowVersion: wf, DeviceID: raw.DeviceID, ContextKey: raw.ContextKey, FlowID: raw.FlowID, FlowVersion: flow}
	rec, err := h.service.Start(r.Context(), actor, in)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Location", "/api/v1/learning-reports/"+rec.ID)
	if rec.ReportJSON != "" {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, rec.ReportJSON)
		return
	}
	writeJSON(w, http.StatusAccepted, learningruns.Envelope{ReportID: rec.ID, Status: rec.Status, Report: learningruns.PendingReport()})
}

func parseVersion(raw json.RawMessage) (int64, error) {
	if len(raw) == 0 {
		return 0, errors.New("missing version")
	}
	var n int64
	if raw[0] == '"' {
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return 0, err
		}
		n, err := strconv.ParseInt(value, 10, 64)
		if err != nil || n < 1 || strconv.FormatInt(n, 10) != value {
			return 0, errors.New("version string must be canonical positive decimal")
		}
		return n, nil
	}
	if err := json.Unmarshal(raw, &n); err != nil || n < 1 {
		return 0, errors.New("version must be a positive integer")
	}
	return n, nil
}

func (h *Handler) read(w http.ResponseWriter, r *http.Request) {
	actor, ok := h.actor(r.Context(), r)
	if !ok {
		writeAPIError(w, http.StatusUnauthorized, "unauthenticated", "authentication required")
		return
	}
	id := strings.TrimSpace(mux.Vars(r)["id"])
	rec, err := h.service.Get(r.Context(), actor, id)
	if err != nil {
		h.writeError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if rec.ReportJSON != "" {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, rec.ReportJSON)
		return
	}
	pending := learningruns.PendingReport()
	pending.Run["program_id"] = nilIfEmpty(rec.ProgramID)
	writeJSON(w, http.StatusAccepted, learningruns.Envelope{ReportID: rec.ID, Status: rec.Status, Report: pending})
}

func nilIfEmpty(v string) any {
	if v == "" {
		return nil
	}
	return v
}
func (h *Handler) writeError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, learningruns.ErrInvalid):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", "invalid request")
	case errors.Is(err, learningruns.ErrConflict):
		writeAPIError(w, http.StatusConflict, "conflict", "request_id already used with different input")
	case errors.Is(err, learningruns.ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", "report not found")
	default:
		writeAPIError(w, http.StatusServiceUnavailable, "unavailable", "learning service unavailable")
	}
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"code": code, "message": message, "details": map[string]string{}})
}
