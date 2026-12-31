// Package limit answers one question for everything that can cost money: does
// it fit in the month the person allowed? It counts what is already spent and
// everything promised. It stops new spending and never ends what is on.
package limit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"compute-manager/internal/plain"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
)

var (
	// ErrNoLimit means nobody has chosen a monthly limit, so nothing that costs
	// money may start.
	ErrNoLimit = errors.New("choose a monthly limit before renting")
	ErrOver    = errors.New("this goes over the monthly limit")
	// ErrNoRate means two currencies cannot be compared today.
	ErrNoRate = errors.New("today's exchange rate is not known")
)

// Suggested is the amount filled in when a person first chooses a limit.
var Suggested = Money("USD", 50_000_000)

// SuggestedWeekly is the amount an agent may spend in a week when the owner
// gives none. It is the gate for a rental an agent starts.
var SuggestedWeekly = Money("USD", 10_000_000)

// Rates converts at the day's rate.
type Rates interface {
	Convert(ctx context.Context, amount *sharedv1.Money, currency string) (*sharedv1.Money, error)
}

// Commitment is one thing that costs money, from one time to another.
type Commitment struct {
	ID, RentalID string
	Price        Price
	// Zero while it is only promised: it holds room in the month from now on,
	// and nothing of it is spent.
	From time.Time
	// Zero while there is no end.
	Until time.Time
	// The provider has not confirmed the end yet.
	Open   bool
	Actual *sharedv1.Money
}

// Promised is something agreed to that has not begun, and may never.
func (c Commitment) Promised() bool { return c.From.IsZero() }

// Edit is what a change does to the promises. Its cost is the difference it
// makes, so making something shorter never needs room.
type Edit struct {
	Put  []Commitment
	Drop []string
}

// Check is the answer for this month. Limit is nil when none is chosen, and
// OverBy is nil when it fits.
type Check struct {
	Limit, Due, Adds, OverBy *sharedv1.Money
	// Account is what the whole connected account costs this month, including
	// what this manager did not start. It is reported, never counted: the
	// ceiling is this manager's own budget.
	Account *sharedv1.Money
	Month   Month
	// Unpriced cost money that nobody knows the amount of, so Due is without
	// them.
	Unpriced []Unpriced
}

// Unpriced is something in a connected account without a known price.
type Unpriced struct{ ID, Name string }

type Querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

type Gate struct {
	DB    *sql.DB
	Rates Rates
	Now   func() time.Time
	// Elsewhere is what else costs money in the connected accounts, that this
	// app did not rent. It is read in the same transaction as the promises and
	// reported as Account, but it is never counted against the limit: the
	// limit is this manager's own budget, and a server a person started by
	// hand is not the manager's to hold back.
	Elsewhere func(context.Context, Querier) ([]Commitment, []Unpriced, error)
}

func (g *Gate) now() time.Time {
	if g.Now != nil {
		return g.Now()
	}
	return time.Now()
}

// Limit is nil when nobody has chosen one.
func (g *Gate) Limit(ctx context.Context, q Querier) (*sharedv1.Money, error) {
	var m sharedv1.Money
	err := q.QueryRowContext(ctx, `SELECT currency,micros FROM spending_limit WHERE id=1`).Scan(&m.Currency, &m.Micros)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read monthly limit: %w", err)
	}
	return &m, nil
}

// Currency is the one totals are shown in.
func (g *Gate) Currency(ctx context.Context) (string, error) {
	limit, err := g.Limit(ctx, g.DB)
	if err != nil || limit != nil {
		return limit.GetCurrency(), err
	}
	return Suggested.Currency, nil
}

// SetLimit records what a person chose. The caller has verified the person.
func (g *Gate) SetLimit(ctx context.Context, amount *sharedv1.Money, by string) error {
	if len(amount.GetCurrency()) != 3 || amount.GetMicros() < 0 || by == "" {
		return plain.New("a monthly limit needs an amount, a currency and a person")
	}
	_, err := g.DB.ExecContext(ctx, `INSERT INTO spending_limit(id,currency,micros,set_by,set_at) VALUES(1,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET currency=excluded.currency,micros=excluded.micros,set_by=excluded.set_by,set_at=excluded.set_at`,
		amount.Currency, amount.Micros, by, stamp(g.now()))
	return err
}

// Due is this month as it stands.
func (g *Gate) Due(ctx context.Context) (Check, error) { return g.Weigh(ctx, g.DB, Edit{}) }

