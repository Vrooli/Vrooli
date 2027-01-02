package metrics

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"github.com/vrooli/vrooli/packages/proto/contracts/placement"
)

//go:embed placement_results.sql
var placementSQL string

type placementFact struct {
	visit                          *int64
	key, revision                  *string
	viewed, sampled, started, paid *time.Time
	gross                          *int64
	currency                       *string
	fee                            *int64
	price                          *string
	settlement                     *placement.Settlement
	paymentConflict, touchConflict bool
}

type amounts map[string]placement.Money

func (a amounts) add(f placementFact) {
	c := *f.currency
	m, ok := a[c]
	if !ok {
		m = placement.Money{Currency: c, Fees: new(int64), Settlement: f.settlement}
	} else {
		m.Settlement = m.Settlement.Plus(f.settlement)
	}
	m.Orders++
	m.Gross += *f.gross
	if f.fee == nil {
		m.Fees = nil
	} else if m.Fees != nil {
		*m.Fees += *f.fee
	}
	a[c] = m
}

func (a amounts) rows() []placement.Money {
	rows := make([]placement.Money, 0, len(a))
	for _, m := range a {
		rows = append(rows, m)
	}
	slices.SortFunc(rows, func(a, b placement.Money) int {
		if a.Currency < b.Currency {
			return -1
		}
		if a.Currency > b.Currency {
			return 1
		}
		return 0
	})
	return rows
}

type visitCounts struct {
	sample, start, bought bool
}

type window struct {
	placement.Window
	visits map[int64]visitCounts
	money  amounts
}

func newWindow(days int, elapsed, offer bool) *window {
	w := &window{Window: placement.Window{Days: days, Elapsed: elapsed}, visits: map[int64]visitCounts{}, money: amounts{}}
	if offer {
		w.MatchedOffer = new(int64)
	}
	return w
}

func (w *window) add(f placementFact, end time.Time, paid bool, price string) {
	id := *f.visit
	counts := w.visits[id]
	if f.sampled != nil && f.sampled.Before(end) {
		counts.sample = true
	}
	if f.started != nil && f.started.Before(end) {
		counts.start = true
		if paid && f.paid.Before(end) {
			counts.bought = true
			w.Orders++
			w.money.add(f)
			if price != "" && f.price != nil && price == *f.price {
				(*w.MatchedOffer)++
			}
		}
	}
	w.visits[id] = counts
}

func (w *window) result() placement.Window {
	x := w.Window
	for _, v := range w.visits {
		x.Sessions++
		if v.sample {
			x.Samples++
		}
		if v.start {
			x.Starters++
		}
		if v.bought {
			x.Buyers++
		}
	}
	x.Amounts = w.money.rows()
	return x
}

type release struct {
	link                placement.Link
	week, month, cohort *window
	revisions           map[string]bool
}

func (x *release) add(f placementFact, paid bool) bool {
	x.revisions[*f.revision] = true
	firstWeek := x.link.Published.Add(7 * 24 * time.Hour)
	end := x.link.Published.Add(30 * 24 * time.Hour)
	if f.viewed.Before(firstWeek) {
		x.week.add(f, firstWeek, paid, x.link.Price)
		x.cohort.add(f, f.viewed.Add(7*24*time.Hour), paid, x.link.Price)
	}
	x.month.add(f, end, paid, x.link.Price)
	return paid && f.paid.Before(end)
}

func (x *release) result() placement.Release {
	r := placement.Release{Key: x.link.Key, Week: x.week.result(), Month: x.month.result(), Cohort: x.cohort.result(), Revisions: []string{}}
	for id, v := range x.cohort.visits {
		if !v.bought && x.month.visits[id].bought {
			r.LateBuyers++
		}
	}
	for rev := range x.revisions {
		r.Revisions = append(r.Revisions, rev)
	}
	slices.Sort(r.Revisions)
	return r
}

