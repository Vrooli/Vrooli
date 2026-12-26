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

// invoiceRental resolves only an approved, owned billing interval. A provider
// identifier, a monthly budget ceiling or a ledger account by itself does not
// identify an invoice's rental. An overdue server can still generate costs
// until exact provider absence is confirmed, even after subscription expiry.
type invoiceRental struct{ instance, reservation, quote string }

func matchInvoiceRental(ctx context.Context, db invoiceReader, line InvoiceLine) (invoiceRental, error) {
	var target invoiceRental
	var created, destroyed string
	var count int
	err := db.QueryRowContext(ctx, `SELECT i.id,r.id,q.id,i.created_at,i.destroyed_at,COUNT(*) OVER ()
        FROM instances i
        JOIN reservations r ON r.id=i.reservation_id AND r.instance_id=i.id
            AND r.meter_key='compute_minutes' AND r.state IN ('held','finalized')
        JOIN instance_intents n ON n.id=r.intent_id AND n.instance_id=i.provider_instance_id
            AND n.provider=i.provider AND n.requested_by=i.tenant AND n.state='fulfilled'
            AND n.idempotency_key=i.spend_idempotency_key
        JOIN spend_quotes q ON q.idempotency_key=n.idempotency_key AND q.provider=i.provider
            AND q.region=i.region AND q.size=i.size AND q.state='approved'
        JOIN spend_admissions a ON a.quote_id=q.id AND a.idempotency_key=n.idempotency_key
            AND a.decision='approved' AND a.cap_currency=q.currency AND a.cap_tax_basis=q.tax_basis
            AND q.monthly_minor BETWEEN 0 AND a.cap_monthly_minor
        WHERE i.tenant<>'' AND i.provider=? AND i.provider_instance_id=? AND q.currency=UPPER(?)
        AND ((i.state IN ('destroyed','INSTANCE_STATE_DESTROYED')) =
             (i.destroyed_at NOT IN ('','1970-01-01T00:00:00Z')))`,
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
	if destroyed != "" && destroyed != "1970-01-01T00:00:00Z" {
		end, err := time.Parse(time.RFC3339Nano, destroyed)
		if err != nil || end.Before(start) || !line.RangeFrom.Before(end) {
			return invoiceRental{}, ErrInvoiceUnmatched
		}
	}
	return target, nil
}
