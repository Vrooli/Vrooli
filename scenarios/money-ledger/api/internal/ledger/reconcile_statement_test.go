package ledger

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/packages/proto/contracts/moneyledger"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ledgerpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ledger"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// A dedicated local book. The independent source controls and subscription
// matching live in the seller. No launch, payment integration or customer
// record is required for this rehearsal.
func TestSettlementJournalReplay(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "private.sqlite")
	s, db := reopenStore(t, path)
	_, err := db.Exec("INSERT INTO adapters(id,name,kind,created_at) VALUES ('fixture-sales','Rehearsal',1,'2026-02-01T00:00:00Z')")
	require.NoError(t, err)
	book, err := s.CreateBook(ctx, "Private settlement exercise", "USD")
	require.NoError(t, err)
	account, err := s.CreateAccount(ctx, book.Id, "Rehearsal clearing", ledgerpb.AccountKind_REVENUE)
	require.NoError(t, err)
	from := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	scope := moneyledger.JournalScope{Actor: "fixture-sales", Adapter: "fixture-sales", Account: account.Id, Book: book.Id, Currency: "USD", From: from, Through: from.AddDate(0, 1, 0)}
	var expected []*sharedpb.MoneyEvent
	// Deliberately scrambled order, including a credit before its debit.
	for _, line := range []struct {
		day, hour, minute int
		id, kind, part    string
		amount            int64
	}{
		{10, 0, 0, "won", "return", "principal", 2000},
		{4, 0, 0, "second", "refund", "principal", -400},
		{1, 23, 58, "initial", "capture", "fee", -175},
		{15, 0, 0, "cycle", "renewal", "principal", 3000},
		{3, 0, 0, "first", "refund", "principal", -600},
		{2, 0, 0, "other", "capture", "principal", 2000},
		{5, 0, 0, "loss", "dispute", "principal", -2000},
		{5, 0, 0, "loss", "dispute", "fee", -150},
		{15, 0, 0, "cycle", "renewal", "fee", -120},
		{2, 0, 0, "other", "capture", "fee", -90},
		{1, 23, 58, "initial", "capture", "principal", 5000},
	} {
		expected = append(expected, &sharedpb.MoneyEvent{AdapterId: scope.Adapter, BookId: scope.Book, AccountId: scope.Account, Currency: scope.Currency,
			ExternalId: "stripe:live:acct_fixture:" + line.id + ":" + line.part, AmountMinor: line.amount,
			Basis: sharedpb.Basis_BASIS_DERIVED, Category: "stripe." + line.kind + "." + line.part,
			OccurredAt: timestamppb.New(time.Date(2026, 3, line.day, line.hour, line.minute, 0, 0, time.UTC))})
	}
	writes := 0
	var firstDigest string
	for pass := range 3 {
		if pass > 0 {
			require.NoError(t, db.Close())
			s, db = reopenStore(t, path)
			slices.Reverse(expected)
		}
		for i, e := range expected {
			p, dup, r, err := s.AcceptEvent(ctx, proto.Clone(e).(*sharedpb.MoneyEvent), scope.Actor)
			require.NoError(t, err)
			require.Equal(t, pass > 0, dup)
			if !dup {
				writes++
			}
			// Lose one acknowledgement before the first restart.
			if pass == 0 && i == 1 {
				continue
			}
			require.NoError(t, moneyledger.VerifyAcceptance(e, scope.Actor, &ingestpb.IngestEventResponse{Posting: p, Duplicate: dup, Receipt: r}))
		}
		rows, err := s.ListPostings(ctx, scope.Account, scope.Book, scope.From.Format(time.RFC3339), scope.Through.Add(-time.Second).Format(time.RFC3339), moneyledger.StatementLimit)
		require.NoError(t, err)
		digest, err := moneyledger.VerifyStatement(scope, expected, rows)
		require.NoError(t, err)
		if pass == 0 {
			firstDigest = digest
		}
		require.Equal(t, firstDigest, digest)
		var total int64
		for _, p := range rows {
			total += p.Event.AmountMinor
		}
		require.EqualValues(t, 8465, total)
		require.Equal(t, 11, writes)
		t.Logf("isolated journal pass %d, component postings %d, new writes %d, net minor %d", pass+1, len(rows), map[bool]int{true: 11}[pass == 0], total)
		if pass == 2 {
			_, err = moneyledger.VerifyStatement(scope, expected, rows[1:])
			require.ErrorIs(t, err, moneyledger.ErrUnreconciled)
			broken := slices.Clone(rows)
			broken[0] = rows[1]
			_, err = moneyledger.VerifyStatement(scope, expected, broken)
			require.ErrorIs(t, err, moneyledger.ErrUnreconciled)
			conflict := proto.Clone(expected[0]).(*sharedpb.MoneyEvent)
			conflict.AmountMinor++
			_, _, _, err = s.AcceptEvent(ctx, conflict, scope.Actor)
			require.ErrorIs(t, err, ErrExternalIDPayloadConflict)
			if dir := os.Getenv("MONEY_LEDGER_PRIVATE_REPLAY"); dir != "" {
				data, err := json.Marshal(struct {
					Scope    moneyledger.JournalScope
					Postings []*sharedpb.Posting
				}{scope, rows})
				require.NoError(t, err)
				f, err := os.OpenFile(filepath.Join(dir, "journal.json"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				require.NoError(t, err)
				_, err = f.Write(data)
				require.NoError(t, err)
				require.NoError(t, f.Close())
			}
		}
	}
}
