package costs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"slices"
	"strings"
	"time"

	"compute-manager/internal/accounts"
	"compute-manager/internal/limit"
	"compute-manager/internal/provider"
	"compute-manager/internal/rates"
	"compute-manager/internal/reconcile"

	computersv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/computers"
	costsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/costs"
	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

const (
	dayForm   = "2006-01-02"
	monthForm = "2006-01"
)

// ErrInput is a month that cannot be answered for.
var ErrInput = errors.New("that month cannot be shown")

// period is one month as a person lives it, up to now.
type period struct {
	loc             *time.Location
	start, end, now time.Time
	// asOf is now, or the end of a month that is over.
	asOf time.Time
}

// period places a month as the limit counts it, in this installation's time
// zone, so that no two figures disagree.
func (s *Service) period(month string) (period, error) {
	p := period{loc: time.Local, now: s.now()}
	p.start = limit.MonthOf(p.now).Start
	if month != "" {
		at, err := time.ParseInLocation(monthForm, month, p.loc)
		if err != nil {
			return p, fmt.Errorf("%w: write the month as YYYY-MM", ErrInput)
		}
		if at.After(p.start) {
			return p, fmt.Errorf("%w: it has not begun", ErrInput)
		}
		p.start = at
	}
	p.end = p.start.AddDate(0, 1, 0)
	p.asOf = earliest(p.now, p.end)
	return p, nil
}

// zoneName is the zone the month is counted in, when the host names it.
func zoneName() string {
	if name := time.Local.String(); name != "Local" {
		return name
	}
	target, err := os.Readlink("/etc/localtime")
	if _, name, found := strings.Cut(target, "zoneinfo/"); err == nil && found {
		return name
	}
	return ""
}

func (p period) current() bool { return p.now.Before(p.end) }

// days are the starts of each day so far, in the person's time zone. A day is
// 23 or 25 hours long when the clocks change.
func (p period) days() []time.Time {
	var out []time.Time
	for day := p.start; day.Before(p.asOf); day = day.AddDate(0, 0, 1) {
		out = append(out, day)
	}
	return out
}

// share is what one line cost on one day.
type share struct {
	used, unused int64
	basis        sharedv1.Basis
}

func (s share) cost() int64 { return s.used + s.unused }

// tally is one line of the month in one currency.
type tally struct {
	*line
	currency string
	// Apart from the totals, because no rate is known.
	apart bool
	days  map[int]share
	// Something says whether it was used: readings, or being a leftover.
	read  bool
	basis sharedv1.Basis
}

func (t tally) sum() (cost, unused int64) {
	for _, d := range t.days {
		cost += d.cost()
		unused += d.unused
	}
	return cost, unused
}

type ledger struct {
	period
	currency  string
	lines     []line
	tallies   []tally
	converted bool
	rates     map[string]*big.Rat
}

