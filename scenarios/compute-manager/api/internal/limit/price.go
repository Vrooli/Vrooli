package limit

import (
	"errors"
	"math"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

// ErrNoPrice means a cost cannot be worked out, so it cannot be promised.
var ErrNoPrice = errors.New("the provider publishes no price for this")

// cappedHours turns a monthly price into an hourly one when the provider
// publishes no hourly price. Providers that cap an hourly price reach the
// monthly one after about 26 days, so dividing by fewer hours than a month has
// never promises too little.
const cappedHours = 600

// Price is what one thing costs while it exists.
type Price struct {
	Currency string `json:"currency"`
	// Millionths of the currency unit. Zero hourly and monthly means free only
	// when Free says so.
	HourlyMicros  int64 `json:"hourly_micros,omitempty"`
	MonthlyMicros int64 `json:"monthly_micros,omitempty"`
	// OnceMicros is owed whole, whatever the time.
	OnceMicros int64         `json:"once_micros,omitempty"`
	Unit       time.Duration `json:"unit,omitempty"`
	Minimum    time.Duration `json:"minimum,omitempty"`
	Free       bool          `json:"free,omitempty"`
	// Shared means the monthly price is charged by the share of the calendar
	// month, as for stored gigabytes, and not by the hour up to a cap.
	Shared bool `json:"shared,omitempty"`
}

// StoragePrice is the price of a disk or an image.
func StoragePrice(monthly *sharedv1.Money) (Price, error) {
	p, err := PriceOf(nil, monthly, 0, 0)
	p.Shared = err == nil
	return p, err
}

// PriceOf builds a price from published amounts. Two currencies in one price
// is a broken price list.
func PriceOf(hourly, monthly *sharedv1.Money, unit, minimum time.Duration) (Price, error) {
	p := Price{Unit: unit, Minimum: minimum}
	for _, m := range []*sharedv1.Money{hourly, monthly} {
		if m == nil {
			continue
		}
		if m.Currency == "" || m.Micros < 0 || (p.Currency != "" && p.Currency != m.Currency) {
			return Price{}, ErrNoPrice
		}
		p.Currency = m.Currency
	}
	if p.Currency == "" {
		return Price{}, ErrNoPrice
	}
	p.HourlyMicros, p.MonthlyMicros = hourly.GetMicros(), monthly.GetMicros()
	p.Free = p.HourlyMicros == 0 && p.MonthlyMicros == 0
	return p, nil
}

// Above reports a price that can cost more than another one.
func (p Price) Above(q Price) bool {
	return p.Currency != q.Currency || p.hourly() > q.hourly() || p.OnceMicros > q.OnceMicros ||
		q.MonthlyMicros > 0 && (p.MonthlyMicros == 0 || p.MonthlyMicros > q.MonthlyMicros)
}

func (p Price) hourly() int64 {
	if p.HourlyMicros == 0 && p.MonthlyMicros > 0 {
		return (p.MonthlyMicros + cappedHours - 1) / cappedHours
	}
	return p.HourlyMicros
}

// Units is the time the provider charges for: whole units, at least the
// minimum.
func (p Price) Units(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	d = max(d, p.Minimum)
	unit := max(p.Unit, time.Second)
	if d > math.MaxInt64-unit {
		return d
	}
	return (d + unit - 1) / unit * unit
}

// Cost is the whole price from one time to another. Each calendar month costs
// at most the monthly price.
func (p Price) Cost(from, to time.Time) int64 {
	total := p.OnceMicros
	for month := MonthOf(from); month.Start.Before(to); month = month.Next() {
		total += p.within(from, to, month)
	}
	return total
}

// CostIn is the part of Cost that falls in one month.
func (p Price) CostIn(from, to time.Time, month Month) int64 {
	cost := p.within(from, to, month)
	if month.Contains(from) {
		cost += p.OnceMicros
	}
	return cost
}

func (p Price) within(from, to time.Time, month Month) int64 {
	if from.Before(month.Start) {
		from = month.Start
	}
	if to.After(month.End) {
		to = month.End
	}
	if p.Free || !to.After(from) {
		return 0
	}
	// Seconds keep a month of an expensive price far inside int64.
	if p.Shared {
		return ceilDiv(int64(p.Units(to.Sub(from))/time.Second)*p.MonthlyMicros, int64(month.End.Sub(month.Start)/time.Second))
	}
	cost := ceilDiv(int64(p.Units(to.Sub(from))/time.Second)*p.hourly(), 3600)
	if p.MonthlyMicros > 0 {
		cost = min(cost, p.MonthlyMicros)
	}
	return cost
}

func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }

// Month is one calendar month, in the time zone of the person's computer.
type Month struct{ Start, End time.Time }

func MonthOf(at time.Time) Month {
	local := at.Local()
	start := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, time.Local)
	return Month{Start: start, End: start.AddDate(0, 1, 0)}
}
func (m Month) Next() Month                { return MonthOf(m.End) }
func (m Month) Contains(at time.Time) bool { return !at.Before(m.Start) && at.Before(m.End) }

func Money(currency string, micros int64) *sharedv1.Money {
	return &sharedv1.Money{Currency: currency, Micros: micros}
}
