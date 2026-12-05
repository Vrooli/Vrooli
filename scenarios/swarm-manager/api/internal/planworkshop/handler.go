package planworkshop

import (
	"context"
	"encoding/json"
	"net/http"

	"swarm-manager/internal/httputil"

	"github.com/gorilla/mux"
)

type Handler struct{ service *Service }

func NewHandler(service *Service) *Handler { return &Handler{service: service} }
func (h *Handler) RegisterRoutes(r *mux.Router) {
	r.HandleFunc("/api/v1/plan-workshops", h.Open).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/plan-workshops/{id}", h.Get).Methods(http.MethodGet)
	// Deprecated transition aliases: use TransitionService.StartTransition/ApplyTransition.
	r.HandleFunc("/api/v1/plan-workshops/{id}/review", h.StartReview).Methods(http.MethodPost)
	r.HandleFunc("/api/v1/plan-workshops/{id}/responses", h.SubmitResponse).Methods(http.MethodPost)
}

func (h *Handler) StartReview(w http.ResponseWriter, r *http.Request) {
	h.serveReview(w, r, h.service.StartReview)
}

func (h *Handler) ApplyReview(w http.ResponseWriter, r *http.Request) {
	h.serveReview(w, r, h.service.ApplyReview)
}

func (h *Handler) serveReview(w http.ResponseWriter, r *http.Request, action func(context.Context, string) (Session, ReviewRun, error)) {
	session, review, err := action(r.Context(), mux.Vars(r)["id"])
	writeWorkshopOutcome(w, session, &review, nil, err)
}

func (h *Handler) ApplyReconciliation(w http.ResponseWriter, r *http.Request) {
	session, resolution, err := h.service.ApplyReconciliation(r.Context(), mux.Vars(r)["id"], mux.Vars(r)["responseID"])
	writeWorkshopOutcome(w, session, nil, &resolution, err)
}

func (h *Handler) ApplyCandidate(w http.ResponseWriter, r *http.Request) {
	request, ok := decodeWorkshopRequest[struct {
		AcknowledgeQualityImpact bool `json:"acknowledge_quality_impact"`
	}](w, r, "invalid candidate application request")
	if !ok {
		return
	}
	session, resolution, err := h.service.ApplyCandidate(r.Context(), mux.Vars(r)["id"], mux.Vars(r)["responseID"], request.AcknowledgeQualityImpact)
	writeWorkshopOutcome(w, session, nil, &resolution, err)
}

func (h *Handler) DiscardCandidate(w http.ResponseWriter, r *http.Request) {
	request, ok := decodeWorkshopRequest[struct {
		Reason string `json:"reason"`
	}](w, r, "invalid candidate discard request")
	if !ok {
		return
	}
	session, resolution, err := h.service.DiscardCandidate(r.Context(), mux.Vars(r)["id"], mux.Vars(r)["responseID"], request.Reason)
	writeWorkshopOutcome(w, session, nil, &resolution, err)
}

func (h *Handler) Open(w http.ResponseWriter, r *http.Request) {
	request, ok := decodeWorkshopRequest[struct {
		Subject Subject       `json:"subject"`
		Packet  *ReviewPacket `json:"packet,omitempty"`
	}](w, r, "invalid workshop request")
	if !ok {
		return
	}
	session, err := h.service.OpenOrGet(request.Subject, request.Packet)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = httputil.JSONWithStatus(w, http.StatusOK, session)
}

func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	session, err := h.service.Get(mux.Vars(r)["id"])
	if err != nil {
		writeError(w, http.StatusNotFound, "plan workshop not found")
		return
	}
	_ = httputil.JSONWithStatus(w, http.StatusOK, session)
}

func (h *Handler) SubmitResponse(w http.ResponseWriter, r *http.Request) {
	response, ok := decodeWorkshopRequest[Response](w, r, "invalid workshop response")
	if !ok {
		return
	}
	session, resolution, err := h.service.SubmitResponse(r.Context(), mux.Vars(r)["id"], response)
	writeWorkshopOutcome(w, session, nil, &resolution, err)
}

type workshopResponse struct {
	Session    Session     `json:"session"`
	Review     *ReviewRun  `json:"review,omitempty"`
	Resolution *Resolution `json:"resolution,omitempty"`
}

func writeWorkshopResponse(w http.ResponseWriter, response workshopResponse) {
	_ = httputil.JSONWithStatus(w, http.StatusOK, response)
}

func writeWorkshopOutcome(w http.ResponseWriter, session Session, review *ReviewRun, resolution *Resolution, err error) {
	if err != nil {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	writeWorkshopResponse(w, workshopResponse{Session: session, Review: review, Resolution: resolution})
}

func decodeWorkshopRequest[T any](w http.ResponseWriter, r *http.Request, errorMessage string) (T, bool) {
	var request T
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		writeError(w, http.StatusBadRequest, errorMessage)
		return request, false
	}
	return request, true
}

func writeError(w http.ResponseWriter, status int, message string) {
	_ = httputil.JSONWithStatus(w, status, map[string]string{"error": message})
}
