package moneyledger

import (
	"testing"

	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestDirectAcceptance(t *testing.T) {
	const actor = "treasury"
	event := &sharedpb.MoneyEvent{Id: "source-id", ExternalId: "transfer:1", AdapterId: actor, BookId: "seller", AccountId: "revenue", AmountMinor: 100, Currency: "usd", OccurredAt: timestamppb.Now(), FetchedAt: timestamppb.Now(), Basis: sharedpb.Basis_BASIS_DERIVED, Description: "fixture", Category: "test.service_order.treasury_x402"}
	accepted := proto.Clone(event).(*sharedpb.MoneyEvent)
	accepted.Id, accepted.Currency = "posting-id", "USD"
	accepted.FetchedAt.Seconds++
	response := &ingestpb.IngestEventResponse{
		Posting: &sharedpb.Posting{Id: accepted.Id, Actor: actor, Event: accepted},
		Receipt: &ingestpb.Receipt{Id: "receipt-id", AdapterId: actor, Read: 1, Written: 1, Status: "succeeded", CreatedAt: timestamppb.Now()},
	}
	for _, duplicate := range []bool{false, true} {
		response.Duplicate = duplicate
		if err := VerifyAcceptance(event, actor, response); err != nil {
			t.Fatal(err)
		}
	}
	response.Receipt.Written, response.Receipt.SkippedDuplicates = 0, 1
	if err := VerifyAcceptance(event, actor, response); err != nil {
		t.Fatal(err)
	}
	response.Duplicate = false
	if VerifyAcceptance(event, actor, response) == nil {
		t.Fatal("a fresh acceptance claimed a skipped duplicate")
	}
	response.Receipt.Written, response.Receipt.SkippedDuplicates = 1, 0
	if VerifyAcceptance(event, actor, nil) == nil {
		t.Fatal("missing response accepted")
	}
	for name, change := range map[string]func(*ingestpb.IngestEventResponse){
		"missing posting": func(r *ingestpb.IngestEventResponse) { r.Posting = nil },
		"missing event":   func(r *ingestpb.IngestEventResponse) { r.Posting.Event = nil },
		"missing receipt": func(r *ingestpb.IngestEventResponse) { r.Receipt = nil },
		"writer":          func(r *ingestpb.IngestEventResponse) { r.Posting.Actor = "operator" },
		"reversal":        func(r *ingestpb.IngestEventResponse) { r.Posting.ReversalOf = "prior" },
		"source identity": func(r *ingestpb.IngestEventResponse) { r.Posting.Event.ExternalId = "other" },
		"charge":          func(r *ingestpb.IngestEventResponse) { r.Posting.Event.AmountMinor++ },
		"description":     func(r *ingestpb.IngestEventResponse) { r.Posting.Event.Description = "altered" },
		"time":            func(r *ingestpb.IngestEventResponse) { r.Posting.Event.OccurredAt.Seconds++ },
		"lot": func(r *ingestpb.IngestEventResponse) {
			r.Posting.Event.CreditLotTransition = &sharedpb.CreditLotTransition{}
		},
		"wrong receipt":    func(r *ingestpb.IngestEventResponse) { r.Receipt.AdapterId = "other" },
		"missing time":     func(r *ingestpb.IngestEventResponse) { r.Receipt.CreatedAt = nil },
		"failed":           func(r *ingestpb.IngestEventResponse) { r.Receipt.Error = "rejected" },
		"batch":            func(r *ingestpb.IngestEventResponse) { r.Receipt.From = timestamppb.Now() },
		"impossible count": func(r *ingestpb.IngestEventResponse) { r.Receipt.Written = 2; r.Receipt.SkippedDuplicates = -1 },
	} {
		t.Run(name, func(t *testing.T) {
			changed := proto.Clone(response).(*ingestpb.IngestEventResponse)
			change(changed)
			if VerifyAcceptance(event, actor, changed) == nil {
				t.Fatal("altered acceptance was trusted")
			}
		})
	}
}