// Weigh says what an edit would add this month. It changes nothing and does
// not refuse.
func (g *Gate) Weigh(ctx context.Context, q Querier, e Edit) (Check, error) {
	limit, err := g.Limit(ctx, q)
	if err != nil {
		return Check{}, err
	}
	rows, err := g.commitments(ctx, q)
	if err != nil {
		return Check{}, err
	}
	// What else is in the accounts is reported, not counted: the limit gates
	// what this manager starts.
	var reported []Commitment
	var unpriced []Unpriced
	if g.Elsewhere != nil {
		reported, unpriced, err = g.Elsewhere(ctx, q)
		if err != nil {
			return Check{}, fmt.Errorf("read what else is in the accounts: %w", err)
		}
	}
	now := g.now()
	month := MonthOf(now)
	currency := limit.GetCurrency()
	if currency == "" {
		currency = Suggested.Currency
		if all := append(slices.Clone(rows), e.Put...); len(all) > 0 {
			currency = all[0].Price.Currency
		}
	}
	due, err := g.total(ctx, rows, now, month, currency)
	if err != nil {
		return Check{}, err
	}
	after := slices.DeleteFunc(slices.Clone(rows), func(c Commitment) bool {
		return slices.Contains(e.Drop, c.ID) || slices.ContainsFunc(e.Put, func(p Commitment) bool { return p.ID == c.ID })
	})
	next, err := g.total(ctx, append(after, e.Put...), now, month, currency)
	if err != nil {
		return Check{}, err
	}
	out := Check{Limit: limit, Due: Money(currency, due), Adds: Money(currency, next-due), Month: month, Unpriced: unpriced}
	if len(reported) > 0 {
		whole, err := g.total(ctx, append(slices.Clone(rows), reported...), now, month, currency)
		if err != nil {
			return Check{}, err
		}
		out.Account = Money(currency, whole)
	}
	if limit != nil && next > limit.Micros {
		out.OverBy = Money(currency, next-limit.Micros)
	}
	// Money agreed for a later month is held to the same limit there. The answer
	// is that month's when it is the one that does not fit.
	for _, put := range e.Put {
		if limit == nil || out.Refusal() != nil || put.From.Before(month.End) {
			continue
		}
		later := MonthOf(put.From)
		was, err := g.total(ctx, rows, now, later, currency)
		if err != nil {
			return Check{}, err
		}
		will, err := g.total(ctx, append(after, e.Put...), now, later, currency)
		if err != nil {
			return Check{}, err
		}
		if will > was && will > limit.Micros {
			out.Month, out.Due, out.Adds, out.OverBy = later, Money(currency, was), Money(currency, will-was), Money(currency, will-limit.Micros)
		}
	}
	return out, nil
}

// Commit weighs an edit, refuses it when it does not fit, and writes it, all
// in the caller's transaction. The caller must already hold the write lock, so
// two requests at once cannot both take the last room.
func (g *Gate) Commit(ctx context.Context, tx *sql.Tx, e Edit) (Check, error) {
	check, err := g.Weigh(ctx, tx, e)
	if err != nil {
		return check, err
	}
	if err := check.Refusal(); err != nil {
		return check, err
	}
	return check, g.Record(ctx, tx, e)
}

// Refusal says why the change behind this check may not go ahead. A change
// that adds nothing to its month always may.
func (c Check) Refusal() error {
	switch {
	case c.Adds.GetMicros() <= 0:
		return nil
	case c.Limit == nil:
		return ErrNoLimit
	case c.OverBy != nil:
		return ErrOver
	}
	return nil
}