// ledger works the month out once. Every figure on every page comes from it,
// so they always agree.
func (s *Service) ledger(ctx context.Context, p period) (*ledger, error) {
	currency, err := s.Limit.Currency(ctx)
	if err != nil {
		return nil, err
	}
	lines, err := s.lines(ctx, p.start, p.end)
	if err != nil {
		return nil, err
	}
	l := &ledger{period: p, currency: currency, lines: lines, rates: map[string]*big.Rat{}}
	days := p.days()
	type piece struct {
		day int
		amount
		unused int64
	}
	pieces := make([][]piece, len(lines))
	read := make([]bool, len(lines))
	unknown := map[string]bool{}
	for i, one := range lines {
		covered := one.covered()
		busy, err := s.busy(ctx, one, p)
		if err != nil {
			return nil, err
		}
		read[i] = len(busy) > 0 || !one.unusedFrom.IsZero()
		for d, day := range days {
			next := earliest(day.AddDate(0, 0, 1), p.asOf)
			idle := map[string]int64{}
			for hour := day.UTC().Truncate(time.Hour); hour.Before(next); hour = hour.Add(time.Hour) {
				if used, known := busy[hour]; known && !used {
					for _, a := range one.cost(latest(hour, day), earliest(hour.Add(time.Hour), next), covered) {
						idle[a.currency] += a.micros
					}
				}
			}
			if !one.unusedFrom.IsZero() {
				for _, a := range one.cost(latest(day, one.unusedFrom), next, covered) {
					idle[a.currency] += a.micros
				}
			}
			for _, a := range one.cost(day, next, covered) {
				pieces[i] = append(pieces[i], piece{d, a, min(idle[a.currency], a.micros)})
				// One missing day would make a total that is quietly too low, so
				// the whole currency stays apart.
				if _, err := s.rate(ctx, l, a.currency, day); errors.Is(err, errNoRate) {
					unknown[a.currency] = true
				} else if err != nil {
					return nil, err
				}
			}
		}
	}
	for i := range lines {
		for _, a := range pieces[i] {
			apart := unknown[a.currency]
			show := currency
			if apart {
				show = a.currency
			}
			at := slices.IndexFunc(l.tallies, func(t tally) bool { return t.line == &lines[i] && t.currency == show })
			if at < 0 {
				at = len(l.tallies)
				l.tallies = append(l.tallies, tally{line: &lines[i], currency: show, apart: apart, days: map[int]share{}, read: read[i], basis: a.basis})
			}
			cost, unused := a.micros, a.unused
			if !apart && a.currency != currency {
				rate := l.rates[rateKey(a.currency, days[a.day])]
				cost, unused = times(cost, rate), times(unused, rate)
				l.converted = true
			}
			t := &l.tallies[at]
			before, had := t.days[a.day]
			basis := a.basis
			if had {
				basis = min(basis, before.basis)
			}
			t.days[a.day] = share{before.used + cost - unused, before.unused + unused, basis}
			t.basis = min(t.basis, a.basis)
		}
	}
	return l, nil
}

var errNoRate = errors.New("no rate")

func rateKey(currency string, day time.Time) string { return currency + day.Format(dayForm) }

// rate reads a day's rate into the person's currency, once for each ledger.
func (s *Service) rate(ctx context.Context, l *ledger, currency string, day time.Time) (*big.Rat, error) {
	if currency == l.currency {
		return big.NewRat(1, 1), nil
	}
	key := rateKey(currency, day)
	if rate, ok := l.rates[key]; ok {
		if rate == nil {
			return nil, errNoRate
		}
		return rate, nil
	}
	rate, err := s.Rates.On(ctx, day, currency, l.currency)
	if errors.Is(err, rates.ErrUnknown) {
		l.rates[key] = nil
		return nil, errNoRate
	}
	if err != nil {
		return nil, err
	}
	l.rates[key] = rate
	return rate, nil
}

func times(micros int64, rate *big.Rat) int64 {
	f, _ := new(big.Rat).Mul(big.NewRat(micros, 1), rate).Float64()
	return int64(f + 0.5)
}

