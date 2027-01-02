package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"agent-manager/internal/model_eval"
)

type candidateEvalResponse struct {
	State   string                       `json:"state"`
	Receipt *model_eval.CandidateReceipt `json:"receipt,omitempty"`
}

// RunCandidateModelEval accepts only stable identities and digest references;
// Agent Manager remains responsible for source privacy and candidate dispatch.
func (h *Handler) RunCandidateModelEval(w http.ResponseWriter, r *http.Request) {
	if h == nil || h.candidateEvalRunner.Journal == nil {
		writeJSON(w, http.StatusServiceUnavailable, candidateEvalResponse{State: "unavailable"})
		return
	}
	var req model_eval.CandidateRequest
	d := json.NewDecoder(io.LimitReader(r.Body, 64*1024))
	d.DisallowUnknownFields()
	if err := d.Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, candidateEvalResponse{State: "refused"})
		return
	}
	if err := d.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, candidateEvalResponse{State: "refused"})
		return
	}
	if _, err := model_eval.CandidateRequestDigest(req); err != nil {
		writeJSON(w, http.StatusBadRequest, candidateEvalResponse{State: "refused"})
		return
	}
	receipt, err := h.candidateEvalRunner.Execute(r.Context(), req)
	if err != nil && receipt.EvaluationID == "" {
		writeJSON(w, http.StatusConflict, candidateEvalResponse{State: "refused"})
		return
	}
	status := http.StatusOK
	if receipt.State == "refused" {
		status = http.StatusPreconditionFailed
	}
	if receipt.State == "failed" {
		status = http.StatusBadGateway
	}
	writeJSON(w, status, candidateEvalResponse{State: receipt.State, Receipt: &receipt})
}