// Record writes what has already happened, such as an end the provider
// confirmed. It never refuses, because refusing would hide a real cost.
func (g *Gate) Record(ctx context.Context, tx *sql.Tx, e Edit) error {
	for _, id := range e.Drop {
		if _, err := tx.ExecContext(ctx, `DELETE FROM spending_commitments WHERE id=?`, id); err != nil {
			return err
		}
	}
	for _, c := range e.Put {
		if c.ID == "" || c.Price.Currency == "" {
			return errors.New("a promise needs an identity and a price")
		}
		if c.Promised() && (!c.Open || !c.Until.IsZero()) {
			return errors.New("what never began cannot have an end")
		}
		price, err := json.Marshal(c.Price)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO spending_commitments(id,rental_id,price_json,from_at,until_at,open,actual_json,updated_at) VALUES(?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET price_json=excluded.price_json,from_at=excluded.from_at,until_at=excluded.until_at,open=excluded.open,actual_json=excluded.actual_json,updated_at=excluded.updated_at`,
			c.ID, c.RentalID, string(price), stamp(c.From), stamp(c.Until), c.Open, moneyJSON(c.Actual), stamp(g.now())); err != nil {
			return fmt.Errorf("record promise: %w", err)
		}
	}
	return nil
}

// SetActual replaces our own count with the provider's figure for one row.
func (g *Gate) SetActual(ctx context.Context, id string, amount *sharedv1.Money) error {
	_, err := g.DB.ExecContext(ctx, `UPDATE spending_commitments SET actual_json=?,updated_at=? WHERE id=?`, moneyJSON(amount), stamp(g.now()), id)
	return err
}

// Of lists what one rental has cost and will cost.
func (g *Gate) Of(ctx context.Context, q Querier, rentalID string) ([]Commitment, error) {
	return g.read(ctx, q, `WHERE rental_id=? ORDER BY from_at='',from_at,id`, rentalID)
}

// commitments leaves out what closed before this month, which can no longer
// change it.
func (g *Gate) commitments(ctx context.Context, q Querier) ([]Commitment, error) {
	return g.read(ctx, q, `WHERE open OR until_at='' OR julianday(until_at)>julianday(?) ORDER BY from_at='',from_at,id`, stamp(MonthOf(g.now()).Start))
}

func (g *Gate) read(ctx context.Context, q Querier, where string, args ...any) ([]Commitment, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,rental_id,price_json,from_at,until_at,open,actual_json FROM spending_commitments `+where, args...)
	if err != nil {
		return nil, fmt.Errorf("read promises: %w", err)
	}
	defer rows.Close()
	var out []Commitment
	for rows.Next() {
		var c Commitment
		var price, from, until, actual string
		if err := rows.Scan(&c.ID, &c.RentalID, &price, &from, &until, &c.Open, &actual); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(price), &c.Price); err != nil {
			return nil, fmt.Errorf("read price of %s: %w", c.ID, err)
		}
		if from != "" {
			if c.From, err = time.Parse(time.RFC3339Nano, from); err != nil {
				return nil, err
			}
		}
		if until != "" {
			if c.Until, err = time.Parse(time.RFC3339Nano, until); err != nil {
				return nil, err
			}
		}
		if actual != "" {
			c.Actual = &sharedv1.Money{}
			if err := json.Unmarshal([]byte(actual), c.Actual); err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Convert changes an amount at the day's rate. An unknown rate is an error,
// never one to one.
func (g *Gate) Convert(ctx context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error) {
	if m.GetMicros() == 0 || m.GetCurrency() == currency {
		return Money(currency, m.GetMicros()), nil
	}
	if g.Rates == nil {
		return nil, fmt.Errorf("%w: %s to %s", ErrNoRate, m.Currency, currency)
	}
	converted, err := g.Rates.Convert(ctx, m, currency)
	if err != nil || converted.GetCurrency() != currency {
		return nil, errors.Join(fmt.Errorf("%w: %s to %s", ErrNoRate, m.Currency, currency), err)
	}
	return converted, nil
}

// Adds is what one new promise would add this month.
func (g *Gate) Adds(ctx context.Context, c Commitment, currency string) (*sharedv1.Money, error) {
	now := g.now()
	return g.Convert(ctx, c.In(MonthOf(now), now), currency)
}

func (g *Gate) total(ctx context.Context, rows []Commitment, now time.Time, month Month, currency string) (int64, error) {
	sums := map[string]int64{}
	for _, c := range rows {
		m := c.In(month, now)
		sums[m.Currency] += m.Micros
	}
	var total int64
	for from, micros := range sums {
		converted, err := g.Convert(ctx, Money(from, micros), currency)
		if err != nil {
			return 0, err
		}
		total += converted.Micros
	}
	return total, nil
}

// end is when this stops costing money, as far as is known now.
func (c Commitment) end(now, horizon time.Time) time.Time {
	switch {
	case c.Until.IsZero():
		return horizon
	case c.Open && c.Until.Before(now):
		return now
	}
	return c.Until
}

// Whole is what this costs up to its end. Without an end there is no such
// number.
func (c Commitment) Whole() *sharedv1.Money {
	if c.Until.IsZero() {
		return nil
	}
	return Money(c.Price.Currency, c.Price.Cost(c.From, c.Until))
}

// In is what this costs in one month, promised time included.
func (c Commitment) In(month Month, now time.Time) *sharedv1.Money {
	if c.Promised() {
		c.From = now
	}
	until := c.end(now, month.End)
	if c.Actual == nil {
		return Money(c.Price.Currency, c.Price.CostIn(c.From, until, month))
	}
	// The provider's figure covers the whole row. Share it out by our count.
	whole, part := c.Price.Cost(c.From, until), c.Price.CostIn(c.From, until, month)
	if whole == 0 || part == whole {
		if month.Contains(c.From) {
			return c.Actual
		}
		return Money(c.Actual.Currency, 0)
	}
	return Money(c.Actual.Currency, int64(float64(c.Actual.Micros)*float64(part)/float64(whole)))
}

// SoFar is what this has cost until now.
func (c Commitment) SoFar(now time.Time) *sharedv1.Money {
	if c.Promised() {
		return Money(c.Price.Currency, 0)
	}
	until := c.end(now, now)
	if until.After(now) {
		until = now
	}
	if c.Actual != nil && !c.Open {
		return c.Actual
	}
	if !until.After(c.From) {
		return Money(c.Price.Currency, 0)
	}
	return Money(c.Price.Currency, c.Price.Cost(c.From, until))
}

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func moneyJSON(m *sharedv1.Money) string {
	if m == nil {
		return ""
	}
	raw, _ := json.Marshal(struct {
		Currency string `json:"currency"`
		Micros   int64  `json:"micros"`
	}{m.Currency, m.Micros})
	return string(raw)
}
