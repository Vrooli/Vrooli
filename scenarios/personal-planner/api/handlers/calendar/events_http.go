package calendar

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"

	d "personal-planner/internal/calendar"
	"personal-planner/internal/httpx"
)

type eventListResponse struct {
	Events []d.Event `json:"events"`
}

func mountEventRoutes(r *mux.Router, service d.EventService) {
	r.HandleFunc("/api/v1/calendar/event-commands/{idempotencyKey}", func(w http.ResponseWriter, req *http.Request) {
		event, err := service.GetByIdempotencyKey(req.Context(), mux.Vars(req)["idempotencyKey"])
		if err != nil {
			writeEventError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, event)
	}).Methods(http.MethodGet)
	r.HandleFunc("/api/v1/calendar/events", func(w http.ResponseWriter, req *http.Request) {
		switch req.Method {
		case http.MethodGet:
			events, err := service.List(req.Context(), req.URL.Query().Get("start_local_date"), req.URL.Query().Get("end_local_date"))
			if err != nil {
				writeEventError(w, err)
				return
			}
			if events == nil {
				events = []d.Event{}
			}
			writeJSON(w, http.StatusOK, eventListResponse{Events: events})
		case http.MethodPost:
			var input d.CreateEventInput
			if !decodeCommand(w, req, &input, 1<<20) {
				return
			}
			event, err := service.Create(req.Context(), input)
			if err != nil {
				writeEventError(w, err)
				return
			}
			writeJSON(w, http.StatusCreated, event)
		}
	}).Methods(http.MethodGet, http.MethodPost)
	r.HandleFunc("/api/v1/calendar/events/{eventID}", func(w http.ResponseWriter, req *http.Request) {
		id := mux.Vars(req)["eventID"]
		switch req.Method {
		case http.MethodGet:
			event, err := service.Get(req.Context(), id)
			if err != nil {
				writeEventError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, event)
		case http.MethodPut:
			var input d.UpdateEventInput
			if !decodeCommand(w, req, &input, 1<<20) {
				return
			}
			input.ID = id
			event, err := service.Update(req.Context(), input)
			if err != nil {
				writeEventError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, event)
		}
	}).Methods(http.MethodGet, http.MethodPut)
	r.HandleFunc("/api/v1/calendar/events/{eventID}/cancel", func(w http.ResponseWriter, req *http.Request) {
		var input struct {
			ExpectedRevision int64 `json:"expected_revision"`
			Canceled         bool  `json:"canceled"`
		}
		if !decodeCommand(w, req, &input, 1<<20) {
			return
		}
		event, err := service.SetCanceled(req.Context(), mux.Vars(req)["eventID"], input.ExpectedRevision, input.Canceled)
		if err != nil {
			writeEventError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, event)
	}).Methods(http.MethodPost)
}

func writeEventError(w http.ResponseWriter, err error) {
	var invalid d.ErrInvalidAllocation
	var notFound d.ErrEventNotFound
	var ownerRequired d.ErrEventOwnerRequired
	var revisionConflict d.ErrEventRevisionConflict
	var idempotencyConflict d.ErrEventIdempotencyConflict
	var identityConflict d.ErrEventIdentityConflict
	switch {
	case errors.As(err, &invalid):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "Calendar event details are invalid. Review the event fields and dates.")
	case errors.As(err, &notFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, "Calendar event is not available.")
	case errors.As(err, &ownerRequired):
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, ownerRequired.Error())
	case errors.As(err, &revisionConflict):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeAborted, "Calendar event state or request changed. Review the current event before trying again.")
	case errors.As(err, &idempotencyConflict), errors.As(err, &identityConflict):
		httpx.WriteError(w, http.StatusConflict, httpx.CodeAlreadyExists, "A calendar event or request key already exists. Refresh the calendar and review it before trying again.")
	default:
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not complete this calendar event request. Refresh before continuing.")
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
