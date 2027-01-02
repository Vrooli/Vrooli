package reconcile

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// The approval of a replacement must cover the specific expense that
// would be reversed. The journal identity is immutable across retries.
type invoiceOriginal struct {
	ExternalID string
	PostingID  string
	Digest     string
}

type invoiceRecord struct {
	InvoicePosting
	InstanceID, ReservationID, QuoteID string
	Digest, State, CreatedAt, EventID  string
	PostingID, ReversalID              string
	Original                           *invoiceOriginal
	Approved                           bool
}

type invoiceReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// Use the same source facts when requesting, accepting and consuming a
// decision. A copied digest cannot authorize changed fields or a new target.
func readInvoice(ctx context.Context, db invoiceReader, id string) (invoiceRecord, error) {
	var r invoiceRecord
	var prior invoiceOriginal
	var occurred, from, to string
	r.ExternalID = id
	l := &r.Line
	err := db.QueryRowContext(ctx, `SELECT i.provider,i.invoice_id,i.line_id,i.provider_instance_id,i.amount_minor,i.currency,i.provenance,
        i.occurred_at,i.range_from,i.range_to,i.instance_id,i.reservation_id,i.quote_id,i.ledger_book_id,i.ledger_account_id,
        i.invoice_digest,i.state,i.created_at,i.confirmation_event_id,i.ledger_posting_id,i.reversal_posting_id,
        i.reverses_external_id,COALESCE(o.ledger_posting_id,''),COALESCE(o.invoice_digest,''),
        EXISTS (SELECT 1 FROM invoice_confirmation_receipts a
            WHERE a.external_id=i.external_id AND a.ask_id=i.confirmation_ask_id AND a.requester_ref=i.confirmation_event_id
            AND a.answer='approve' AND a.invoice_digest=i.invoice_digest AND i.confirmation_digest=i.invoice_digest
            AND a.answered_by=i.confirmation_actor AND a.identity_source=i.confirmation_identity_source AND a.verified_at=i.confirmed_at
            AND a.answered_by<>'' AND a.identity_source<>'' AND a.verified_at<>'' AND a.ask_id<>'' AND a.requester_ref<>'')
        FROM invoice_reconciliation_receipts i LEFT JOIN invoice_reconciliation_receipts o ON o.external_id=i.reverses_external_id
        WHERE i.external_id=?`, id).Scan(&l.Provider, &l.InvoiceID, &l.LineID, &l.ProviderInstanceID, &l.AmountMinor, &l.Currency, &l.Provenance,
		&occurred, &from, &to, &r.InstanceID, &r.ReservationID, &r.QuoteID, &r.Destination.BookID, &r.Destination.AccountID,
		&r.Digest, &r.State, &r.CreatedAt, &r.EventID, &r.PostingID, &r.ReversalID, &prior.ExternalID, &prior.PostingID, &prior.Digest, &r.Approved)
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrInvoiceUnmatched
	}
	if err != nil {
		return r, err
	}
	if prior.ExternalID != "" {
		if prior.ExternalID == id || prior.PostingID == "" || prior.Digest == "" {
			return r, ErrInvoiceIdentityReuse
		}
		r.Original = &prior
	}
	l.OccurredAt, err = time.Parse(time.RFC3339Nano, occurred)
	if err != nil {
		return r, err
	}
	l.RangeFrom, err = time.Parse(time.RFC3339Nano, from)
	if err != nil {
		return r, err
	}
	l.RangeTo, err = time.Parse(time.RFC3339Nano, to)
	if err != nil {
		return r, err
	}
	if l.ExternalID() != id || r.Digest != invoiceFactsDigest(*l, r.InstanceID, r.ReservationID, r.QuoteID, r.Destination, r.Original) {
		return r, ErrInvoiceIdentityReuse
	}
	// A delayed approval must not follow a reassignment. Finished accounting
	// facts remain readable after operational retention has ended.
	if r.State != "posted" && r.State != "reversed" {
		target, err := matchInvoiceRental(ctx, db, *l)
		if err != nil {
			return r, err
		}
		if target != (invoiceRental{r.InstanceID, r.ReservationID, r.QuoteID}) {
			return r, ErrInvoiceIdentityReuse
		}
	}
	return r, nil
}

func (r invoiceRecord) original() *invoiceOriginal {
	return &invoiceOriginal{ExternalID: r.ExternalID, PostingID: r.PostingID, Digest: r.Digest}
}

// invoiceRental resolves only an owned rental, in the currency it was rented
// at, whose time overlaps the line. A provider identifier, a monthly budget
// ceiling or a ledger account by itself does not identify it. An overdue server
// can still generate costs until its exact absence is confirmed.
type invoiceRental struct{ instance, reservation, quote string }

// matchInvoiceRental also finds a server the rental had before it was parked.
// What another app ordered must still have its approved quote. What a person
// rented was admitted by the monthly limit and has none.
func matchInvoiceRental(ctx context.Context, db invoiceReader, line InvoiceLine) (invoiceRental, error) {
	var target invoiceRental
	var created, destroyed string
	var count int
	err := db.QueryRowContext(ctx, `SELECT r.id,r.reservation_id,COALESCE(q.id,''),r.created_at,r.ended_at,COUNT(*) OVER ()
        FROM rentals r
        LEFT JOIN (SELECT q.* FROM spend_quotes q
            JOIN spend_admissions a ON a.quote_id=q.id AND a.idempotency_key=q.idempotency_key
                AND a.decision='approved' AND a.cap_currency=q.currency AND a.cap_tax_basis=q.tax_basis
                AND q.monthly_minor BETWEEN 0 AND a.cap_monthly_minor
            WHERE q.state='approved') q
            ON q.idempotency_key=r.request_key AND q.provider=r.provider AND q.region=r.region AND q.size=r.size
        WHERE r.owner<>'' AND r.provider=?1
        AND (r.server_id=?2 OR EXISTS (SELECT 1 FROM rental_resources s
            WHERE s.rental_id=r.id AND s.kind='server' AND s.provider_resource_id=?2))
        AND COALESCE(q.currency,json_extract(r.detail_json,'$.price.currency'))=UPPER(?3)
        AND (r.purpose='person' OR q.id IS NOT NULL)
        AND (r.reservation_id='' OR EXISTS (SELECT 1 FROM reservations h
            WHERE h.id=r.reservation_id AND h.meter_key='compute_minutes' AND h.state IN ('held','finalized')))
        AND (r.state='ended')=(r.ended_at<>'')`,
		line.Provider, line.ProviderInstanceID, line.Currency).Scan(&target.instance, &target.reservation, &target.quote, &created, &destroyed, &count)
	if errors.Is(err, sql.ErrNoRows) {
		return invoiceRental{}, ErrInvoiceUnmatched
	}
	if err != nil {
		return invoiceRental{}, err
	}
	start, err := time.Parse(time.RFC3339Nano, created)
	if count != 1 || err != nil || start.IsZero() || !line.RangeTo.After(start) {
		return invoiceRental{}, ErrInvoiceUnmatched
	}
	if destroyed != "" {
		end, err := time.Parse(time.RFC3339Nano, destroyed)
		if err != nil || end.Before(start) || !line.RangeFrom.Before(end) {
			return invoiceRental{}, ErrInvoiceUnmatched
		}
	}
	return target, nil
}
