package ledger

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/database"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ledgerpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ledger"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestDirectReceiptCommitsOnceWithPostingAuditAndAdapter(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "seller.sqlite")
	a, db := reopenStore(t, path)
	_, err := db.Exec("INSERT INTO adapters(id,name,kind,created_at) VALUES ('treasury','Treasury',1,'2026-12-01T00:00:00Z')")
	require.NoError(t, err)
	book, err := a.CreateBook(ctx, "Sandbox", "USD")
	require.NoError(t, err)
	account, err := a.CreateAccount(ctx, book.Id, "Seller", ledgerpb.AccountKind_REVENUE)
	require.NoError(t, err)
	event := &sharedpb.MoneyEvent{ExternalId: "treasury-x402-inflow:fixture-transfer", AdapterId: "treasury", AccountId: account.Id, BookId: book.Id, AmountMinor: 100, Currency: "USD", Basis: sharedpb.Basis_BASIS_DERIVED, OccurredAt: timestamppb.Now(), Category: "test.service_order.treasury_x402"}
	_, err = db.Exec(`CREATE TRIGGER unavailable BEFORE INSERT ON ingest_receipts BEGIN SELECT RAISE(ABORT,'receipt storage unavailable'); END;`)
	require.NoError(t, err)
	_, _, receipt, err := a.AcceptEvent(ctx, proto.Clone(event).(*sharedpb.MoneyEvent), "treasury")
	require.ErrorContains(t, err, "receipt storage unavailable")
	require.Nil(t, receipt)
	check := func(want int) {
		t.Helper()
		for _, q := range []string{"SELECT COUNT(*) FROM postings", "SELECT COUNT(*) FROM ledger_audit WHERE entity_type='posting'", "SELECT COUNT(*) FROM ingest_receipts", "SELECT COUNT(*) FROM posting_ingest_receipts", "SELECT COUNT(*) FROM adapters WHERE last_success_at IS NOT NULL"} {
			var n int
			require.NoError(t, db.QueryRow(q).Scan(&n))
			require.Equal(t, want, n, q)
		}
	}
	check(0)
	_, err = db.Exec("DROP TRIGGER unavailable")
	require.NoError(t, err)
	b, db2 := reopenStore(t, path)
	type outcome struct {
		p         *sharedpb.Posting
		r         *ingestpb.Receipt
		duplicate bool
		err       error
	}
	const attempts = 8
	out := make(chan outcome, attempts)
	start := make(chan struct{})
	for i := range attempts {
		store := []*Store{a, b}[i%2]
		go func() {
			<-start
			p, dup, r, err := store.AcceptEvent(ctx, proto.Clone(event).(*sharedpb.MoneyEvent), "treasury")
			out <- outcome{p, r, dup, err}
		}()
	}
	close(start)
	var first outcome
	writes := 0
	for range attempts {
		got := <-out
		require.NoError(t, got.err)
		if first.p == nil {
			first = got
		}
		require.Equal(t, first.p.Id, got.p.Id)
		require.True(t, proto.Equal(first.r, got.r))
		require.EqualValues(t, 1, got.r.Written)
		require.Equal(t, "treasury", got.p.Actor)
		if !got.duplicate {
			writes++
		}
	}
	require.Equal(t, 1, writes)
	check(1)
	require.NoError(t, db.Close())
	require.NoError(t, db2.Close())
	fresh, reopened := reopenStore(t, path)
	db = reopened
	event.FetchedAt = timestamppb.New(time.Now().Add(time.Minute))
	p, duplicate, r, err := fresh.AcceptEvent(ctx, event, "treasury")
	require.NoError(t, err)
	require.True(t, duplicate)
	require.Equal(t, first.p.Id, p.Id)
	require.True(t, proto.Equal(first.r, r))
	_, _, _, err = fresh.AcceptEvent(ctx, event, "different-writer")
	require.ErrorIs(t, err, ErrExternalIDPayloadConflict)
	event.AmountMinor++
	_, _, _, err = fresh.AcceptEvent(ctx, event, "treasury")
	require.ErrorIs(t, err, ErrExternalIDPayloadConflict)
	check(1)
}

func TestDirectReceiptMigrationPreservesBatchReceipts(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	require.NoError(t, err)
	defer db.Close()
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE ingest_receipts (id TEXT PRIMARY KEY, adapter_id TEXT NOT NULL, from_at TEXT, to_at TEXT, read_count INTEGER NOT NULL DEFAULT 0, written_count INTEGER NOT NULL DEFAULT 0, skipped_duplicates INTEGER NOT NULL DEFAULT 0, status TEXT NOT NULL, error TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL);
 INSERT INTO ingest_receipts(id,adapter_id,status,created_at) VALUES('history','manual','succeeded','2026-09-01T00:00:00Z')`)
	require.NoError(t, err)
	for range 2 {
		require.NoError(t, database.EnsureSchemas(t.Context(), db, database.SchemaProviderFunc((&Store{}).Schema)))
	}
	var history int
	require.NoError(t, db.QueryRow("SELECT COUNT(*) FROM ingest_receipts i LEFT JOIN posting_ingest_receipts link ON link.receipt_id=i.id WHERE i.id='history' AND link.posting_id IS NULL").Scan(&history))
	require.Equal(t, 1, history)
}
