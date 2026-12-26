package rates_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/rates"

	_ "modernc.org/sqlite"
)

var _ limit.Rates = (*rates.Store)(nil)

const friday = `<?xml version="1.0" encoding="UTF-8"?>
<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref"><gesmes:subject>Reference rates</gesmes:subject><gesmes:Sender><gesmes:name>European Central Bank</gesmes:name></gesmes:Sender>
<Cube><Cube time="2026-11-06"><Cube currency="USD" rate="1.2500"/><Cube currency="GBP" rate="0.80000"/></Cube><Cube time="2026-11-05"><Cube currency="USD" rate="1.0000"/></Cube></Cube></gesmes:Envelope>`

func TestADayHasItsOwnRateOrNone(t *testing.T) {
	ctx := context.Background()
	body := friday
	bank := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(body)) }))
	defer bank.Close()
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "rates.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(rates.Schema()); err != nil {
		t.Fatal(err)
	}
	day := func(d int) time.Time { return time.Date(2026, 11, d, 12, 0, 0, 0, time.UTC) }
	store := &rates.Store{DB: db, URL: bank.URL, Now: func() time.Time { return day(8) }}
	if err := store.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		day      int
		from, to string
		want     string
	}{
		{5, "EUR", "USD", "1.0000"}, {6, "EUR", "USD", "1.2500"},
		{8, "EUR", "USD", "1.2500"}, // Sunday carries Friday's.
		{6, "GBP", "USD", "1.5625"}, {4, "USD", "USD", "1.0000"},
		{4, "EUR", "USD", ""}, {20, "EUR", "USD", ""}, {6, "EUR", "XYZ", ""},
	} {
		rate, err := store.On(ctx, day(c.day), c.from, c.to)
		if c.want == "" {
			if !errors.Is(err, rates.ErrUnknown) {
				t.Errorf("%+v: %v, %v", c, rate, err)
			}
			continue
		}
		if err != nil || rate.FloatString(4) != c.want {
			t.Errorf("%+v: %v, %v", c, rate, err)
		}
	}
	if m, err := store.Convert(ctx, limit.Money("EUR", 4_990_000), "USD"); err != nil || m.Micros != 6_237_500 || m.Currency != "USD" {
		t.Errorf("%v %v", m, err)
	}

	body = `<Envelope><Cube><Cube time="2026-11-06"><Cube currency="USD" rate="9"/></Cube></Cube></Envelope>`
	if err := store.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if rate, _ := store.On(ctx, day(6), "EUR", "USD"); rate.FloatString(2) != "1.25" {
		t.Errorf("a past day changed to %v", rate)
	}
	for _, broken := range []string{"", "<html>down</html>", `<Envelope><Cube><Cube time="2026-11-07"><Cube currency="USD" rate="-1"/></Cube></Cube></Envelope>`} {
		body = broken
		if store.Refresh(ctx) == nil {
			t.Errorf("accepted %q", broken)
		}
	}
}
