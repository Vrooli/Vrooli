package stripefacts

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/moneyledger"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Movement is normalized balance evidence, never a charge's cumulative
// amount_refunded. Source is a payment intent, cycle invoice, individual
// successful refund, or dispute. A dispute return reuses its dispute ID.
// Amount and Net are signed. An absent fee differs from a verified zero.
type Movement struct {
	ID, Account, Mode, Currency  string
	Charge, Kind, Source, Status string
	Effective                    time.Time
	Amount, Net                  int64
	Fee                          *int64
	Available                    bool
}

// Control is the independent processor statement for a UTC effective date,
// restricted to sales and adjustments. Payouts, FX and transfers require
// separate reconciliation. A grouped list of webhook notifications is
// insufficient to supply this evidence.
type Control struct {
	Count                int
	Principal, Fees, Net int64
}

type Statement struct {
	Reference, Account, Mode, Currency string
	From, Through                      time.Time
	Movements                          []Movement
	Daily                              map[string]Control
	// Retained pass-through tax per initial charge. Missing is unknown.
	Taxes          map[string]int64
	PendingRefunds map[string]int64
}

type Charge struct {
	Movement
	Refunded, Disputes, Losses, Fees, ProcessorNet int64
}

type Matched struct {
	SourceDigest, JournalDigest string
	Charges                     map[string]Charge
}

var ErrSettlement = errors.New("incomplete or conflicting provider settlement")
var identifier = regexp.MustCompile("^[a-zA-Z0-9_-]{1,192}$")
var settlementCurrency = regexp.MustCompile("^[a-z]{3}$")

// The current comparison accepts one currency per statement, one charge per
// capture and one movement per confirmed refund. Withhold ambiguous splits.
func (s Statement) normalize(scope moneyledger.JournalScope) ([]Movement, error) {
	if s.Account == "" || !identifier.MatchString(s.Account) || !identifier.MatchString(s.Reference) ||
		(s.Mode != "live" && s.Mode != "test") || !settlementCurrency.MatchString(s.Currency) ||
		!strings.EqualFold(s.Currency, scope.Currency) || s.From.IsZero() || !s.From.Equal(scope.From) ||
		!s.Through.Equal(scope.Through) || !s.From.Before(s.Through) || len(s.Movements) == 0 ||
		len(s.Movements) > 5000 || s.Daily == nil || s.PendingRefunds == nil {
		return nil, ErrSettlement
	}
	actual := map[string]Control{}
	ids := map[string]Movement{}
	objects := map[[2]string]bool{}
	movements := []Movement{}
	for _, m := range s.Movements {
		if m.Account != s.Account || m.Mode != s.Mode || m.Currency != s.Currency ||
			!identifier.MatchString(m.ID) || !identifier.MatchString(m.Source) || !identifier.MatchString(m.Charge) ||
			m.Effective.Before(s.From) || !m.Effective.Before(s.Through) || m.Amount == 0 ||
			m.Amount < -1e12 || m.Amount > 1e12 || m.Fee == nil || *m.Fee < -1e12 || *m.Fee > 1e12 || m.Net != m.Amount-*m.Fee {
			return nil, ErrSettlement
		}
		if prev, seen := ids[m.ID]; seen {
			sameFee := *prev.Fee == *m.Fee
			prev.Fee = m.Fee
			if !sameFee || prev != m {
				return nil, ErrSettlement
			}
			continue
		}
		object := [2]string{m.Kind, m.Source}
		if objects[object] {
			return nil, ErrSettlement
		}
		ids[m.ID] = m
		objects[object] = true
		movements = append(movements, m)
		day := m.Effective.UTC().Format(time.DateOnly)
		c := actual[day]
		c.Count++
		c.Principal += m.Amount
		c.Fees += *m.Fee
		c.Net += m.Net
		actual[day] = c
	}
	if len(actual) != len(s.Daily) {
		return nil, ErrSettlement
	}
	for day, c := range actual {
		if s.Daily[day] != c {
			return nil, ErrSettlement
		}
	}
	slices.SortFunc(movements, func(a, b Movement) int { return strings.Compare(a.ID, b.ID) })
	return movements, nil
}

// Components describes the expected journal facts. It never sends or writes
// money events. Separate IDs prevent a lost response from doubling a fee.
func (s Statement) Components(scope moneyledger.JournalScope) ([]*sharedpb.MoneyEvent, error) {
	movements, err := s.normalize(scope)
	if err != nil {
		return nil, err
	}
	if _, err = groupCharges(movements, s); err != nil {
		return nil, err
	}
	return components(scope, movements), nil
}

