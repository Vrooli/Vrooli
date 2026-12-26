// Package x402resource exposes service-authenticated, deferred inbound x402
// settlement for LPBS orders. Verification records authority; only the later
// settle call can move value.
package x402resource

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"

	"treasury/internal/module"
	x402rail "treasury/internal/rail/x402"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

const (
	pathVerify   = "/api/v1/x402/authorizations/verify"
	pathStatus   = "/api/v1/x402/authorizations/{admission_id}/status"
	pathSettle   = "/api/v1/x402/authorizations/{admission_id}/settle"
	pathCancel   = "/api/v1/x402/authorizations/{admission_id}/cancel"
	audience     = "scenario-authenticator:treasury-x402-order"
	capAuthorize = "treasury:x402-authorize"
	capSettle    = "treasury:x402-settle"
	capCancel    = "treasury:x402-cancel"
	maxBody      = 64 << 10
)

type handler struct{ gate *x402rail.Gate }

func Module(gate *x402rail.Gate) module.Module {
	h := &handler{gate: gate}
	identity := authn.NewScenarioAuthenticatorProvider(authn.JWTConfig{
		Issuer: strings.TrimSpace(os.Getenv("VROOLI_AUTH_SCENARIO_ISSUER")), Audience: audience,
		JWKSURL: strings.TrimSpace(os.Getenv("VROOLI_AUTH_SCENARIO_JWKS_URL")), ExclusiveAudience: true,
	})
	return module.Module{Name: "x402resource", Mount: func(router *mux.Router) {
		router.Handle(pathVerify, authn.Middleware(authn.Config{Providers: []authn.Provider{identity}})(http.HandlerFunc(h.verify))).Methods(http.MethodPost)
		router.Handle(pathStatus, authn.Middleware(authn.Config{Providers: []authn.Provider{identity}})(http.HandlerFunc(h.status))).Methods(http.MethodPost)
		router.Handle(pathSettle, authn.Middleware(authn.Config{Providers: []authn.Provider{identity}})(http.HandlerFunc(h.settle))).Methods(http.MethodPost)
		router.Handle(pathCancel, authn.Middleware(authn.Config{Providers: []authn.Provider{identity}})(http.HandlerFunc(h.cancel))).Methods(http.MethodPost)
	}, Endpoints: Endpoints}
}

type authorizationRequest struct {
	AmountMinor      int64  `json:"amount_minor"`
	Currency         string `json:"currency"`
	PriceID          string `json:"price_id"`
	JobID            string `json:"job_id"`
	ResourceID       string `json:"resource_id"`
	OrderID          string `json:"order_id"`
	PaymentSignature string `json:"payment_signature"`
}

type authorizationResponse struct {
	AdmissionID   string `json:"admission_id"`
	PriceID       string `json:"price_id"`
	Status        string `json:"status"`
	Payer         string `json:"payer"`
	TransactionID string `json:"transaction_id,omitempty"`
	Network       string `json:"network"`
	Mode          string `json:"mode"`
	JobID         string `json:"job_id"`
	ResourceID    string `json:"resource_id"`
	OrderID       string `json:"order_id"`
	Detail        string `json:"detail,omitempty"`
}

type settlementRequest struct {
	JobID      string `json:"job_id"`
	ResourceID string `json:"resource_id"`
	OrderID    string `json:"order_id"`
}

// Match the caller's selected route before verifying, settling or reading
// an authorization. Only the isolated fork accepts an unmarked rehearsal.
func (h *handler) matchingMode(r *http.Request) bool {
	v := r.Header.Values(x402order.ModeHeader)
	return len(v) == 0 && h.gate.OrderMode() == "local-fork" || len(v) == 1 && v[0] == h.gate.OrderMode()
}

func (h *handler) verify(w http.ResponseWriter, r *http.Request) {
	if _, err := authn.RequireService(r.Context()); err != nil {
		writeError(w, http.StatusUnauthorized, "verified service identity is required")
		return
	}
	if _, err := authn.RequireCapability(r.Context(), capAuthorize); err != nil {
		writeError(w, http.StatusForbidden, "Treasury x402 authorize capability is required")
		return
	}
	var input authorizationRequest
	if err := decode(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid resource authorization request")
		return
	}
	if h.gate == nil {
		writeError(w, http.StatusServiceUnavailable, "Treasury x402 gate is unavailable")
		return
	}
	if !h.matchingMode(r) {
		writeError(w, http.StatusConflict, "order settlement mode mismatch")
		return
	}
	if err := h.gate.CheckOrderQuote(r.Context(), input.PriceID, input.ResourceID, input.AmountMinor, input.Currency); err != nil {
		writeGateError(w, err)
		return
	}
	if input.PaymentSignature == "" && input.OrderID == "" && input.JobID == "" {
		challenge, err := h.gate.PaymentRequired(r.Context(), input.PriceID)
		if err != nil {
			writeGateError(w, err)
			return
		}
		w.Header().Set("Payment-Required", challenge)
		w.Header().Set("Cache-Control", "no-store")
		writeError(w, http.StatusPaymentRequired, "payment signature required")
		return
	}
	value, err := h.gate.VerifyForResource(r.Context(), input.PriceID, input.JobID, input.ResourceID, input.OrderID, input.PaymentSignature)
	if err != nil {
		if errors.Is(err, x402rail.ErrInvalid) && input.PaymentSignature != "" && input.JobID != "" && input.OrderID != "" && value.ID == "" {
			// The gate has established the same immutable price. No
			// authorization was issued and no job or payment was dispatched.
			w.Header().Set("Cache-Control", "no-store")
			writeJSON(w, http.StatusPaymentRequired, authorizationResponse{Status: "declined", Mode: h.gate.OrderMode(), PriceID: input.PriceID,
				JobID: input.JobID, OrderID: input.OrderID, ResourceID: input.ResourceID})
			return
		}
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response(value))
}

