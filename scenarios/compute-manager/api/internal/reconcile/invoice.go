package reconcile

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/operatordecision"
)

var (
	ErrInvoiceUnmatched     = errors.New("invoice line does not match an approved reservation")
	ErrInvoiceConfirmation  = errors.New("invoice line requires an explicit operator confirmation")
	ErrInvoiceIdentityReuse = errors.New("invoice source identity was reused with different accounting facts")
)

// InvoiceLine is a normalized provider fact. InvoiceID and LineID must come
// from the provider's stable source identity; callers must never synthesize a
// live source ID from a timestamp or local instance ID. Fixture provenance is
// explicit and is never inferred from an ID prefix.
type InvoiceLine struct {
	Provider, InvoiceID, LineID string
	ProviderInstanceID          string
	AmountMinor                 int64 // signed ledger amount; expense lines are negative
	Currency, Provenance        string
	OccurredAt                  time.Time
	RangeFrom, RangeTo          time.Time
}

// InvoiceSourceFacts is the strict boundary for turning a provider observation
// into a matchable invoice line. Values are deliberately supplied by the
// source adapter; this function never derives stable IDs or currency.
type InvoiceSourceFacts struct {
	Provider, InvoiceID, LineID, ProviderInstanceID string
	AmountMinor                                     int64
	Currency, Provenance                            string
	OccurredAt, RangeFrom, RangeTo                  time.Time
}

func NormalizeInvoiceSourceLine(f InvoiceSourceFacts) (InvoiceLine, error) {
	if strings.TrimSpace(f.Provider) == "" || strings.TrimSpace(f.InvoiceID) == "" || strings.TrimSpace(f.LineID) == "" || strings.TrimSpace(f.ProviderInstanceID) == "" {
		return InvoiceLine{}, fmt.Errorf("provider, stable invoice and line IDs, and provider instance ID are required")
	}
	if f.AmountMinor == 0 || strings.TrimSpace(f.Currency) == "" || strings.TrimSpace(f.Provenance) == "" {
		return InvoiceLine{}, fmt.Errorf("nonzero minor amount, currency, and provenance are required")
	}
	if f.OccurredAt.IsZero() || f.RangeFrom.IsZero() || f.RangeTo.IsZero() || !f.RangeFrom.Before(f.RangeTo) {
		return InvoiceLine{}, fmt.Errorf("occurrence and valid source date range are required")
	}
	return InvoiceLine{Provider: strings.TrimSpace(f.Provider), InvoiceID: strings.TrimSpace(f.InvoiceID), LineID: strings.TrimSpace(f.LineID), ProviderInstanceID: strings.TrimSpace(f.ProviderInstanceID), AmountMinor: f.AmountMinor, Currency: strings.ToUpper(strings.TrimSpace(f.Currency)), Provenance: strings.TrimSpace(f.Provenance), OccurredAt: f.OccurredAt.UTC(), RangeFrom: f.RangeFrom.UTC(), RangeTo: f.RangeTo.UTC()}, nil
}

func (l InvoiceLine) ExternalID() string {
	return strings.Join([]string{"compute-manager", l.Provider, "invoice", l.InvoiceID, "line", l.LineID}, ":")
}

