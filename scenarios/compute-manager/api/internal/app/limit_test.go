package app

import (
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/modules"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
)

// The ceiling gates what this manager starts. A server a person started by
// hand is reported as the account's own cost, and never counted: it is not the
// manager's to hold back. After a disconnect nothing in it can be seen, so it
// stops being reported then.
func TestTheCeilingCountsOnlyWhatThisManagerStarted(t *testing.T) {
	db := databasetest.NewSQLite(t)
	if err := database.EnsureSchemas(t.Context(), db, modules.AllSchemas()...); err != nil {
		t.Fatal(err)
	}
	do := func(query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	month := limit.MonthOf(time.Now())
	stamp := func(at time.Time) string { return at.UTC().Format(time.RFC3339Nano) }
	server := func(id, currency string, micros int64) {
		do(`INSERT INTO provider_found(provider_id,kind,resource_id,monthly_currency,monthly_micros,first_seen_at,last_seen_at) VALUES('hetzner','server',?,?,?,?,?)`, id, currency, micros, stamp(month.Start), stamp(month.Start))
	}
	server("1", "EUR", 5_000_000)
	server("2", "", 0) // No price is known.
	gate := &limit.Gate{DB: db, Elsewhere: elsewhere}
	if err := gate.SetLimit(t.Context(), limit.Money("EUR", 50_000_000), "me"); err != nil {
		t.Fatal(err)
	}
	// One connection: reading anywhere but inside the transaction would hang.
	whole := func() limit.Check {
		t.Helper()
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		check, err := gate.Weigh(t.Context(), tx, limit.Edit{})
		if err != nil {
			t.Fatal(err)
		}
		return check
	}
	// Nothing this manager started, and the account still costs money.
	if got := whole(); got.Due.Micros != 0 || got.Account == nil || got.Account.Micros < 4_500_000 || got.Account.Micros > 5_000_000 {
		t.Fatalf("a person's own server was counted against the ceiling: due %v, account %v", got.Due, got.Account)
	}
	// A rental this manager started counts.
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := gate.Record(t.Context(), tx, limit.Edit{Put: []limit.Commitment{{ID: "ours", RentalID: "r",
		Price: limit.Price{Currency: "EUR", MonthlyMicros: 1_000_000, Shared: true}, From: month.Start}}}); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := whole(); got.Due.Micros != 1_000_000 || got.OverBy != nil {
		t.Fatalf("what this manager started is not counted: %v", got)
	}
	// A disconnected account stops being reported, so its cost stops counting.
	do(`INSERT INTO provider_accounts(provider_id,permission,checked_at,changed_at) VALUES('hetzner',1,?,?)`, stamp(month.Start), stamp(month.Start.Add(24*time.Hour)))
	cut := whole()
	if cut.Account == nil || cut.Account.Micros >= 4_500_000 || cut.Account.Micros <= 1_000_000 {
		t.Fatalf("a disconnected account is still reported whole: %v", cut.Account)
	}
	if cut.Due.Micros != 1_000_000 {
		t.Fatalf("the ceiling changed when an account was disconnected: %v", cut.Due)
	}
}
