package ledger

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	ledgerpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ledger"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestCreditLotTransitionReplayAndReadbackSurviveDatabaseRestart(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "lot-transition.sqlite")
	store, db := reopenStore(t, path)
	book, err := store.CreateBook(ctx, "CF9 transition restart", "USD")
	require.NoError(t, err)
	account, err := store.CreateAccount(ctx, book.Id, "Chargeback expense", ledgerpb.AccountKind_EXPENSE)
	require.NoError(t, err)
	at := timestamppb.New(time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC))
	event := &sharedpb.MoneyEvent{
		ExternalId: "lpbs-funding:lot-restart:1", AdapterId: "lpbs-funding", AccountId: account.Id, BookId: book.Id,
		AmountMinor: -1200, Currency: "USD", OccurredAt: at, FetchedAt: at, Basis: sharedpb.Basis_BASIS_DERIVED,
		Category: "funding.credit_topup.dispute",
		CreditLotTransition: &sharedpb.CreditLotTransition{
			CreditLotId: "lot-restart", CreditLotOwner: "landing-page-business-suite", Rail: sharedpb.CreditLotRail_CREDIT_LOT_RAIL_STRIPE,
			Recourse: sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_CHARGEBACK, Kind: sharedpb.CreditLotTransition_KIND_DISPUTE,
			OriginPaymentId: "pi-restart", SourceEventId: "evt-restart", SourceEventType: "charge.dispute.created",
			TransitionId: "lpbs-funding:lot-restart:1", Livemode: false,
		},
	}
	accepted, duplicate, err := store.Ingest(ctx, proto.Clone(event).(*sharedpb.MoneyEvent), "landing-page-business-suite")
	require.NoError(t, err)
	require.False(t, duplicate)
	require.NoError(t, db.Close())

	fresh, _ := reopenStore(t, path)
	replayed, duplicate, err := fresh.Ingest(ctx, proto.Clone(event).(*sharedpb.MoneyEvent), "landing-page-business-suite")
	require.NoError(t, err)
	require.True(t, duplicate)
	require.Equal(t, accepted.Id, replayed.Id)
	require.True(t, proto.Equal(event.CreditLotTransition, replayed.Event.CreditLotTransition))
	readback, err := fresh.GetPosting(ctx, accepted.Id)
	require.NoError(t, err)
	require.True(t, proto.Equal(event.CreditLotTransition, readback.Event.CreditLotTransition))
	listed, err := fresh.ListPostings(ctx, account.Id, book.Id, "", "", 10)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.True(t, proto.Equal(event.CreditLotTransition, listed[0].Event.CreditLotTransition))
	var transitions int
	require.NoError(t, fresh.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM credit_lot_transitions WHERE transition_id=?`, event.CreditLotTransition.TransitionId).Scan(&transitions))
	require.Equal(t, 1, transitions)

	conflicting := proto.Clone(event).(*sharedpb.MoneyEvent)
	conflicting.ExternalId = "different-posting-same-transition"
	conflicting.AmountMinor++
	_, _, err = fresh.Ingest(ctx, conflicting, "landing-page-business-suite")
	require.ErrorIs(t, err, ErrCreditLotTransitionReplay)
	listed, err = fresh.ListPostings(ctx, account.Id, book.Id, "", "", 10)
	require.NoError(t, err)
	require.Len(t, listed, 1, "a conflicting transition retry must roll back its candidate posting")
}
