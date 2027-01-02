package ledger

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/packages/proto/contracts/moneyledger"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Ingest journals one row of an import. The importer owns its batch receipt.
func (s *Store) Ingest(ctx context.Context, e *sharedpb.MoneyEvent, actor string) (*sharedpb.Posting, bool, error) {
	return s.ingest(ctx, e, actor, nil)
}

// AcceptEvent commits an individual posting, audit, adapter success and
// acceptance receipt together. Retrying the same event returns the accepted
// receipt even after a restart. Duplicate describes the current request.
func (s *Store) AcceptEvent(ctx context.Context, e *sharedpb.MoneyEvent, actor string) (*sharedpb.Posting, bool, *ingestpb.Receipt, error) {
	receipt := &ingestpb.Receipt{}
	p, duplicate, err := s.ingest(ctx, e, actor, receipt)
	if err != nil {
		return nil, false, nil, err
	}
	return p, duplicate, receipt, nil
}

func (s *Store) ingest(ctx context.Context, e *sharedpb.MoneyEvent, actor string, receipt *ingestpb.Receipt) (*sharedpb.Posting, bool, error) {
	if err := requireActor(actor); err != nil {
		return nil, false, err
	}
	if e == nil {
		return nil, false, errors.New("money event is required")
	}
	if e.AdapterId == TreasuryAdapterID {
		return nil, false, errors.New("Treasury token events require authenticated receipt acceptance")
	}
	if e.Basis == sharedpb.Basis_BASIS_UNSPECIFIED || e.Basis == sharedpb.Basis_BASIS_PROJECTED {
		return nil, false, errors.New("basis must be authoritative, derived, or operator-asserted")
	}
	if e.FetchedAt == nil {
		e.FetchedAt = timestamppb.New(s.now())
	}
	if e.OccurredAt == nil {
		return nil, false, errors.New("occurred_at is required")
	}
	if !e.OccurredAt.IsValid() || !e.FetchedAt.IsValid() {
		return nil, false, errors.New("invalid money event timestamp")
	}
	if strings.TrimSpace(e.ExternalId) == "" || strings.TrimSpace(e.AdapterId) == "" || strings.TrimSpace(e.AccountId) == "" || strings.TrimSpace(e.BookId) == "" {
		return nil, false, errors.New("external_id, adapter_id, account_id, and book_id are required")
	}
	if len(e.Currency) != 3 {
		return nil, false, errors.New("currency must be three letters")
	}
	var accountBook, accountCurrency string
	if err := s.db.QueryRowContext(ctx, `SELECT book_id,(SELECT currency FROM books WHERE id=accounts.book_id) FROM accounts WHERE id=?`, e.AccountId).Scan(&accountBook, &accountCurrency); err != nil {
		return nil, false, fmt.Errorf("account %q not found: %w", e.AccountId, err)
	}
	if accountBook != e.BookId {
		return nil, false, errors.New("account belongs to a different book")
	}
	if !strings.EqualFold(e.Currency, accountCurrency) {
		return nil, false, fmt.Errorf("event currency %q does not match book currency %q", e.Currency, accountCurrency)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	e.Id = uuid.NewString()
	created := s.now().UTC().Format(time.RFC3339Nano)
	inserted, err := s.appendMoneyEvent(ctx, tx, e, actor, "", created)
	if err != nil {
		return nil, false, err
	}
	if !inserted {
		if err := tx.QueryRowContext(ctx, `SELECT id FROM postings WHERE adapter_id=? AND external_id=?`, e.AdapterId, e.ExternalId).Scan(&e.Id); err != nil {
			return nil, false, err
		}
	}
	accepted, err := readPosting(ctx, tx, e.Id)
	if err != nil {
		return nil, false, err
	}
	if !moneyledger.SameEvent(accepted.Event, e) || receipt != nil && accepted.Actor != actor {
		return nil, false, ErrExternalIDPayloadConflict
	}
	if receipt != nil {
		if err := acceptSingleReceipt(ctx, tx, accepted, inserted, created, receipt); err != nil {
			return nil, false, err
		}
		response := &ingestpb.IngestEventResponse{Posting: accepted, Receipt: receipt, Duplicate: !inserted}
		if err := moneyledger.VerifyAcceptance(e, actor, response); err != nil {
			return nil, false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return accepted, !inserted, nil
}

func acceptSingleReceipt(ctx context.Context, tx *sql.Tx, p *sharedpb.Posting, inserted bool, created string, receipt *ingestpb.Receipt) error {
	// appendMoneyEvent already holds the database writer lock. Reuse the
	// original evidence before recording a first individual acknowledgment.
	if !inserted {
		var stamp string
		err := tx.QueryRowContext(ctx, `SELECT r.id,r.adapter_id,r.read_count,r.written_count,r.skipped_duplicates,r.status,r.error,r.created_at
 FROM posting_ingest_receipts link JOIN ingest_receipts r ON r.id=link.receipt_id WHERE link.posting_id=? AND r.from_at IS NULL AND r.to_at IS NULL`, p.Id).Scan(&receipt.Id, &receipt.AdapterId, &receipt.Read, &receipt.Written, &receipt.SkippedDuplicates, &receipt.Status, &receipt.Error, &stamp)
		if err == nil {
			at, err := time.Parse(time.RFC3339Nano, stamp)
			if err != nil {
				return err
			}
			receipt.CreatedAt = timestamppb.New(at)
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
	}
	// A historical or batch posting has no direct receipt. Its first
	// individual acknowledgment records an already-seen event.
	at, err := time.Parse(time.RFC3339Nano, created)
	if err != nil {
		return err
	}
	receipt.Id = uuid.NewString()
	receipt.AdapterId = p.Event.AdapterId
	receipt.Read = 1
	receipt.Status = "succeeded"
	receipt.CreatedAt = timestamppb.New(at)
	if inserted {
		receipt.Written = 1
	} else {
		receipt.SkippedDuplicates = 1
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO ingest_receipts(id,adapter_id,read_count,written_count,skipped_duplicates,status,created_at)
 VALUES(?,?,1,?,?,'succeeded',?)`, receipt.Id, receipt.AdapterId, receipt.Written, receipt.SkippedDuplicates, created); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO posting_ingest_receipts(posting_id,receipt_id) VALUES(?,?)`, p.Id, receipt.Id); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `UPDATE adapters SET last_success_at=?,availability_reason='' WHERE id=?`, created, receipt.AdapterId)
	return err
}