func invoiceTimeFact(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func invoiceFactsDigest(line InvoiceLine, instanceID, reservationID, quoteID string, destination InvoiceDestination, original *invoiceOriginal) string {
	facts := struct {
		Provider, InvoiceID, LineID, ProviderInstanceID                                                                         string
		AmountMinor                                                                                                             int64
		Currency, Provenance, OccurredAt, RangeFrom, RangeTo, InstanceID, ReservationID, QuoteID, LedgerBookID, LedgerAccountID string
		Original                                                                                                                *invoiceOriginal `json:",omitempty"`
	}{line.Provider, line.InvoiceID, line.LineID, line.ProviderInstanceID, line.AmountMinor, strings.ToUpper(strings.TrimSpace(line.Currency)), line.Provenance, line.OccurredAt.UTC().Format(time.RFC3339Nano), invoiceTimeFact(line.RangeFrom), invoiceTimeFact(line.RangeTo), instanceID, reservationID, quoteID, destination.BookID, destination.AccountID, original}
	encoded, _ := json.Marshal(facts)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// InvoiceDestination is the explicitly selected Money Ledger posting target.
// It is persisted and included in the approval digest so a confirmation cannot
// be replayed against a different book or account.
type InvoiceDestination struct{ BookID, AccountID string }

func (d InvoiceDestination) Validate() error {
	if strings.TrimSpace(d.BookID) == "" || strings.TrimSpace(d.AccountID) == "" {
		return fmt.Errorf("Money Ledger book and account must be explicitly configured")
	}
	return nil
}

type InvoicePosting struct {
	Line        InvoiceLine
	ExternalID  string
	Destination InvoiceDestination
}

type InvoiceReversal struct {
	PostingID string
	Reason    string
	Original  InvoicePosting
}

// InvoiceLedger is the narrow supported event-ingest/reversal seam. A
// production implementation must call Money Ledger's generated Connect API;
// tests may use a fixture implementation but cannot claim a ledger post.
type InvoiceLedger interface {
	PostInvoice(context.Context, InvoicePosting) (postingID string, err error)
	ReverseInvoice(context.Context, InvoiceReversal) (reversalPostingID string, err error)
}

type InvoiceReconciler struct {
	DB          *sql.DB
	Ledger      InvoiceLedger
	Destination InvoiceDestination
	Now         func() time.Time
}

const InvoiceApprovalEventType = "compute-manager.provider-invoice-post.decision_requested.v1"

// RequestInvoiceApproval emits a durable, deterministic Notification Hub ask.
// The invoice receipt itself is the pending record; its digest is carried in
// the Hub correlation so the verified answer cannot authorize changed facts.
func (r InvoiceReconciler) RequestInvoiceApproval(ctx context.Context, externalID string, publisher operatordecision.Publisher) (string, error) {
	if r.DB == nil || publisher == nil {
		return "", fmt.Errorf("invoice confirmation store and Notification Hub publisher are required")
	}
	record, err := readInvoice(ctx, r.DB, externalID)
	if err != nil {
		return "", err
	}
	if record.State != "awaiting_confirmation" && record.State != "correction_pending" {
		return "", ErrInvoiceConfirmation
	}
	created, err := time.Parse(time.RFC3339Nano, record.CreatedAt)
	if err != nil {
		return "", err
	}
	line, digest := record.Line, record.Digest
	instanceID, reservationID, quoteID := record.InstanceID, record.ReservationID, record.QuoteID
	bookID, accountID := record.Destination.BookID, record.Destination.AccountID
	reverses := ""
	if record.Original != nil {
		reverses = record.Original.ExternalID
	}
	facts := operatordecision.Facts{
		Subject:    "Provider invoice needs approval",
		Question:   fmt.Sprintf("Post %s %d minor units for %s invoice %s line %s?", strings.ToUpper(line.Currency), line.AmountMinor, line.Provider, line.InvoiceID, line.LineID),
		Options:    []operatordecision.Option{{Key: "approve", Label: "Approve this invoice post"}, {Key: "decline", Label: "Do not post"}},
		Reversible: false, Urgency: "high",
		BigPicture:       "This records one provider invoice line against the approved Compute Manager reservation. No provider is contacted and no infrastructure is changed.",
		TechnicalDetails: fmt.Sprintf("Source: %s\nInvoice: %s\nLine: %s\nProvider instance: %s\nCompute Manager instance: %s\nReservation: %s\nSpend quote: %s\nAmount: %d %s minor units\nInvoice period: %s to %s\nLedger book: %s\nLedger account: %s\nInvoice digest: %s\nProvenance: %s\nCorrection of: %s", line.Provider, line.InvoiceID, line.LineID, line.ProviderInstanceID, instanceID, reservationID, quoteID, line.AmountMinor, strings.ToUpper(line.Currency), rangeDisplay(line.RangeFrom), rangeDisplay(line.RangeTo), bookID, accountID, digest, line.Provenance, reverses),
		Correlation:      map[string]string{"invoice_external_id": externalID, "invoice_digest": digest, "reservation_id": reservationID, "quote_id": quoteID, "ledger_book_id": bookID, "ledger_account_id": accountID},
	}
	if record.Original != nil {
		prior, err := readInvoice(ctx, r.DB, record.Original.ExternalID)
		if err != nil {
			return "", err
		}
		if prior.State != "posted" || !prior.Approved || *prior.original() != *record.Original {
			return "", ErrInvoiceConfirmation
		}
		facts.Subject = "Provider invoice correction needs approval"
		facts.Question = fmt.Sprintf("Reverse the %s %d minor-unit posting for invoice %s line %s and replace it with %d minor units for invoice %s line %s?", prior.Line.Currency, prior.Line.AmountMinor, prior.Line.InvoiceID, prior.Line.LineID, line.AmountMinor, line.InvoiceID, line.LineID)
		facts.BigPicture = "This adds one reversing entry and one replacement to Money Ledger. The original expense remains in its audit history."
		facts.Options[0].Label = "Approve reversal and replacement"
		facts.TechnicalDetails += "\nOriginal posting " + prior.PostingID
	}
	if err := facts.Validate(); err != nil {
		return "", fmt.Errorf("invoice confirmation facts invalid: %w", err)
	}
	event := operatordecision.BuildEventTyped("compute-manager", InvoiceApprovalEventType, created, facts)
	eventID := operatordecision.EventID(event)
	if record.EventID != "" && record.EventID != eventID {
		return "", ErrInvoiceIdentityReuse
	}
	result, err := r.DB.ExecContext(ctx, `UPDATE invoice_reconciliation_receipts SET confirmation_event_id=?,updated_at=? WHERE external_id=? AND invoice_digest=? AND state IN ('awaiting_confirmation','correction_pending') AND (confirmation_event_id='' OR confirmation_event_id=?)`, eventID, r.now(), externalID, digest, eventID)
	if err != nil {
		return "", err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return "", err
	}
	if changed == 0 {
		return "", ErrInvoiceConfirmation
	}
	if err := publisher.PublishDomainEvent(ctx, event); err != nil {
		return eventID, fmt.Errorf("publish invoice phone confirmation: %w", err)
	}
	return eventID, nil
}

func rangeDisplay(value time.Time) string {
	if value.IsZero() {
		return "unknown"
	}
	return value.UTC().Format(time.RFC3339)
}

// InvoiceApprovalEffect is attached only to Compute Manager's verified
// operatordecision webhook with an ask-reader configured. Apply consumes the
// Hub read-back (not the signed event claim) and persists a typed human receipt.
type InvoiceApprovalEffect struct {
	DB     *sql.DB
	Now    func() time.Time
	Reader operatordecision.AskReader
}

func (e InvoiceApprovalEffect) Handles(eventType string) bool {
	return eventType == InvoiceApprovalEventType
}

func (e InvoiceApprovalEffect) Apply(ctx context.Context, resolution operatordecision.DecisionResolution) (bool, error) {
	if !e.Handles(resolution.SourceEventType) || resolution.Source != "compute-manager" {
		return false, nil
	}
	if e.DB == nil || e.Reader == nil || resolution.AskID == "" {
		return true, fmt.Errorf("invoice approval requires durable receipts and Notification Hub read-back")
	}
	hubAsk, err := e.Reader.ReadAsk(ctx, resolution.AskID)
	if err != nil {
		return true, fmt.Errorf("read invoice decision from Notification Hub: %w", err)
	}
	verified, err := operatordecision.VerifiedResolution(resolution, hubAsk)
	if err != nil {
		return true, fmt.Errorf("verify invoice decision from Notification Hub: %w", err)
	}
	resolution = verified
	externalID := resolution.Correlation["invoice_external_id"]
	digest := resolution.Correlation["invoice_digest"]
	if externalID == "" || digest == "" {
		return true, fmt.Errorf("verified invoice decision is missing its correlation")
	}
	approved := resolution.State == operatordecision.StateAnswered && resolution.Answer == "approve" && !resolution.ByDefault && resolution.AnsweredByIdentityKind == "verified_human" && strings.TrimSpace(resolution.AnsweredBy) != "" && strings.TrimSpace(resolution.AnsweredByIdentitySource) != ""
	declined := resolution.State == operatordecision.StateAnswered && resolution.Answer == "decline" && !resolution.ByDefault && resolution.AnsweredByIdentityKind == "verified_human" && strings.TrimSpace(resolution.AnsweredBy) != "" && strings.TrimSpace(resolution.AnsweredByIdentitySource) != ""
	if !approved && !declined {
		return true, nil
	}
	resolved := resolution.AnsweredAt
	if resolved == "" {
		resolved = resolution.ResolvedAt
	}
	parsed, err := time.Parse(time.RFC3339Nano, resolved)
	if err != nil {
		return true, fmt.Errorf("verified invoice decision has invalid answer time")
	}
	tx, err := e.DB.BeginTx(ctx, nil)
	if err != nil {
		return true, err
	}
	defer tx.Rollback()
	record, err := readInvoice(ctx, tx, externalID)
	if err != nil {
		return true, err
	}
	state, storedDigest, confirmationEventID := record.State, record.Digest, record.EventID
	reservationID, quoteID, bookID, accountID := record.ReservationID, record.QuoteID, record.Destination.BookID, record.Destination.AccountID
	if storedDigest != digest {
		return true, ErrInvoiceIdentityReuse
	}
	if confirmationEventID == "" || confirmationEventID != resolution.RequesterRef || resolution.Correlation["reservation_id"] != reservationID || resolution.Correlation["quote_id"] != quoteID || resolution.Correlation["ledger_book_id"] != bookID || resolution.Correlation["ledger_account_id"] != accountID {
		return true, ErrInvoiceIdentityReuse
	}
	// An ask and an invoice may each be confirmed only once. This immutable
	// binding survives process restart and makes webhook redelivery a no-op only
	// when every verified-human and invoice identity field is identical.
	var oldExternal, oldRequester, oldDigest, oldAnswer, oldActor, oldSource string
	err = tx.QueryRowContext(ctx, `SELECT external_id,requester_ref,invoice_digest,answer,answered_by,identity_source FROM invoice_confirmation_receipts WHERE ask_id=?`, resolution.AskID).Scan(&oldExternal, &oldRequester, &oldDigest, &oldAnswer, &oldActor, &oldSource)
	if err == nil {
		if oldExternal == externalID && oldRequester == resolution.RequesterRef && oldDigest == digest && oldAnswer == resolution.Answer && oldActor == resolution.AnsweredBy && oldSource == resolution.AnsweredByIdentitySource {
			return true, nil
		}
		return true, ErrInvoiceConfirmation
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return true, err
	}
	var anotherAsk string
	err = tx.QueryRowContext(ctx, `SELECT ask_id FROM invoice_confirmation_receipts WHERE external_id=?`, externalID).Scan(&anotherAsk)
	if err == nil {
		return true, ErrInvoiceConfirmation
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return true, err
	}
	newState := "declined"
	if approved {
		newState = "confirmed"
		if state == "correction_pending" {
			newState = "correction_confirmed"
		}
	}
	allowed := state == "awaiting_confirmation" || state == "correction_pending"
	if !allowed {
		return true, ErrInvoiceConfirmation
	}
	verifiedAt := parsed.UTC().Format(time.RFC3339Nano)
	if _, err = tx.ExecContext(ctx, `INSERT INTO invoice_confirmation_receipts(ask_id,external_id,requester_ref,invoice_digest,answer,answered_by,identity_source,verified_at,recorded_at) VALUES(?,?,?,?,?,?,?,?,?)`, resolution.AskID, externalID, resolution.RequesterRef, digest, resolution.Answer, resolution.AnsweredBy, resolution.AnsweredByIdentitySource, verifiedAt, e.now()); err != nil {
		return true, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE invoice_reconciliation_receipts SET state=?,confirmation_ask_id=?,confirmation_actor=?,confirmation_identity_source=?,confirmation_digest=?,confirmed_at=?,updated_at=? WHERE external_id=? AND invoice_digest=? AND state=?`, newState, resolution.AskID, resolution.AnsweredBy, resolution.AnsweredByIdentitySource, digest, verifiedAt, e.now(), externalID, digest, state)
	if err != nil {
		return true, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return true, err
	}
	if changed != 1 {
		return true, ErrInvoiceConfirmation
	}
	if err = tx.Commit(); err != nil {
		return true, err
	}
	return true, nil
}

// RecordFixtureOrSource persists a normalized line only when it resolves to
// the exact local instance, reservation, approved admission, and approved quote.
// It deliberately does not post: a separate explicit confirmation is required.
func (r InvoiceReconciler) RecordFixtureOrSource(ctx context.Context, line InvoiceLine) (string, error) {
	return r.recordInvoice(ctx, line, "")
}

// RecordCorrection links a replacement to one approved and posted expense
// in the same transaction that admits the new source line.
func (r InvoiceReconciler) RecordCorrection(ctx context.Context, originalExternalID string, corrected InvoiceLine) (string, error) {
	if originalExternalID == "" || originalExternalID == corrected.ExternalID() {
		return "", ErrInvoiceIdentityReuse
	}
	return r.recordInvoice(ctx, corrected, originalExternalID)
}

func (r InvoiceReconciler) recordInvoice(ctx context.Context, line InvoiceLine, reverses string) (string, error) {
	if r.DB == nil {
		return "", fmt.Errorf("invoice reconciliation database is unavailable")
	}
	if err := r.Destination.Validate(); err != nil {
		return "", err
	}
	if line.Provider == "" || line.InvoiceID == "" || line.LineID == "" || line.ProviderInstanceID == "" || line.Currency == "" || line.Provenance == "" || line.AmountMinor == 0 || line.OccurredAt.IsZero() {
		return "", fmt.Errorf("invoice line requires provider, stable invoice and line IDs, instance, amount, currency, provenance and occurrence time")
	}
	if line.RangeFrom.IsZero() || line.RangeTo.IsZero() || !line.RangeFrom.Before(line.RangeTo) {
		return "", fmt.Errorf("invoice line requires a complete, ordered source date range")
	}
	externalID := line.ExternalID()
	now := r.now()
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	target, err := matchInvoiceRental(ctx, tx, line)
	if err != nil {
		return "", err
	}
	instanceID, reservationID, quoteID := target.instance, target.reservation, target.quote
	state := "awaiting_confirmation"
	var original *invoiceOriginal
	if reverses != "" {
		prior, err := readInvoice(ctx, tx, reverses)
		if err != nil {
			return "", err
		}
		if prior.InstanceID != instanceID || prior.ReservationID != reservationID || prior.QuoteID != quoteID || prior.Destination != r.Destination {
			return "", ErrInvoiceUnmatched
		}
		if !prior.Approved || prior.PostingID == "" || (prior.State != "posted" && prior.State != "reversed") {
			return "", ErrInvoiceConfirmation
		}
		var competing bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM invoice_reconciliation_receipts WHERE reverses_external_id=? AND external_id<>? AND state<>'declined')`, reverses, externalID).Scan(&competing); err != nil {
			return "", err
		}
		if competing {
			return "", ErrInvoiceIdentityReuse
		}
		original = prior.original()
		state = "correction_pending"
		if prior.State == "reversed" {
			accepted, err := readInvoice(ctx, tx, externalID)
			if err != nil || accepted.State != "posted" || accepted.Original == nil || *accepted.Original != *original {
				return "", ErrInvoiceConfirmation
			}
		}
	}
	digest := invoiceFactsDigest(line, instanceID, reservationID, quoteID, r.Destination, original)
	_, err = tx.ExecContext(ctx, `INSERT INTO invoice_reconciliation_receipts
		(external_id,provider,invoice_id,line_id,provider_instance_id,instance_id,reservation_id,quote_id,ledger_book_id,ledger_account_id,amount_minor,currency,occurred_at,range_from,range_to,provenance,state,invoice_digest,reverses_external_id,created_at,updated_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(external_id) DO NOTHING`,
		externalID, line.Provider, line.InvoiceID, line.LineID, line.ProviderInstanceID, instanceID, reservationID, quoteID, r.Destination.BookID, r.Destination.AccountID, line.AmountMinor, strings.ToUpper(line.Currency), line.OccurredAt.UTC().Format(time.RFC3339Nano), invoiceTimeFact(line.RangeFrom), invoiceTimeFact(line.RangeTo), line.Provenance, state, digest, reverses, now, now)
	if err != nil {
		return "", err
	}
	observed, err := readInvoice(ctx, tx, externalID)
	if err != nil {
		return "", err
	}
	if observed.Digest != digest {
		return "", ErrInvoiceIdentityReuse
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return externalID, nil
}

func (r InvoiceReconciler) now() string {
	if r.Now != nil {
		return r.Now().UTC().Format(time.RFC3339Nano)
	}
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func (e InvoiceApprovalEffect) now() string {
	if e.Now != nil {
		return e.Now().UTC().Format(time.RFC3339Nano)
	}
	return time.Now().UTC().Format(time.RFC3339Nano)
}
