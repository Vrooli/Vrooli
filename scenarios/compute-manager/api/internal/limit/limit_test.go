package limit

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/shared"
	_ "modernc.org/sqlite"
)

var noon = time.Date(2026, time.March, 10, 12, 0, 0, 0, time.Local)

func gate(t *testing.T, limit *sharedv1.Money) *Gate {
	t.Helper()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "limit.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(Schema()); err != nil {
		t.Fatal(err)
	}
	g := &Gate{DB: db, Now: func() time.Time { return noon }}
	if limit != nil {
		if err := g.SetLimit(t.Context(), limit, "me"); err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func put(t *testing.T, g *Gate, c ...Commitment) {
	t.Helper()
	tx, err := g.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := g.Record(t.Context(), tx, Edit{Put: c}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func hourly(currency string, micros int64) Price {
	return Price{Currency: currency, HourlyMicros: micros, Unit: time.Hour, Minimum: time.Hour}
}

func due(t *testing.T, g *Gate) int64 {
	t.Helper()
	check, err := g.Due(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return check.Due.Micros
}

func TestWhatAMonthCounts(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	start, end := MonthOf(noon).Start, MonthOf(noon).End
	const cent = 10_000
	for name, tc := range map[string]struct {
		c    Commitment
		want int64
	}{
		"a part of an hour is a whole one":     {Commitment{Price: hourly("USD", cent), From: noon, Until: noon.Add(61 * time.Minute)}, 2 * cent},
		"the minimum is owed":                  {Commitment{Price: hourly("USD", cent), From: noon, Until: noon.Add(time.Minute)}, cent},
		"last month's part is left out":        {Commitment{Price: hourly("USD", cent), From: start.Add(-5 * time.Hour), Until: start.Add(3 * time.Hour)}, 3 * cent},
		"next month's part is left out":        {Commitment{Price: hourly("USD", cent), From: end.Add(-2 * time.Hour), Until: end.Add(9 * time.Hour)}, 2 * cent},
		"no end counts to month end":           {Commitment{Price: hourly("USD", cent), From: end.Add(-10 * time.Hour)}, 10 * cent},
		"never above the monthly price":        {Commitment{Price: Price{Currency: "USD", HourlyMicros: cent, MonthlyMicros: 50 * cent, Unit: time.Hour}, From: noon}, 50 * cent},
		"an unconfirmed end keeps costing":     {Commitment{Price: hourly("USD", cent), From: noon.Add(-10 * time.Hour), Until: noon.Add(-4 * time.Hour), Open: true}, 10 * cent},
		"a confirmed end does not":             {Commitment{Price: hourly("USD", cent), From: noon.Add(-10 * time.Hour), Until: noon.Add(-4 * time.Hour)}, 6 * cent},
		"the provider's own figure wins":       {Commitment{Price: hourly("USD", cent), From: noon.Add(-10 * time.Hour), Until: noon.Add(-4 * time.Hour), Actual: Money("USD", 7)}, 7},
		"storage costs its share of the month": {Commitment{Price: Price{Currency: "USD", MonthlyMicros: 100 * cent, Shared: true}, From: start, Until: start.Add(end.Sub(start) / 4)}, 25 * cent},
		"storage for a month is the month":     {Commitment{Price: Price{Currency: "USD", MonthlyMicros: 100 * cent, Shared: true}, From: start}, 100 * cent},
		"free is free":                         {Commitment{Price: Price{Currency: "USD", Free: true}, From: noon}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			g := gate(t, nil)
			tc.c.ID, tc.c.RentalID = "c", "r"
			put(t, g, tc.c)
			if got := due(t, g); got != tc.want {
				t.Fatalf("counts %d, want %d", got, tc.want)
			}
		})
	}
}

// What is agreed to and has not begun takes room for the rest of the month, and
// nobody has paid anything for it.
func TestAPromiseTakesRoomAndIsNotSpent(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	month := MonthOf(noon)
	g := gate(t, nil)
	price := Price{Currency: "USD", MonthlyMicros: 31_000_000, Shared: true}
	put(t, g, Commitment{ID: "image", RentalID: "r", Price: price, Open: true},
		Commitment{ID: "server", RentalID: "r", Price: hourly("USD", 10_000), From: noon, Until: noon.Add(time.Hour), Open: true})
	if got, want := due(t, g), price.Cost(noon, month.End)+10_000; got != want {
		t.Errorf("counts %d, want %d", got, want)
	}
	rows, err := g.Of(t.Context(), g.DB, "r")
	if err != nil || len(rows) != 2 || rows[0].ID != "server" || !rows[1].Promised() {
		t.Fatalf("what has begun comes first: %+v, %v", rows, err)
	}
	if spent := rows[1].SoFar(noon.Add(72 * time.Hour)); spent.Micros != 0 {
		t.Errorf("%d is spent on it", spent.Micros)
	}
	tx, err := g.DB.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := g.Record(t.Context(), tx, Edit{Put: []Commitment{{ID: "odd", Price: price, Until: noon}}}); err == nil {
		t.Error("something ended that never began")
	}
}

type rate float64

func (r rate) Convert(_ context.Context, m *sharedv1.Money, currency string) (*sharedv1.Money, error) {
	if r == 0 {
		return nil, errors.New("offline")
	}
	return Money(currency, int64(float64(m.Micros)*float64(r))), nil
}

func TestOtherCurrenciesCountAtTheDaysRateOrNotAtAll(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	g := gate(t, Money("USD", 1_000_000))
	put(t, g, Commitment{ID: "c", Price: hourly("EUR", 100_000), From: noon, Until: noon.Add(5 * time.Hour)})
	if _, err := g.Due(t.Context()); !errors.Is(err, ErrNoRate) {
		t.Fatalf("got %v, want an unknown rate to be an error", err)
	}
	g.Rates = rate(0)
	if _, err := g.Due(t.Context()); !errors.Is(err, ErrNoRate) {
		t.Fatalf("got %v", err)
	}
	g.Rates = rate(1.2)
	if got := due(t, g); got != 600_000 {
		t.Fatalf("counts %d", got)
	}
}

func TestWhatFitsAndWhatNeedsNoRoom(t *testing.T) {
	g := gate(t, nil)
	five := Commitment{ID: "a", Price: hourly("USD", 100_000), From: noon, Until: noon.Add(5 * time.Hour)}
	weigh := func(e Edit) error {
		check, err := g.Weigh(t.Context(), g.DB, e)
		if err != nil {
			t.Fatal(err)
		}
		return check.Refusal()
	}
	if err := weigh(Edit{Put: []Commitment{five}}); !errors.Is(err, ErrNoLimit) {
		t.Fatalf("got %v", err)
	}
	if err := g.SetLimit(t.Context(), Money("USD", 500_000), "me"); err != nil {
		t.Fatal(err)
	}
	if err := weigh(Edit{Put: []Commitment{five}}); err != nil {
		t.Fatalf("exactly the limit fits: %v", err)
	}
	put(t, g, five)
	longer, shorter := five, five
	longer.Until, shorter.Until = five.Until.Add(time.Second), five.Until.Add(-2*time.Hour)
	if err := weigh(Edit{Put: []Commitment{longer}}); !errors.Is(err, ErrOver) {
		t.Fatalf("got %v", err)
	}
	if err := g.SetLimit(t.Context(), Money("USD", 1), "me"); err != nil {
		t.Fatal(err)
	}
	for _, e := range []Edit{{Put: []Commitment{shorter}}, {Drop: []string{"a"}}} {
		if err := weigh(e); err != nil {
			t.Fatalf("spending less needs no room: %v", err)
		}
	}
	other := five
	other.ID = "b"
	other.Until = noon.Add(4 * time.Hour)
	if err := weigh(Edit{Put: []Commitment{other}, Drop: []string{"a"}}); err != nil {
		t.Fatalf("a cheaper swap needs no room: %v", err)
	}
}

// A yes may be for money of a later month, and that month has the same limit.
func TestWhatIsAgreedForALaterMonthMustFitThatMonth(t *testing.T) { // [REQ:COMPUTEM-P0-008]
	g := gate(t, Money("USD", 1_000_000))
	next := MonthOf(noon).Next()
	night := func(id string, micros int64) Commitment {
		at := next.Start.Add(48 * time.Hour)
		return Commitment{ID: id, Price: Price{Currency: "USD", OnceMicros: micros}, From: at, Until: at.Add(time.Second)}
	}
	put(t, g, night("agreed", 600_000))
	fits, err := g.Weigh(t.Context(), g.DB, Edit{Put: []Commitment{night("small", 400_000)}})
	if err != nil || fits.Refusal() != nil || fits.Adds.GetMicros() != 0 {
		t.Fatalf("it fits next month: %+v, %v", fits, err)
	}
	over, err := g.Weigh(t.Context(), g.DB, Edit{Put: []Commitment{night("big", 500_000)}})
	if err != nil {
		t.Fatal(err)
	}
	if !errors.Is(over.Refusal(), ErrOver) || over.Month != next || over.Due.GetMicros() != 600_000 || over.Adds.GetMicros() != 500_000 || over.OverBy.GetMicros() != 100_000 {
		t.Fatalf("it does not fit next month: %+v", over)
	}
	// Making next month cheaper never needs room.
	less, err := g.Weigh(t.Context(), g.DB, Edit{Put: []Commitment{night("agreed", 100_000)}})
	if err != nil || less.Refusal() != nil {
		t.Fatalf("less is always allowed: %+v, %v", less, err)
	}
}
