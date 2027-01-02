package costs

import (
	"cmp"
	"context"
	"slices"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/provider"
	"compute-manager/internal/reconcile"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// Row states, as CostsService says them.
const (
	running       = "running"
	ended         = "ended"
	parked        = "parked"
	stillCharging = "still_charging"
	leftover      = "leftover"

	// hourly gathers rentals that have come and gone.
	hourly = "hourly"
)

// line is one thing that costs money: a rental, a server we did not rent, or
// something nothing uses.
type line struct {
	id, row, name, provider, state string
	runs                           []run
	charges                        []provider.Charge
	offer                          provider.Offer
	monthly                        *sharedv1.Money
	// When a leftover was last in use. Everything after it is unused. Zero for
	// anything else.
	unusedFrom time.Time
	// Nothing after this counts, because the provider was disconnected then.
	cut time.Time
	// The rental behind it, and what was found, for advice.
	rental *reconcile.Rented
	found  *reconcile.Found
}

// run is one stretch of time at one price.
type run struct {
	price       limit.Price
	from, until time.Time
	open        bool
}

// upTo is what the run has cost by then. It never falls, so the difference
// between two moments is the cost of the time between them, and the days of a
// month always add up to the month.
func (r run) upTo(at time.Time) int64 {
	if !r.until.IsZero() && r.until.Before(at) {
		at = r.until
	}
	return r.price.Cost(r.from, at)
}

type span struct{ from, to time.Time }

// covered is the time the provider's figures already speak for. A charge for
// a disk does not cover its server.
func (l line) covered() []span {
	var out []span
	for _, c := range l.charges {
		if l.state == leftover || c.Kind == provider.ResourceServer {
			out = append(out, span{c.From, c.To})
		}
	}
	slices.SortFunc(out, func(a, b span) int { return a.from.Compare(b.from) })
	var joined []span
	for _, s := range out {
		if n := len(joined); n > 0 && !s.from.After(joined[n-1].to) {
			if s.to.After(joined[n-1].to) {
				joined[n-1].to = s.to
			}
			continue
		}
		joined = append(joined, s)
	}
	return joined
}

// amount is money in one currency and where the figure comes from.
type amount struct {
	currency string
	micros   int64
	basis    sharedv1.Basis
}

// count is our own count between two moments, whatever the provider says.
func (l line) count(from, to time.Time) (currency string, micros int64) {
	for _, r := range l.runs {
		micros += r.upTo(to) - r.upTo(from)
		currency = r.price.Currency
	}
	return currency, micros
}

// cost is what the line cost between two moments: the provider's figures where
// there are any, and our count for the rest.
func (l line) cost(from, to time.Time, covered []span) []amount {
	if !l.cut.IsZero() && l.cut.Before(to) {
		to = l.cut
	}
	if !to.After(from) {
		return nil
	}
	var out []amount
	add := func(currency string, micros int64, basis sharedv1.Basis) {
		if micros == 0 {
			return
		}
		if i := slices.IndexFunc(out, func(a amount) bool { return a.currency == currency }); i >= 0 {
			out[i].micros += micros
			// One figure of ours makes the whole sum partly ours.
			out[i].basis = min(out[i].basis, basis)
			return
		}
		out = append(out, amount{currency, micros, basis})
	}
	for _, c := range l.charges {
		// Rounding by the running total keeps the days adding up to the charge.
		whole := c.To.Sub(c.From)
		by := func(at time.Time) int64 {
			done := min(max(0, at.Sub(c.From)), whole)
			return int64(float64(c.Amount.Micros) * (float64(done) / float64(whole)))
		}
		add(c.Amount.Currency, by(to)-by(from), c.Basis)
	}
	at := from
	for _, s := range covered {
		if s.from.After(at) {
			currency, micros := l.count(at, earliest(s.from, to))
			add(currency, micros, ourCount)
		}
		if s.to.After(at) {
			at = s.to
		}
		if !at.Before(to) {
			break
		}
	}
	if at.Before(to) {
		currency, micros := l.count(at, to)
		add(currency, micros, ourCount)
	}
	return out
}

func earliest(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// lines gathers everything that cost money in a stretch of time.
func (s *Service) lines(ctx context.Context, from, to time.Time) ([]line, error) {
	rentals, err := s.Rentals.Rented(ctx)
	if err != nil {
		return nil, err
	}
	found, err := s.Reconcile.Found(ctx, "")
	if err != nil {
		return nil, err
	}
	known, err := s.charges(ctx, from, to)
	if err != nil {
		return nil, err
	}
	cuts, err := s.Accounts.Disconnected(ctx)
	if err != nil {
		return nil, err
	}
	taken := map[string]map[provider.Resource]bool{}
	take := func(id string, resources ...provider.Resource) {
		if taken[id] == nil {
			taken[id] = map[provider.Resource]bool{}
		}
		for _, r := range resources {
			taken[id][r] = true
		}
	}
	var out []line
	endedAt := map[string]time.Time{}
	for i := range rentals {
		r := rentals[i]
		endedAt[r.ID] = r.EndedAt
		l := line{id: r.ComputerID(), row: r.ComputerID(), name: r.Name, provider: r.Provider, offer: r.Offer, cut: cuts[r.Provider], rental: &r, state: stateOf(r)}
		for _, c := range r.Costs {
			if r.ServerID == "" && len(r.Resources) == 0 {
				// The provider has made nothing yet, and may never. Until then it is
				// promised, which the limit counts, and not spent.
				break
			}
			one := run{price: c.Price, from: c.From, until: c.Until, open: c.Open}
			if c.Promised() {
				// Only what is still ahead can hold it.
				one.from = s.now()
			}
			if c.Open && !c.Until.IsZero() && c.Until.Before(s.now()) {
				// The end was due and is not confirmed, so it still counts up.
				one.until = s.now()
			}
			l.runs = append(l.runs, one)
		}
		if l.state == ended && !r.Kept {
			l.row = hourly
		}
		if r.Live {
			l.monthly = monthlyOf(l.runs, s.now())
		}
		l.charges = chargesOf(r, known[r.Provider])
		take(r.Provider, resourcesOf(r)...)
		out = append(out, l)
	}
	for i := range found {
		f := found[i]
		take(f.Provider, f.Resource)
		l := line{id: f.PublicID(), row: f.PublicID(), name: f.Name, provider: f.Provider, state: running, offer: f.Offer, cut: cuts[f.Provider], charges: known[f.Provider][f.Resource], found: &f}
		if f.Kind != provider.ResourceServer {
			l.state = leftover
			l.unusedFrom = lastUsed(f, endedAt[f.RentalID])
		}
		if f.Monthly == nil && f.Offer.Hourly == nil && len(l.charges) == 0 {
			// Its price is not known. A zero would say it is free.
			continue
		}
		if counts, ok := f.Commitment(); ok {
			l.runs = []run{{price: counts.Price, from: counts.From, until: counts.Until}}
		}
		if f.GoneAt.IsZero() {
			l.monthly = f.Monthly
		} else if f.Kind == provider.ResourceServer {
			l.state = ended
		}
		out = append(out, l)
	}
	// What the provider charged for something that left no other trace here.
	for id, resources := range known {
		for r, list := range resources {
			if taken[id][r] {
				continue
			}
			f := reconcile.Found{Provider: id, Resource: r}
			name := list[len(list)-1].Name
			out = append(out, line{id: f.PublicID(), row: f.PublicID(), name: cmp.Or(name, r.ID), provider: id, state: ended, cut: cuts[id], charges: list})
		}
	}
	for i := range out {
		if !out[i].cut.IsZero() {
			// What it costs now is out of sight.
			out[i].monthly = nil
		}
	}
	return out, nil
}

// lastUsed is the last moment a leftover can have been in use: until its rental
// ended, or until it was first seen with nothing using it. What it was before
// that nobody can say. An image is never in use.
func lastUsed(f reconcile.Found, rentalEnded time.Time) time.Time {
	switch {
	case !rentalEnded.IsZero():
		return rentalEnded
	case f.Kind == provider.ResourceImage && !f.CreatedAt.IsZero():
		return f.CreatedAt
	}
	return f.FirstSeenAt
}

func stateOf(r reconcile.Rented) string {
	switch {
	case !r.Live:
		return ended
	case r.StillCharging:
		return stillCharging
	case r.Parked:
		return parked
	}
	return running
}

// monthlyOf is what a rental costs in a month as it stands now.
func monthlyOf(runs []run, now time.Time) *sharedv1.Money {
	for _, r := range runs {
		if r.from.After(now) || (!r.until.IsZero() && r.until.Before(now)) || r.price.MonthlyMicros == 0 {
			continue
		}
		return limit.Money(r.price.Currency, r.price.MonthlyMicros)
	}
	return nil
}
