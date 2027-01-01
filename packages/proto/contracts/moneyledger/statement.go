package moneyledger

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/proto"
)

// JournalScope is a single dedicated collection account. An independent
// source supplies the expected components, including their effective dates.
// Never compare by amount alone: an unexpected debit could offset a missing one.
type JournalScope struct {
	Actor, Adapter, Book, Account, Currency string
	From, Through                           time.Time
}

// ListPostings is bounded at 500. A full response cannot establish that the
// matching set ends there. Split the observation at a UTC boundary instead.
const StatementLimit = 500

var ErrUnreconciled = errors.New("incomplete or conflicting journal evidence")

func (s JournalScope) contains(e *sharedpb.MoneyEvent) bool {
	return e != nil && e.ExternalId != "" && e.AmountMinor != 0 && e.AdapterId == s.Adapter && e.BookId == s.Book &&
		e.AccountId == s.Account && strings.EqualFold(e.Currency, s.Currency) && e.OccurredAt.IsValid() &&
		!e.OccurredAt.AsTime().Before(s.From) && e.OccurredAt.AsTime().Before(s.Through)
}

// VerifyStatement verifies a complete journal read against a set of exact
// expected components. Its digest identifies the underlying private posting
// evidence, independent of traversal order.
func VerifyStatement(scope JournalScope, expected []*sharedpb.MoneyEvent, actual []*sharedpb.Posting) (string, error) {
	if scope.Actor == "" || scope.Adapter == "" || scope.Book == "" || scope.Account == "" || scope.Currency == "" ||
		scope.From.IsZero() || !scope.From.Before(scope.Through) || len(expected) == 0 || len(actual) != len(expected) || len(actual) >= StatementLimit {
		return "", ErrUnreconciled
	}
	bySource := make(map[string]*sharedpb.MoneyEvent, len(expected))
	for _, e := range expected {
		if !scope.contains(e) || bySource[e.ExternalId] != nil {
			return "", ErrUnreconciled
		}
		bySource[e.ExternalId] = e
	}
	ids := map[string]bool{}
	fingerprints := make([]string, 0, len(actual))
	for _, p := range actual {
		if p == nil || p.Id == "" || ids[p.Id] || p.GetEvent().GetId() != p.Id || p.Actor != scope.Actor ||
			p.ReversalOf != "" || p.CryptoReceiptId != "" || !scope.contains(p.Event) ||
			!SameEvent(bySource[p.Event.ExternalId], p.Event) {
			return "", ErrUnreconciled
		}
		delete(bySource, p.Event.ExternalId)
		ids[p.Id] = true
		data, err := proto.MarshalOptions{Deterministic: true}.Marshal(p)
		if err != nil {
			return "", err
		}
		h := sha256.Sum256(data)
		fingerprints = append(fingerprints, hex.EncodeToString(h[:]))
	}
	slices.Sort(fingerprints)
	h := sha256.Sum256([]byte(strings.Join(fingerprints, "")))
	return hex.EncodeToString(h[:]), nil
}