func latest(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// busy reads which hours a computer was used. A source that fails leaves the
// hours unknown: a bill never waits for it.
func (s *Service) busy(ctx context.Context, l line, p period) (map[time.Time]bool, error) {
	if s.Usage == nil || l.state == leftover || (l.rental == nil && l.found == nil) {
		return nil, nil
	}
	hours, err := s.Usage.Hours(ctx, l.id, p.start, p.asOf)
	if err != nil {
		return nil, ctx.Err()
	}
	return hours, nil
}

// ahead is what this line still costs until the month ends, in its own
// currency, if nothing changes.
func (l line) ahead(p period) (string, int64) {
	if !l.cut.IsZero() || !p.current() {
		return "", 0
	}
	return l.count(p.now, p.end)
}

// Month is one month as the person sees it.
func (s *Service) Month(ctx context.Context, month string) (*costsv1.GetMonthResponse, error) {
	p, err := s.period(month)
	if err != nil {
		return nil, err
	}
	l, err := s.ledger(ctx, p)
	if err != nil {
		return nil, err
	}
	out := &costsv1.GetMonthResponse{Month: p.start.Format(monthForm), Converted: l.converted, ObservedAt: timestamppb.New(p.now), TimeZone: zoneName()}
	out.Days, out.Rows = l.view()

	var soFar, unused, likely int64
	apart := map[string]int64{}
	read := false
	for _, t := range l.tallies {
		cost, idle := t.sum()
		if t.apart {
			apart[t.currency] += cost
			continue
		}
		soFar, unused, read = soFar+cost, unused+idle, read || t.read
	}
	likely = soFar
	for _, one := range l.lines {
		currency, micros := one.ahead(p)
		if micros == 0 {
			continue
		}
		rate, err := s.rate(ctx, l, currency, p.now.In(p.loc))
		if errors.Is(err, errNoRate) {
			if _, listed := apart[currency]; !listed {
				apart[currency] = 0
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		likely += times(micros, rate)
		out.Converted = out.Converted || currency != l.currency
	}
	out.SoFar, out.Likely = limit.Money(l.currency, soFar), limit.Money(l.currency, likely)
	if read {
		out.Unused = limit.Money(l.currency, unused)
	}
	for currency, micros := range apart {
		out.Apart = append(out.Apart, limit.Money(currency, micros))
	}
	slices.SortFunc(out.Apart, func(a, b *sharedv1.Money) int { return cmp.Compare(a.Currency, b.Currency) })

	connected, err := s.Accounts.Connected(ctx)
	if err != nil {
		return nil, err
	}
	out.NothingConnected = len(connected) == 0 && len(l.lines) == 0
	if out.NothingConnected {
		// Something may have been rented in another month.
		rentals, err := s.Rentals.Rented(ctx)
		if err != nil {
			return nil, err
		}
		out.NothingConnected = len(rentals) == 0
	}
	if out.Problems, err = s.problems(ctx, connected); err != nil {
		return nil, err
	}
	out.CheckedThrough = s.checkedThrough(l)
	if p.current() {
		if out.Savings, out.Keep, err = s.advice(ctx, l, connected); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// view lays the tallies out by day and by row.
func (l *ledger) view() ([]*costsv1.CostDay, []*costsv1.CostRow) {
	type key struct{ id, currency string }
	rows := map[key]*costsv1.CostRow{}
	var order []*costsv1.CostRow
	days := make([]*costsv1.CostDay, 0, 31)
	for _, day := range l.period.days() {
		days = append(days, &costsv1.CostDay{Date: day.Format(dayForm), Used: limit.Money(l.currency, 0), Unused: limit.Money(l.currency, 0)})
	}
	shares := make([]map[string]*costsv1.DayShare, len(days))
	for _, t := range l.tallies {
		cost, idle := t.sum()
		if cost == 0 {
			continue
		}
		name := t.name
		if t.row == hourly {
			name = "Rented by the hour"
		}
		row := rows[key{t.row, t.currency}]
		if row == nil {
			row = &costsv1.CostRow{Id: t.row, Name: name, State: t.state, Basis: t.basis, SoFar: limit.Money(t.currency, 0)}
			if t.apart && (t.row == hourly || slices.ContainsFunc(l.tallies, func(o tally) bool { return o.row == t.row && !o.apart })) {
				row.Id += ":" + t.currency
			}
			if t.row != hourly {
				row.ProviderId, row.ProviderName, row.Monthly = t.provider, accounts.Name(t.provider), t.monthly
			}
			if providerID, left, ok := reconcile.ParseLeftover(t.row); ok {
				row.ProviderUrl = accounts.LeftoverPage(providerID, left.Kind)
			}
			rows[key{t.row, t.currency}] = row
			order = append(order, row)
		}
		row.SoFar.Micros += cost
		row.Basis = min(row.Basis, t.basis)
		if t.rental != nil {
			row.Rentals++
		}
		if t.read {
			if row.Unused == nil {
				row.Unused = limit.Money(t.currency, 0)
			}
			row.Unused.Micros += idle
		}
		if t.apart {
			continue
		}
		for d, part := range t.days {
			day := days[d]
			day.Used.Micros += part.used
			day.Unused.Micros += part.unused
			if day.Basis == sharedv1.Basis_BASIS_UNSPECIFIED || part.basis < day.Basis {
				day.Basis = part.basis
			}
			if shares[d] == nil {
				shares[d] = map[string]*costsv1.DayShare{}
			}
			one := shares[d][row.Id]
			if one == nil {
				one = &costsv1.DayShare{RowId: row.Id, Name: name, Cost: limit.Money(l.currency, 0)}
				shares[d][row.Id] = one
				day.Shares = append(day.Shares, one)
			}
			one.Cost.Micros += part.cost()
		}
	}
	for _, day := range days {
		slices.SortStableFunc(day.Shares, func(a, b *costsv1.DayShare) int {
			return cmp.Or(cmp.Compare(b.Cost.Micros, a.Cost.Micros), cmp.Compare(a.RowId, b.RowId))
		})
	}
	slices.SortStableFunc(order, func(a, b *costsv1.CostRow) int {
		return cmp.Or(cmp.Compare(b.SoFar.Micros, a.SoFar.Micros), cmp.Compare(a.Id, b.Id))
	})
	return days, order
}

// ByProvider is what each provider cost this month so far.
func (s *Service) ByProvider(ctx context.Context) (map[string]*sharedv1.Money, error) {
	p, err := s.period("")
	if err != nil {
		return nil, err
	}
	l, err := s.ledger(ctx, p)
	if err != nil {
		return nil, err
	}
	out := map[string]*sharedv1.Money{}
	for _, t := range l.tallies {
		cost, _ := t.sum()
		have := out[t.provider]
		if have == nil || (have.Currency != t.currency && !t.apart) {
			out[t.provider] = limit.Money(t.currency, cost)
		} else if have.Currency == t.currency {
			have.Micros += cost
		}
	}
	return out, nil
}

// problems names each connected provider whose figures are not current.
func (s *Service) problems(ctx context.Context, connected map[string]bool) ([]*computersv1.SourceProblem, error) {
	var out []*computersv1.SourceProblem
	add := func(id, reason string, good time.Time) {
		if reason == "" || !connected[id] || slices.ContainsFunc(out, func(p *computersv1.SourceProblem) bool { return p.Source == id }) {
			return
		}
		one := &computersv1.SourceProblem{Source: id, Reason: reason}
		if !good.IsZero() {
			one.LastGoodAt = timestamppb.New(good)
		}
		out = append(out, one)
	}
	found, err := s.Reconcile.Found(ctx, "")
	if err != nil {
		return nil, err
	}
	unpriced := map[string][]string{}
	for _, f := range found {
		if _, ok := f.Commitment(); !ok && f.GoneAt.IsZero() {
			unpriced[f.Provider] = append(unpriced[f.Provider], cmp.Or(f.Name, f.ID))
		}
	}
	comparisons, err := s.Reconcile.Comparisons(ctx)
	if err != nil {
		return nil, err
	}
	for _, c := range comparisons {
		add(c.Provider, c.Problem, c.GoodAt)
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT provider_id,good_at,problem FROM provider_charge_reads ORDER BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, good, problem string
		if err := rows.Scan(&id, &good, &problem); err != nil {
			return nil, err
		}
		add(id, problem, parse(good))
	}
	for _, id := range slices.Sorted(maps.Keys(unpriced)) {
		add(id, "It does not say what "+strings.Join(unpriced[id], ", ")+" costs, so that is not counted.", time.Time{})
	}
	return out, rows.Err()
}

// checkedThrough is the last day every provider that publishes figures has
// spoken for. A provider that publishes none is shown as our own count.
func (s *Service) checkedThrough(l *ledger) string {
	reached := map[string]time.Time{}
	for _, t := range l.tallies {
		p, err := s.Providers.Get(t.provider)
		if err != nil {
			continue
		}
		if _, ok := p.(provider.ChargeSource); !ok {
			continue
		}
		upTo := reached[t.provider]
		for _, span := range t.covered() {
			upTo = latest(upTo, span.to)
		}
		reached[t.provider] = upTo
	}
	var through time.Time
	for _, at := range reached {
		if at.IsZero() {
			return ""
		}
		if through.IsZero() || at.Before(through) {
			through = at
		}
	}
	if through.IsZero() || !through.After(l.start) {
		return ""
	}
	return earliest(through, l.asOf).Add(-time.Nanosecond).In(l.loc).Format(dayForm)
}

// SoFar is this month's cost up to now, in all and by computer, in the
// person's currency. Amounts with no known rate are left out, as on the page.
func (s *Service) SoFar(ctx context.Context) (*sharedv1.Money, map[string]*sharedv1.Money, error) {
	p, err := s.period("")
	if err != nil {
		return nil, nil, err
	}
	l, err := s.ledger(ctx, p)
	if err != nil {
		return nil, nil, err
	}
	var total int64
	rows := map[string]*sharedv1.Money{}
	for _, t := range l.tallies {
		if t.apart {
			continue
		}
		cost, _ := t.sum()
		total += cost
		if rows[t.id] == nil {
			rows[t.id] = limit.Money(l.currency, 0)
		}
		rows[t.id].Micros += cost
	}
	return limit.Money(l.currency, total), rows, nil
}
