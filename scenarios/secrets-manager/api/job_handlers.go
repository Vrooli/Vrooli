package main

import (
	"errors"
	"net/http"
	"time"

	"github.com/gorilla/mux"
)

func (h *passwordManagerHandlers) createAccessRequest(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	var input createAccessRequestInput
	if err := decodeJSON(r, &input); err != nil {
		writeVaultError(w, err)
		return
	}
	request, err := h.submitJob(r, input)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, request)
}

// Both HTTP and Connect submit jobs through the same identity, retry
// and notification boundary.
func (h *passwordManagerHandlers) submitJob(r *http.Request, input createAccessRequestInput) (accessRequest, error) {
	workspace, actor := requestIdentity(r)
	h.noteAgentPlanet(r, workspace, actor)
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		if input.IdempotencyKey != "" && input.IdempotencyKey != key {
			return accessRequest{}, errors.New("conflicting idempotency keys")
		}
		input.IdempotencyKey = key
	}
	request, err := h.manager.createAccessRequest(r.Context(), workspace, actor, input)
	if err == nil {
		h.manager.notifyJob(r.Context(), request)
	}
	return request, err
}

func (h *passwordManagerHandlers) getAccessRequest(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	request, err := h.manager.getAccessRequest(r.Context(), workspace, mux.Vars(r)["id"])
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, request)
}

func (h *passwordManagerHandlers) waitAccessRequest(w http.ResponseWriter, r *http.Request) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	var body struct {
		TimeoutSeconds int `json:"timeout_seconds"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	workspace, _ := requestIdentity(r)
	request, timedOut, err := h.manager.waitForAccessRequest(r.Context(), workspace, mux.Vars(r)["id"], time.Duration(body.TimeoutSeconds)*time.Second)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"request": request, "timed_out": timedOut})
}

func (h *passwordManagerHandlers) listAccessRequests(w http.ResponseWriter, r *http.Request) {
	if err := h.authorizeWorkspaceDetails(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireCapability(r, capabilityMetadataRead); err != nil {
		writeVaultError(w, err)
		return
	}
	workspace, _ := requestIdentity(r)
	requests, err := h.manager.listAccessRequests(r.Context(), workspace)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": requests})
}

func (h *passwordManagerHandlers) decideAccessRequest(w http.ResponseWriter, r *http.Request, decision string) {
	if err := h.authorize(r); err != nil {
		writeVaultError(w, err)
		return
	}
	if err := requireApprover(r); err != nil {
		writeVaultError(w, err)
		return
	}
	var body jobDecisionInput
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeVaultError(w, err)
			return
		}
	}
	workspace, actor := requestIdentity(r)
	id := mux.Vars(r)["id"]
	// A yes needs proof of the person. The proof is a short-lived assurance
	// token bound to this exact request, so a token issued for one ask can never
	// approve another. Open mode, which exists to exercise the flow, skips it.
	if body.Duration == "" {
		body.Duration = "job"
	}
	if err := h.verifyDecision(r, id, body, decision); err != nil {
		writeVaultError(w, err)
		return
	}
	request, err := h.manager.answerJob(r.Context(), workspace, actor, id, body.RequestDigest, decision, body.Reason, body.Duration, body.jobLoginInput)
	if err != nil {
		writeVaultError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, request)
}

// approvalAssuranceOperation names the action-bound assurance an approval needs.
// It is derived from the request id so the proof cannot be replayed elsewhere.
func approvalAssuranceOperation(id string) string { return "approve-access-request:" + id }

func (h *passwordManagerHandlers) approveAccessRequest(w http.ResponseWriter, r *http.Request) {
	h.decideAccessRequest(w, r, "approved")
}

func (h *passwordManagerHandlers) denyAccessRequest(w http.ResponseWriter, r *http.Request) {
	h.decideAccessRequest(w, r, "denied")
}

type jobDecisionInput struct {
	jobLoginInput
	Duration       string `json:"duration"`
	RequestDigest  string `json:"request_digest"`
	Reason         string `json:"reason"`
	AssuranceToken string `json:"assurance_token"`
}

func (h *passwordManagerHandlers) verifyDecision(r *http.Request, id string, body jobDecisionInput, decision string) error {
	workspace, actor := requestIdentity(r)
	operation := approvalAssuranceOperation(id)
	if body.Duration != "job" {
		operation += ":" + body.Duration
	}
	if body.LoginNewAccount {
		// Entering an existing login and asking the worker to register are
		// distinct owner decisions even when the agent's request is the same.
		operation += ":new_account"
	}
	if decision == "approved" && !authorizationPolicy.Current().Open() {
		current, err := h.manager.getAccessRequest(r.Context(), workspace, id)
		if err != nil {
			return err
		}
		if err := h.manager.consumeAssurance(r.Context(), workspace, actor, operation, current.RequestDigest, body.AssuranceToken); err != nil {
			return err
		}
	}
	return nil
}
