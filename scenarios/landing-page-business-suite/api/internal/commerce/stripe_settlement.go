package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/moneyledger"
	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"landing-page-business-suite-api/internal/stripefacts"
)

// A balance export is evidence only after checking exact Stripe lineage,
// including subscription ownership. The journal alone cannot establish it.
type matchedCheckout struct {
	session, subscription string
	paid                  time.Time
	charge                stripefacts.Charge
	result                placement.Settlement
}

func adjustment(c stripefacts.Charge, s stripefacts.Statement) placement.Adjustment {
	return placement.Adjustment{Refunded: c.Refunded, Disputes: c.Disputes, Losses: c.Losses,
		Fees: c.Fees, Pending: s.PendingRefunds[c.Charge]}
}

func captureEvidence(ctx context.Context, tx *sql.Tx, bundle string, s stripefacts.Statement, c stripefacts.Charge) (matchedCheckout, error) {
	var match matchedCheckout
	err := tx.QueryRowContext(ctx, stripefacts.CheckoutEvidence+`
      SELECT c.session_id,coalesce(c.subscription_id,''),p.paid_at
      FROM checkout_sessions c JOIN stripe_checkout_evidence p USING(session_id)
      JOIN stripe_checkout_fees f ON f.session_id=c.session_id AND f.livemode=p.livemode
        AND f.payment_intent_id=p.payment_intent_id AND f.currency=p.currency AND f.amount_minor=p.amount_minor
      WHERE p.livemode IS TRUE AND f.payment_intent_id=$1 AND f.transaction_id=$2 AND f.charge_id=$3
        AND f.currency=$4 AND f.amount_minor=$5 AND f.fee_minor=$6
        AND c.metadata->>'bundle_key'=$7 AND NOT (c.metadata ? 'lpbs_py1_test_run_id')`,
		c.Source, c.ID, c.Charge, c.Currency, c.Amount, *c.Fee, bundle).Scan(&match.session, &match.subscription, &match.paid)
	if err != nil {
		return matchedCheckout{}, err
	}
	if !match.paid.Before(s.Through) {
		return matchedCheckout{}, stripefacts.ErrSettlement
	}
	match.charge = c
	r := placement.Settlement{Through: s.Through.UTC(), Initial: adjustment(c, s), ProcessorNet: c.ProcessorNet}
	if tax, known := s.Taxes[c.Charge]; known {
		r.Tax = &tax
		if r.Initial.Pending == 0 && c.Disputes == 0 {
			sales := c.Amount - c.Refunded - c.Losses - tax
			afterFees := sales - c.Fees
			r.NetSales = &sales
			r.InitialNet = &afterFees
		}
	}
	match.result = r
	return match, nil
}

func (m *matchedCheckout) attachCycles(ctx context.Context, tx *sql.Tx, s stripefacts.Statement, cycles map[string]stripefacts.Charge) error {
	if m.subscription == "" {
		return nil
	}
	// Require one original paid checkout, and exactly one matching movement
	// for every verified positive invoice before the watermark. Conflicting
	// invoices survive the left join as unavailable evidence.
	var parents int
	err := tx.QueryRowContext(ctx, stripefacts.CheckoutEvidence+` SELECT count(*) FROM checkout_sessions c
      JOIN stripe_checkout_evidence p USING(session_id) WHERE p.amount_minor>0 AND p.livemode IS TRUE AND c.subscription_id=$1`, m.subscription).Scan(&parents)
	if err != nil {
		return err
	}
	if parents != 1 {
		return stripefacts.ErrSettlement
	}
	rows, err := tx.QueryContext(ctx, `WITH paid AS (`+stripefacts.PaidCycles+`), observed AS (
        SELECT DISTINCT e.stripe_object_id AS invoice_id FROM stripe_cycle_payment_evidence i
        JOIN stripe_webhook_events e USING(stripe_event_id)
        WHERE i.subscription_id=$1 AND e.status='processed' AND e.event_type='invoice.paid' AND i.paid_at<$2
    ) SELECT observed.invoice_id, p.amount_minor, p.currency, p.paid_at FROM observed
      LEFT JOIN paid p ON observed.invoice_id=p.invoice_id AND p.subscription_id=$1`, m.subscription, s.Through)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var invoice, currency string
		var amount int64
		var at time.Time
		if err := rows.Scan(&invoice, &amount, &currency, &at); err != nil {
			return err
		}
		c, ok := cycles[invoice]
		if !ok || currency != s.Currency || amount != c.Amount || !at.After(m.paid) || c.Effective.Before(m.charge.Effective) {
			return stripefacts.ErrSettlement
		}
		delete(cycles, invoice)
		a := adjustment(c, s)
		r := &m.result
		r.RenewalGross += c.Amount
		r.Renewals.Fees += a.Fees
		r.Renewals.Refunded += a.Refunded
		r.Renewals.Pending += a.Pending
		r.Renewals.Disputes += a.Disputes
		r.Renewals.Losses += a.Losses
		r.ProcessorNet += c.ProcessorNet
	}
	return rows.Err()
}

