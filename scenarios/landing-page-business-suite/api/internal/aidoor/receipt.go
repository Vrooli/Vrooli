package aidoor

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
)

// callerOperationID preserves the dispatch identity across response loss. The
// caller's key is an idempotency identity, never a raw Gateway operation ID.
func callerOperationID(key Key, idempotencyKey string) string {
	digest := sha256.Sum256([]byte(key.ID + ":" + idempotencyKey))
	return fmt.Sprintf("%x-%x-%x-%x-%x", digest[:4], digest[4:6], digest[6:8], digest[8:10], digest[10:16])
}

// publicAccountingReceipt deliberately excludes the private Gateway receipt's
// content, routing, cost and model details. Settled describes accounting only;
// it does not claim that the caller received a successful provider response.
type publicAccountingReceipt struct {
	Status         string `json:"status"`
	ChargedCredits *int64 `json:"charged_credits,omitempty"`
}

func (d *Door) publicReceipt(w http.ResponseWriter, r *http.Request, key Key) {
	values := r.Header.Values("Idempotency-Key")
	if len(values) != 1 || values[0] == "" {
		fail(w, http.StatusBadRequest, "original Idempotency-Key required")
		return
	}
	operation := callerOperationID(key, values[0])
	result, err := d.accountingReceipt(r.Context(), key, operation)
	if err != nil {
		fail(w, http.StatusServiceUnavailable, "receipt unavailable")
		return
	}
	if result.Status == "pending" {
		gatewayRun, markerErr := d.Keys.IsGatewayRun(r.Context(), operation, key)
		if markerErr != nil {
			fail(w, http.StatusServiceUnavailable, "receipt unavailable")
			return
		}
		if !gatewayRun {
			// Only an authenticated, matching durable claim may reach the private
			// recovery owner. Recovery can settle a hold but can never dispatch.
			_ = d.recover(r.Context(), key, operation)
			result, err = d.accountingReceipt(r.Context(), key, operation)
			if err != nil {
				fail(w, http.StatusServiceUnavailable, "receipt unavailable")
				return
			}
		}
	}
	status := http.StatusOK
	switch result.Status {
	case "unknown":
		status = http.StatusNotFound
	case "pending":
		status = http.StatusAccepted
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(result)
}

func (d *Door) accountingReceipt(ctx context.Context, key Key, operation string) (publicAccountingReceipt, error) {
	status, charged, err := d.Keys.AccountingReceipt(ctx, operation, key)
	if err != nil {
		return publicAccountingReceipt{}, err
	}
	return publicAccountingReceipt{Status: status, ChargedCredits: charged}, nil
}