func components(scope moneyledger.JournalScope, movements []Movement) []*sharedpb.MoneyEvent {
	events := []*sharedpb.MoneyEvent{}
	for _, m := range movements {
		add := func(component string, amount int64) {
			if amount == 0 {
				return
			}
			events = append(events, &sharedpb.MoneyEvent{
				ExternalId: strings.Join([]string{"stripe", m.Mode, m.Account, m.ID, component}, ":"),
				AdapterId:  scope.Adapter, AccountId: scope.Account, BookId: scope.Book, AmountMinor: amount,
				Currency: strings.ToUpper(m.Currency), Basis: sharedpb.Basis_BASIS_DERIVED,
				OccurredAt: timestamppb.New(m.Effective), Category: "stripe." + m.Kind + "." + component,
			})
		}
		add("principal", m.Amount)
		add("fee", -*m.Fee)
	}
	return events
}

func groupCharges(movements []Movement, s Statement) (map[string]Charge, error) {
	captures := map[string]Charge{}
	withdrawals := map[string]Movement{}
	returned := map[string]bool{}
	for _, m := range movements {
		switch m.Kind {
		case "capture", "renewal":
			if m.Amount <= 0 || *m.Fee < 0 || *m.Fee > m.Amount || m.Status != "succeeded" || captures[m.Charge].ID != "" {
				return nil, ErrSettlement
			}
			captures[m.Charge] = Charge{Movement: m}
		case "refund":
			if m.Amount >= 0 || m.Status != "succeeded" {
				return nil, ErrSettlement
			}
		case "dispute":
			if m.Amount >= 0 || (m.Status != "open" && m.Status != "lost" && m.Status != "won") {
				return nil, ErrSettlement
			}
			withdrawals[m.Source] = m
		case "return":
			if m.Amount <= 0 || m.Status != "won" {
				return nil, ErrSettlement
			}
			returned[m.Source] = true
		default:
			return nil, ErrSettlement
		}
	}
	for _, m := range movements {
		c, ok := captures[m.Charge]
		if !ok || m.Effective.Before(c.Effective) {
			return nil, ErrSettlement
		}
		switch m.Kind {
		case "refund":
			c.Refunded -= m.Amount
		case "dispute":
			switch m.Status {
			case "open":
				c.Disputes -= m.Amount
			case "lost":
				c.Losses -= m.Amount
			case "won":
				if !returned[m.Source] {
					return nil, ErrSettlement
				}
			}
		case "return":
			w := withdrawals[m.Source]
			if w.Status != "won" || w.Charge != m.Charge || w.Amount != -m.Amount || m.Effective.Before(w.Effective) {
				return nil, ErrSettlement
			}
		}
		c.Fees += *m.Fee
		c.ProcessorNet += m.Net
		captures[m.Charge] = c
	}
	for id, tax := range s.Taxes {
		if captures[id].Kind != "capture" || tax < 0 || tax > captures[id].Amount {
			return nil, ErrSettlement
		}
	}
	for id, pending := range s.PendingRefunds {
		if pending < 0 || pending > captures[id].Amount || captures[id].ID == "" {
			return nil, ErrSettlement
		}
	}
	for id, c := range captures {
		if c.Refunded+c.Losses+s.Taxes[id] > c.Amount || c.Disputes > c.Amount ||
			c.ProcessorNet != c.Amount-c.Refunded-c.Disputes-c.Losses-c.Fees {
			return nil, ErrSettlement
		}
	}
	return captures, nil
}

// Reconcile binds the effective-date control totals and individual balance
// movements to one complete, independent read of the journal.
func (s Statement) Reconcile(scope moneyledger.JournalScope, actual []*sharedpb.Posting) (Matched, error) {
	movements, err := s.normalize(scope)
	if err != nil {
		return Matched{}, err
	}
	charges, err := groupCharges(movements, s)
	if err != nil {
		return Matched{}, err
	}
	journal, err := moneyledger.VerifyStatement(scope, components(scope, movements), actual)
	if err != nil {
		return Matched{}, err
	}
	s.Movements = movements
	data, err := json.Marshal(s)
	if err != nil {
		return Matched{}, err
	}
	digest := sha256.Sum256(data)
	return Matched{hex.EncodeToString(digest[:]), journal, charges}, nil
}
