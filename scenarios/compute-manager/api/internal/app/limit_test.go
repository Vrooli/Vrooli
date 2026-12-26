package app

import (
	"testing"
	"time"

	"compute-manager/internal/limit"
	"compute-manager/internal/modules"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/databasetest"
)

// The limit covers a connected account whole. After a disconnect nothing in it
// can be seen, so it counts until then.
func TestTheLimitReadsWhatIsInTheAccounts(t *testing.T) {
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
	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	whole, err := gate.Weigh(t.Context(), tx, limit.Edit{})
	if err != nil || whole.Due.Micros < 4_500_000 || whole.Due.Micros > 5_000_000 {
		t.Fatalf("%v is counted, %v", whole.Due, err)
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	do(`INSERT INTO provider_accounts(provider_id,permission,checked_at,changed_at) VALUES('hetzner',1,?,?)`, stamp(month.Start), stamp(month.Start.Add(24*time.Hour)))
	if cut, err := gate.Due(t.Context()); err != nil || cut.Due.Micros <= 0 || cut.Due.Micros > 500_000 {
		t.Fatalf("disconnected after a day, and %v is counted, %v", cut.Due, err)
	}
}
