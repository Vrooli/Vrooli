package serviceorders

import (
	"net/http"

	"github.com/vrooli/vrooli/scenarios/treasury/x402order"

	"landing-page-business-suite-api/internal/commerce"
)

// The direct x402 exchange performs the same staged operations as an Agent
// Manager order. It cannot return success from authorization alone. The paid
// resource is the order receipt, not the private report or a ledger posting.
func (h *Handler) finishX402(w http.ResponseWriter, r *http.Request, order *commerce.ServiceOrder) {
	if order == nil || order.Door != commerce.ServiceOrderDoorX402 || order.Mode != h.mode() {
		writeError(w, http.StatusServiceUnavailable, "missing order")
		return
	}
	if order.State != commerce.ServiceOrderLedgerPending && order.State != commerce.ServiceOrderReconciled {
		settled, err := h.deps.Runtime.VerifyAndCapture(r.Context(), order.ID)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		order = settled
	}
	if order == nil || order.Door != commerce.ServiceOrderDoorX402 || order.Mode != h.mode() {
		writeError(w, http.StatusServiceUnavailable, "missing settlement")
		return
	}
	if order.State == commerce.ServiceOrderDeclined {
		reason := "invalid_payload"
		if order.AuthorizationID != "" {
			reason = "invalid_transaction_state"
		}
		header, err := x402order.RefusalHeader(reason, "")
		if err != nil {
			writeServiceError(w, commerce.ErrTreasuryX402SettlementPending)
			return
		}
		w.Header().Set("Payment-Response", header)
		writeJSON(w, http.StatusPaymentRequired, order)
		return
	}
	if order.State == commerce.ServiceOrderVoided {
		writeError(w, http.StatusUnprocessableEntity, "verification was not delivered and authorization was cancelled")
		return
	}
	if order.State != commerce.ServiceOrderLedgerPending && order.State != commerce.ServiceOrderReconciled {
		writeServiceError(w, commerce.ErrTreasuryX402SettlementPending)
		return
	}
	writeOrder(w, order)
}

// Readback and retries reproduce the original receipt without retaining the
// submitted authorization in LPBS. Delivery still needs an accepted posting.
func writeOrder(w http.ResponseWriter, order *commerce.ServiceOrder) {
	writeVerificationExpiry(w, order)
	if order != nil && (order.Door == commerce.ServiceOrderDoorX402 || order.Door == commerce.ServiceOrderDoorAgentRun) &&
		(order.State == commerce.ServiceOrderLedgerPending || order.State == commerce.ServiceOrderReconciled) {
		receipt, err := order.X402Receipt()
		if err != nil {
			writeServiceError(w, commerce.ErrTreasuryX402SettlementPending)
			return
		}
		w.Header().Set("Payment-Response", receipt)
	}
	writeJSON(w, http.StatusOK, order)
}
