// Package invoice exposes the operator-facing provider invoice ingestion and
// posting surface. It records provider invoice facts against exact approved
// reservations and requires a verified human approval before Money Ledger
// posting. It never contacts a provider or creates capacity.
package invoice

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"strings"
	"time"

	"compute-manager/internal/module"
	"compute-manager/internal/ownership"
	"compute-manager/internal/plain"
	internalreconcile "compute-manager/internal/reconcile"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/operatordecision"
)

type service struct {
	reconciler internalreconcile.InvoiceReconciler
	publisher  operatordecision.Publisher
}

type ingestRequest struct {
	Provider           string    `json:"provider"`
	InvoiceID          string    `json:"invoice_id"`
	LineID             string    `json:"line_id"`
	ProviderInstanceID string    `json:"provider_instance_id"`
	AmountMinor        int64     `json:"amount_minor"`
	Currency           string    `json:"currency"`
	Provenance         string    `json:"provenance"`
	OccurredAt         time.Time `json:"occurred_at"`
	RangeFrom          time.Time `json:"range_from"`
	RangeTo            time.Time `json:"range_to"`
	ReplacesExternalID string    `json:"replaces_external_id,omitempty"`
}

// NewModule mounts the provider invoice endpoints. A nil ledger leaves
// ingest and approval available while posting fails closed with a clear
// configuration refusal.
func NewModule(db *sql.DB, reconciler internalreconcile.InvoiceReconciler, publisher operatordecision.Publisher) (module.Module, error) {
	if db == nil {
		return module.Module{}, errors.New("invoice reconciliation database is required")
	}
	if reconciler.DB == nil {
		reconciler.DB = db
	}
	if reconciler.Now == nil {
		reconciler.Now = time.Now
	}
	s := &service{reconciler: reconciler, publisher: publisher}
	return module.Module{
		Name: "provider-invoices",
		Mount: func(r *mux.Router) {
			api := r.PathPrefix("/api/v1/provider-invoices").Subrouter()
			api.Use(s.requireOperator)
			api.HandleFunc("", s.ingest).Methods(http.MethodPost)
			api.HandleFunc("/{id}", s.status).Methods(http.MethodGet)
			api.HandleFunc("/{id}/post", s.post).Methods(http.MethodPost)
		},
		Endpoints: Endpoints,
	}, nil
}

func (s *service) requireOperator(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := ownership.RequireProviderOperator(r.Context(), r.Header); err != nil {
			writeError(w, http.StatusForbidden, "provider_operator_required", "provider invoice operations require a verified local operator")
			return
		}
		// A form on another page can press with the owner's cookie, but it cannot
		// send this type without the browser asking here first.
		if kind, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); r.Method != http.MethodGet && (err != nil || kind != "application/json") {
			writeError(w, http.StatusUnsupportedMediaType, "json_required", "send this as application/json")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *service) ingest(w http.ResponseWriter, r *http.Request) {
	if s.publisher == nil {
		writeError(w, http.StatusServiceUnavailable, "approval_publisher_unavailable", "invoice approval publisher is not configured")
		return
	}
	var req ingestRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	line, err := internalreconcile.NormalizeInvoiceSourceLine(internalreconcile.InvoiceSourceFacts{
		Provider: req.Provider, InvoiceID: req.InvoiceID, LineID: req.LineID,
		ProviderInstanceID: req.ProviderInstanceID, AmountMinor: req.AmountMinor,
		Currency: req.Currency, Provenance: req.Provenance,
		OccurredAt: req.OccurredAt, RangeFrom: req.RangeFrom, RangeTo: req.RangeTo,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_invoice_line", err.Error())
		return
	}
	var externalID string
	if strings.TrimSpace(req.ReplacesExternalID) != "" {
		externalID, err = s.reconciler.RecordCorrection(r.Context(), strings.TrimSpace(req.ReplacesExternalID), line)
	} else {
		externalID, err = s.reconciler.RecordFixtureOrSource(r.Context(), line)
	}
	if err != nil {
		status := http.StatusConflict
		if errors.Is(err, internalreconcile.ErrInvoiceUnmatched) {
			status = http.StatusUnprocessableEntity
		}
		writeError(w, status, errorCode(err), sentence(err))
		return
	}
	eventID, err := s.reconciler.RequestInvoiceApproval(r.Context(), externalID, s.publisher)
	if err != nil {
		writeError(w, http.StatusConflict, errorCode(err), sentence(err))
		return
	}
	state, _ := s.reconciler.Status(r.Context(), externalID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"external_id": externalID, "state": state.State, "approval_event_id": eventID,
	})
}

func (s *service) status(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	status, err := s.reconciler.Status(r.Context(), id)
	if err != nil {
		code := http.StatusConflict
		if errors.Is(err, internalreconcile.ErrInvoiceUnmatched) {
			code = http.StatusNotFound
		}
		writeError(w, code, errorCode(err), sentence(err))
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (s *service) post(w http.ResponseWriter, r *http.Request) {
	id := mux.Vars(r)["id"]
	status, err := s.reconciler.Status(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, errorCode(err), sentence(err))
		return
	}
	var posting string
	if status.Correction {
		posting, err = s.reconciler.ConfirmCorrectionAndPost(r.Context(), id)
	} else {
		posting, err = s.reconciler.ConfirmAndPost(r.Context(), id)
	}
	if err != nil {
		writeError(w, http.StatusConflict, errorCode(err), sentence(err))
		return
	}
	updated, _ := s.reconciler.Status(r.Context(), id)
	writeJSON(w, http.StatusOK, map[string]any{"external_id": id, "posting_id": posting, "state": updated.State})
}

// sentence is what a person reads. A failure without a code of its own is this
// computer's, so its text goes to the log.
func sentence(err error) string {
	if errorCode(err) != unknownFailure {
		return err.Error()
	}
	return plain.Of(err, plain.Fault)
}

const unknownFailure = "invoice_reconciliation_failed"

func errorCode(err error) string {
	switch {
	case errors.Is(err, internalreconcile.ErrInvoiceUnmatched):
		return "invoice_unmatched"
	case errors.Is(err, internalreconcile.ErrInvoiceConfirmation):
		return "invoice_confirmation_required"
	case errors.Is(err, internalreconcile.ErrInvoiceIdentityReuse):
		return "invoice_identity_reuse"
	case errors.Is(err, context.Canceled):
		return "request_canceled"
	default:
		return unknownFailure
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]any{"code": code, "message": fmt.Sprint(message)}})
}