func (h *handler) resourceRequest(w http.ResponseWriter, r *http.Request, capability string) (settlementRequest, bool) {
	w.Header().Set("Cache-Control", "no-store")
	var input settlementRequest
	if _, err := authn.RequireService(r.Context()); err != nil {
		writeError(w, http.StatusUnauthorized, "verified service identity is required")
		return input, false
	}
	if _, err := authn.RequireCapability(r.Context(), capability); err != nil {
		writeError(w, http.StatusForbidden, "Treasury resource capability is required")
		return input, false
	}
	if err := decode(r, &input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid resource admission request")
		return input, false
	}
	if h.gate == nil {
		writeError(w, http.StatusServiceUnavailable, "Treasury x402 gate is unavailable")
		return input, false
	}
	if !h.matchingMode(r) {
		writeError(w, http.StatusConflict, "order settlement mode mismatch")
		return input, false
	}
	return input, true
}

func (h *handler) status(w http.ResponseWriter, r *http.Request) {
	input, ok := h.resourceRequest(w, r, capSettle)
	if !ok {
		return
	}
	value, err := h.gate.ObserveAuthorization(r.Context(), mux.Vars(r)["admission_id"], input.JobID, input.ResourceID, input.OrderID)
	if err != nil {
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response(value))
}

func (h *handler) settle(w http.ResponseWriter, r *http.Request) {
	input, ok := h.resourceRequest(w, r, capSettle)
	if !ok {
		return
	}
	value, err := h.gate.SettleAuthorization(r.Context(), strings.TrimSpace(mux.Vars(r)["admission_id"]), input.JobID, input.ResourceID, input.OrderID)
	if err != nil {
		if errors.Is(err, x402rail.ErrInvalid) && value.Status == "failed" && value.TransactionID == "" && value.ID != "" && value.Mode == h.gate.OrderMode() {
			w.Header().Set("Cache-Control", "no-store")
			declined := response(value)
			declined.Detail = ""
			writeJSON(w, http.StatusPaymentRequired, declined)
			return
		}
		if errors.Is(err, x402rail.ErrUnknown) || errors.Is(err, x402rail.ErrInProgress) {
			writeJSON(w, http.StatusAccepted, response(value))
			return
		}
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response(value))
}

func (h *handler) cancel(w http.ResponseWriter, r *http.Request) {
	input, ok := h.resourceRequest(w, r, capCancel)
	if !ok {
		return
	}
	value, err := h.gate.CancelAuthorization(r.Context(), strings.TrimSpace(mux.Vars(r)["admission_id"]), input.JobID, input.ResourceID, input.OrderID)
	if err != nil {
		writeGateError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, response(value))
}

func response(value x402rail.Admission) authorizationResponse {
	status := value.Status
	if status == "verified" {
		status = "authorized"
	}
	return authorizationResponse{AdmissionID: value.ID, PriceID: value.PriceID, Status: status, Payer: value.Payer, TransactionID: value.TransactionID, Network: value.Network, Mode: value.Mode, JobID: value.JobID, ResourceID: value.ResourceID, OrderID: value.OrderID, Detail: value.Detail}
}

func decode(r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF {
		return errors.New("expected a single bounded JSON object")
	}
	return nil
}

func writeGateError(w http.ResponseWriter, err error) {
	status := http.StatusServiceUnavailable
	if errors.Is(err, x402rail.ErrInvalid) {
		status = http.StatusBadRequest
	}
	if errors.Is(err, x402rail.ErrBindingConflict) {
		status = http.StatusConflict
	}
	if errors.Is(err, x402rail.ErrStateConflict) {
		status = http.StatusConflict
	}
	if errors.Is(err, x402rail.ErrNotFound) {
		status = http.StatusNotFound
	}
	if errors.Is(err, x402rail.ErrUnknown) || errors.Is(err, x402rail.ErrInProgress) {
		status = http.StatusAccepted
	}
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
