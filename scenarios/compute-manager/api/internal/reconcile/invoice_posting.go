package reconcile

import (
	"context"
	"fmt"
)

// ConfirmAndPost consumes a verified decision. A lost ledger reply is retried
// with the stable source identity and the originally approved destination.
func (r InvoiceReconciler) ConfirmAndPost(ctx context.Context, id string) (string, error) {
	return r.post(ctx, id, false)
}

// ConfirmCorrectionAndPost reverses one approved original before posting the
// reviewed replacement. Each journal operation is independently retryable.
func (r InvoiceReconciler) ConfirmCorrectionAndPost(ctx context.Context, id string) (string, error) {
	return r.post(ctx, id, true)
}

func (r InvoiceReconciler) post(ctx context.Context, id string, correction bool) (string, error) {
	if r.DB == nil || r.Ledger == nil {
		return "", fmt.Errorf("invoice ledger integration is unavailable")
	}
	row, err := readInvoice(ctx, r.DB, id)
	if err != nil {
		return "", err
	}
	if !row.Approved || (row.Original != nil) != correction {
		return "", ErrInvoiceConfirmation
	}
	if row.State == "posted" && row.PostingID != "" {
		return row.PostingID, nil
	}
	if row.Destination != r.Destination {
		return "", ErrInvoiceIdentityReuse
	}
	if correction {
		if err := r.reverse(ctx, &row); err != nil {
			return "", err
		}
	} else {
		switch row.State {
		case "confirmed":
			res, err := r.DB.ExecContext(ctx, `UPDATE invoice_reconciliation_receipts SET state='posting',updated_at=? WHERE external_id=? AND state='confirmed' AND confirmation_digest=? AND invoice_digest=?`, r.now(), id, row.Digest, row.Digest)
			if err != nil {
				return "", err
			}
			if n, err := res.RowsAffected(); err != nil || n != 1 {
				return "", ErrInvoiceConfirmation
			}
			row.State = "posting"
		case "posting":
		default:
			return "", ErrInvoiceConfirmation
		}
	}
	posting, err := r.Ledger.PostInvoice(ctx, row.InvoicePosting)
	if err != nil {
		return "", err
	}
	if posting == "" {
		return "", fmt.Errorf("ledger returned an empty posting identity")
	}
	return r.finishPosting(ctx, row, posting)
}

func (r InvoiceReconciler) reverse(ctx context.Context, row *invoiceRecord) error {
	if row.State != "correction_confirmed" && row.State != "reversal_posted" {
		return ErrInvoiceConfirmation
	}
	prior, err := readInvoice(ctx, r.DB, row.Original.ExternalID)
	if err != nil {
		return err
	}
	if !prior.Approved || prior.State != "posted" || *prior.original() != *row.Original {
		return ErrInvoiceConfirmation
	}
	if row.State == "reversal_posted" {
		if row.ReversalID == "" {
			return ErrInvoiceIdentityReuse
		}
		return nil
	}
	if row.ReversalID != "" {
		return ErrInvoiceIdentityReuse
	}
	reversal, err := r.Ledger.ReverseInvoice(ctx, InvoiceReversal{
		PostingID: prior.PostingID, Original: prior.InvoicePosting,
		Reason: "Compute Manager provider invoice correction: " + row.ExternalID,
	})
	if err != nil {
		return err
	}
	if reversal == "" || reversal == prior.PostingID {
		return fmt.Errorf("ledger returned an invalid reversal identity")
	}
	res, err := r.DB.ExecContext(ctx, `UPDATE invoice_reconciliation_receipts SET state='reversal_posted',reversal_posting_id=?,updated_at=?
        WHERE external_id=? AND state='correction_confirmed' AND reversal_posting_id='' AND invoice_digest=? AND confirmation_digest=?`,
		reversal, r.now(), row.ExternalID, row.Digest, row.Digest)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return ErrInvoiceConfirmation
	}
	row.State = "reversal_posted"
	row.ReversalID = reversal
	return nil
}

// Re-read after the network boundary before committing the receipt. Either
// both sides of a correction advance together, or the same invoice can retry.
func (r InvoiceReconciler) finishPosting(ctx context.Context, row invoiceRecord, posting string) (string, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	current, err := readInvoice(ctx, tx, row.ExternalID)
	if err != nil {
		return "", err
	}
	if !current.Approved || current.Digest != row.Digest || current.ReversalID != row.ReversalID {
		return "", ErrInvoiceIdentityReuse
	}
	if current.State == "posted" && current.PostingID == posting {
		return posting, nil
	}
	if current.State != row.State || current.PostingID != "" {
		return "", ErrInvoiceConfirmation
	}
	now := r.now()
	res, err := tx.ExecContext(ctx, `UPDATE invoice_reconciliation_receipts SET state='posted',ledger_posting_id=?,updated_at=?
        WHERE external_id=? AND state=? AND ledger_posting_id=''`, posting, now, row.ExternalID, row.State)
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return "", ErrInvoiceConfirmation
	}
	if prior := row.Original; prior != nil {
		if posting == prior.PostingID || posting == row.ReversalID {
			return "", ErrInvoiceIdentityReuse
		}
		res, err := tx.ExecContext(ctx, `UPDATE invoice_reconciliation_receipts SET state='reversed',updated_at=?
            WHERE external_id=? AND state='posted' AND ledger_posting_id=? AND invoice_digest=?`, now, prior.ExternalID, prior.PostingID, prior.Digest)
		if err != nil {
			return "", err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return "", ErrInvoiceConfirmation
		}
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return posting, nil
}