// PlacementResults reads only local evidence. An elapsed window and a source
// completeness watermark are deliberately separate. A checkout proves neither
// payment settlement nor a completed product task.
func PlacementResults(ctx context.Context, db interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}, bundle string, q placement.Query, now time.Time) (placement.Report, error) {
	start, end, err := q.Range(now)
	if err != nil || bundle == "" {
		return placement.Report{}, placement.ErrInvalid
	}
	r := placement.Report{Version: placement.Version, Selection: q.Digest(), Observed: now.UTC(), From: start, Through: end,
		Coverage: []placement.Coverage{
			{Stage: "visits", State: "observed"}, {Stage: "checkout", State: "observed"}, {Stage: "payments", State: "observed"},
			{Stage: "product", State: "unknown"}, {Stage: "settlement", State: "unknown"},
		}}
	byKey := make(map[string]*release, len(q.Links))
	for _, l := range q.Links {
		elapsed := func(days int) bool { return !l.Published.Add(time.Duration(days) * 24 * time.Hour).After(now) }
		price := l.Price != ""
		byKey[l.Key] = &release{link: l, week: newWindow(7, elapsed(7), price), month: newWindow(30, elapsed(30), price),
			cohort: newWindow(7, elapsed(14), price), revisions: map[string]bool{}}
	}
	selection, err := json.Marshal(q.Links)
	if err != nil {
		return placement.Report{}, err
	}
	rows, err := db.QueryContext(ctx, stripeCheckoutEvidence+placementSQL, string(selection), start, end, bundle, now.UTC())
	if err != nil {
		return placement.Report{}, err
	}
	defer rows.Close()
	total, unlinked := amounts{}, amounts{}
	for n := 0; rows.Next(); n++ {
		if n >= 5000 {
			return placement.Report{}, errors.New("placement report exceeds the reporting limit")
		}
		var f placementFact
		var settled []byte
		if err = rows.Scan(&f.visit, &f.key, &f.revision, &f.viewed, &f.sampled, &f.started, &f.paid, &f.gross,
			&f.currency, &f.fee, &f.price, &settled, &f.paymentConflict, &f.touchConflict); err != nil {
			return placement.Report{}, err
		}
		if f.touchConflict {
			r.TouchConflicts++
			continue
		}
		if f.paymentConflict {
			r.PaymentConflicts++
		}
		paid := !f.paymentConflict && f.gross != nil && *f.gross > 0 && f.currency != nil &&
			f.paid != nil && !f.paid.Before(start) && f.paid.Before(end)
		if paid {
			if len(settled) > 0 {
				var receipt placement.Settlement
				if json.Unmarshal(settled, &receipt) != nil || !receipt.Valid(*f.gross) || receipt.Through.After(now) {
					return placement.Report{}, placement.ErrInvalid
				}
				f.settlement = &receipt
			}
			total.add(f)
		}
		linked := false
		if f.key != nil {
			// A paid session with impossible chronology is still money, but
			// cannot be assigned to a release.
			linked = byKey[*f.key].add(f, paid && !f.paid.Before(*f.started))
		}
		if paid && !linked {
			unlinked.add(f)
		}
	}
	if err = rows.Err(); err != nil {
		return placement.Report{}, err
	}
	for _, l := range q.Links {
		r.Releases = append(r.Releases, byKey[l.Key].result())
	}
	r.Bundle, r.Unlinked = total.rows(), unlinked.rows()
	if len(r.Bundle) > 0 {
		through := now.UTC()
		complete := true
		for _, m := range r.Bundle {
			if m.Settlement == nil {
				complete = false
				continue
			}
			r.Coverage[4].State = "observed"
			if m.Settlement.Through.Before(through) {
				through = m.Settlement.Through
			}
		}
		if complete && !through.Before(end) && r.PaymentConflicts == 0 {
			r.Coverage[4] = placement.Coverage{Stage: "settlement", State: "complete", Through: &through}
		}
	}
	r.Digest = r.DigestOfContents()
	if err = r.Check(q, now); err != nil {
		return placement.Report{}, err
	}
	return r, nil
}
