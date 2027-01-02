// Package moneyledger verifies the wire contract shared by direct journal
// writers and the Money Ledger service.
package moneyledger

import (
	"errors"
	"strings"

	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
)

// SameEvent compares all source and accounting facts used for replay. The
// ledger assigns the posting ID and observes FetchedAt independently.
func SameEvent(a, b *sharedpb.MoneyEvent) bool {
	return a != nil && b != nil && a.OccurredAt.IsValid() && b.OccurredAt.IsValid() &&
		a.ExternalId == b.ExternalId && a.AdapterId == b.AdapterId &&
		a.AccountId == b.AccountId && a.BookId == b.BookId &&
		a.AmountMinor == b.AmountMinor && strings.EqualFold(a.Currency, b.Currency) &&
		proto.Equal(a.OccurredAt, b.OccurredAt) && a.Basis == b.Basis &&
		a.Description == b.Description && a.Category == b.Category &&
		proto.Equal(a.CreditLotTransition, b.CreditLotTransition)
}

// VerifyAcceptance binds the immutable posting and its original individual
// receipt to this event and writer. Duplicate describes this call. Its
// receipt can still record the first successful write.
func VerifyAcceptance(event *sharedpb.MoneyEvent, actor string, response *ingestpb.IngestEventResponse) error {
	p, r := response.GetPosting(), response.GetReceipt()
	if p == nil || strings.TrimSpace(p.Id) == "" || p.GetEvent().GetId() != p.Id ||
		p.ReversalOf != "" || p.CryptoReceiptId != "" || actor == "" || p.Actor != actor {
		return errors.New("money-ledger returned a mismatched posting or writer")
	}
	if !SameEvent(event, p.Event) {
		return errors.New("money-ledger returned a mismatched amount, destination or source event")
	}
	if r == nil || strings.TrimSpace(r.Id) == "" || r.AdapterId != event.AdapterId ||
		!r.CreatedAt.IsValid() || r.From != nil || r.To != nil || r.Status != "succeeded" || r.Error != "" || r.Read != 1 {
		return errors.New("money-ledger returned an incomplete or mismatched acceptance receipt")
	}
	// The first direct acknowledgment of a historical or batch posting
	// records a skipped duplicate instead of claiming another write.
	if r.Written == 1 && r.SkippedDuplicates == 0 || response.Duplicate && r.Written == 0 && r.SkippedDuplicates == 1 {
		return nil
	}
	return errors.New("money-ledger returned inconsistent acceptance counts")
}