// ObserveReconciledSettlement is the owner boundary for an already-private,
// independently sourced statement and a dedicated journal account. This is a
// local projection only. It does not obtain credentials, move funds, post to
// the journal or accept caller-supplied totals through the metrics API.
// Callers own the transaction and must roll back on any error.
func ObserveReconciledSettlement(ctx context.Context, tx *sql.Tx, bundle string, s stripefacts.Statement, scope moneyledger.JournalScope, postings []*sharedpb.Posting) error {
	if tx == nil || bundle == "" || s.Mode != "live" || s.Through.After(time.Now().UTC()) {
		return stripefacts.ErrSettlement
	}
	proof, err := s.Reconcile(scope, postings)
	if err != nil {
		return err
	}
	cycles := map[string]stripefacts.Charge{}
	var matches []matchedCheckout
	for _, c := range proof.Charges {
		if c.Kind == "renewal" {
			cycles[c.Source] = c
			continue
		}
		m, err := captureEvidence(ctx, tx, bundle, s, c)
		if err != nil {
			return err
		}
		matches = append(matches, m)
	}
	for i := range matches {
		m := &matches[i]
		if err = m.attachCycles(ctx, tx, s, cycles); err != nil {
			return err
		}
		if !m.result.Valid(m.charge.Amount) {
			return stripefacts.ErrSettlement
		}
	}
	if len(matches) == 0 || len(cycles) != 0 {
		return stripefacts.ErrSettlement
	}
	slices.SortFunc(matches, func(a, b matchedCheckout) int { return strings.Compare(a.session, b.session) })
	// Keep normalized provider movement facts only. Deduplication by
	// transaction ID was already checked for conflicting evidence.
	unique := map[string]stripefacts.Movement{}
	for _, m := range s.Movements {
		unique[m.ID] = m
	}
	data, err := json.Marshal(unique)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO stripe_reconciled_balances
      (account_id,livemode,currency,since,through,reference,source_digest,journal_digest,movements)
      VALUES($1,true,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
		s.Account, s.Currency, s.From, s.Through, s.Reference, proof.SourceDigest, proof.JournalDigest, string(data))
	if err != nil {
		return err
	}
	var verified bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM stripe_reconciled_balances WHERE source_digest=$1 AND journal_digest=$2)`,
		proof.SourceDigest, proof.JournalDigest).Scan(&verified)
	if err != nil {
		return err
	}
	if !verified {
		return stripefacts.ErrSettlement
	}
	for _, m := range matches {
		c := m.charge
		payload, err := json.Marshal(m.result)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO stripe_reconciled_checkouts
        (session_id,livemode,through,source_digest,payment_intent_id,transaction_id,charge_id,currency,gross_minor,fee_minor,subscription_id,settlement)
        VALUES($1,true,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,''),$11) ON CONFLICT DO NOTHING`,
			m.session, s.Through, proof.SourceDigest, c.Source, c.ID, c.Charge, c.Currency, c.Amount, *c.Fee, m.subscription, string(payload))
		if err != nil {
			return err
		}
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM stripe_reconciled_checkouts
          WHERE session_id=$1 AND livemode AND through=$2 AND source_digest=$3 AND settlement=$4::jsonb)`,
			m.session, s.Through, proof.SourceDigest, string(payload)).Scan(&verified)
		if err != nil {
			return err
		}
		if !verified {
			return stripefacts.ErrSettlement
		}
	}
	return nil
}
