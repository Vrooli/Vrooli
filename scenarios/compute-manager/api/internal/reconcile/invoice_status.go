package reconcile

import "context"

// InvoiceStatus is the operator-visible state of one recorded provider
// invoice line. It contains no secret material and is derived from the
// durable reconciliation receipt.
type InvoiceStatus struct {
	ExternalID         string `json:"external_id"`
	Provider           string `json:"provider"`
	InvoiceID          string `json:"invoice_id"`
	LineID             string `json:"line_id"`
	ProviderInstanceID string `json:"provider_instance_id"`
	InstanceID         string `json:"instance_id"`
	ReservationID      string `json:"reservation_id"`
	QuoteID            string `json:"quote_id"`
	AmountMinor        int64  `json:"amount_minor"`
	Currency           string `json:"currency"`
	State              string `json:"state"`
	Approved           bool   `json:"approved"`
	Correction         bool   `json:"correction"`
	PostingID          string `json:"posting_id,omitempty"`
	ReversalID         string `json:"reversal_id,omitempty"`
}

// Status reads one invoice receipt without mutating state.
func (r InvoiceReconciler) Status(ctx context.Context, externalID string) (InvoiceStatus, error) {
	if r.DB == nil {
		return InvoiceStatus{}, ErrInvoiceUnmatched
	}
	record, err := readInvoice(ctx, r.DB, externalID)
	if err != nil {
		return InvoiceStatus{}, err
	}
	return InvoiceStatus{
		ExternalID: record.ExternalID, Provider: record.Line.Provider, InvoiceID: record.Line.InvoiceID,
		LineID: record.Line.LineID, ProviderInstanceID: record.Line.ProviderInstanceID,
		InstanceID: record.InstanceID, ReservationID: record.ReservationID, QuoteID: record.QuoteID,
		AmountMinor: record.Line.AmountMinor, Currency: record.Line.Currency, State: record.State,
		Approved: record.Approved, Correction: record.Original != nil,
		PostingID: record.PostingID, ReversalID: record.ReversalID,
	}, nil
}
