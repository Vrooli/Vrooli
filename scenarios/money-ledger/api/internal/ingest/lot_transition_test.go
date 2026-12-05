package ingest

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ledgerpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ledger"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
	"money-ledger/internal/ledger"
)

func TestCreditLotTransitionPersistsAndRejectsDuplicateTransitionIdentity(t *testing.T) {
	store, ctx := newIngestStore(t)
	book, err := store.journal.CreateBook(ctx, "Customer funds", "USD")
	require.NoError(t, err)
	account, err := store.journal.CreateAccount(ctx, book.Id, "Reversal expense", ledgerpb.AccountKind_EXPENSE)
	require.NoError(t, err)
	_, err = store.RegisterAdapter(ctx, &ingestpb.Adapter{Id: "lpbs-funding", Name: "LPBS funding", Kind: ingestpb.AdapterKind_ADAPTER_KIND_COMMERCE, Enabled: true})
	require.NoError(t, err)

	occurred := timestamppb.New(time.Date(2026, 12, 3, 9, 0, 0, 0, time.UTC))
	event := &sharedpb.MoneyEvent{
		ExternalId: "lpbs-funding:lot-a:transition-a", AdapterId: "lpbs-funding", AccountId: account.Id, BookId: book.Id,
		AmountMinor: -1200, Currency: "USD", OccurredAt: occurred, FetchedAt: occurred, Basis: sharedpb.Basis_BASIS_DERIVED,
		Category: "funding.credit_topup.dispute",
		CreditLotTransition: &sharedpb.CreditLotTransition{
			CreditLotId: "lot-a", CreditLotOwner: "landing-page-business-suite", Rail: sharedpb.CreditLotRail_CREDIT_LOT_RAIL_STRIPE,
			Recourse: sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_CHARGEBACK, Kind: sharedpb.CreditLotTransition_KIND_DISPUTE,
			OriginPaymentId: "pi-test-1", SourceEventId: "evt-test-1", SourceEventType: "charge.dispute.closed",
			TransitionId: "lot-a:event-a:dispute", Livemode: false,
		},
	}
	first, duplicate, _, err := store.IngestEvent(ctx, event, "landing-page-business-suite")
	require.NoError(t, err)
	require.False(t, duplicate)
	require.True(t, proto.Equal(event.CreditLotTransition, first.Event.CreditLotTransition))

	replay, duplicate, _, err := store.IngestEvent(ctx, event, "landing-page-business-suite")
	require.NoError(t, err)
	require.True(t, duplicate)
	require.Equal(t, first.Id, replay.Id)
	readback, err := store.journal.GetPosting(ctx, first.Id)
	require.NoError(t, err)
	require.True(t, proto.Equal(event.CreditLotTransition, readback.Event.CreditLotTransition))
	listed, err := store.journal.ListPostings(ctx, account.Id, book.Id, "", "", 20)
	require.NoError(t, err)
	require.Len(t, listed, 1)
	require.True(t, proto.Equal(event.CreditLotTransition, listed[0].Event.CreditLotTransition))

	second := *event
	second.Id = ""
	second.ExternalId = "lpbs-funding:lot-a:transition-b"
	second.CreditLotTransition = &sharedpb.CreditLotTransition{}
	*second.CreditLotTransition = *event.CreditLotTransition
	second.CreditLotTransition.SourceEventId = "evt-test-2"
	second.CreditLotTransition.TransitionId = event.CreditLotTransition.TransitionId
	_, duplicate, _, err = store.IngestEvent(ctx, &second, "landing-page-business-suite")
	require.ErrorIs(t, err, ledger.ErrCreditLotTransitionReplay)
	require.False(t, duplicate)
	var count int
	require.NoError(t, store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM postings`).Scan(&count))
	require.Equal(t, 1, count)
}

func TestCreditLotTransitionRejectsRailAndRecourseMismatch(t *testing.T) {
	store, ctx := newIngestStore(t)
	book, err := store.journal.CreateBook(ctx, "Customer funds", "USD")
	require.NoError(t, err)
	account, err := store.journal.CreateAccount(ctx, book.Id, "Reversal expense", ledgerpb.AccountKind_EXPENSE)
	require.NoError(t, err)
	_, err = store.RegisterAdapter(ctx, &ingestpb.Adapter{Id: "lpbs-funding", Name: "LPBS funding", Kind: ingestpb.AdapterKind_ADAPTER_KIND_COMMERCE, Enabled: true})
	require.NoError(t, err)
	at := timestamppb.Now()
	event := &sharedpb.MoneyEvent{
		ExternalId: "bad-transition", AdapterId: "lpbs-funding", AccountId: account.Id, BookId: book.Id,
		AmountMinor: -1, Currency: "USD", OccurredAt: at, FetchedAt: at, Basis: sharedpb.Basis_BASIS_DERIVED,
		CreditLotTransition: &sharedpb.CreditLotTransition{
			CreditLotId: "lot-a", CreditLotOwner: "landing-page-business-suite", Rail: sharedpb.CreditLotRail_CREDIT_LOT_RAIL_CRYPTO,
			Recourse: sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_CHARGEBACK, Kind: sharedpb.CreditLotTransition_KIND_REFUND,
			OriginPaymentId: "tx-test-1", SourceEventId: "receipt-test-1", SourceEventType: "crypto.receipt.accepted", TransitionId: "transition-test-1",
		},
	}
	_, _, _, err = store.IngestEvent(ctx, event, "landing-page-business-suite")
	require.ErrorContains(t, err, "crypto lots must declare no chargeback recourse")
	var count int
	require.NoError(t, store.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM postings`).Scan(&count))
	require.Zero(t, count)
}
