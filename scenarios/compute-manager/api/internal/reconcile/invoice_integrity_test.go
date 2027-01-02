package reconcile

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func integrityInvoice(id string, amount int64) InvoiceLine {
	return InvoiceLine{Provider: "digitalocean", InvoiceID: "fixture-invoice", LineID: id, ProviderInstanceID: "provider-vm-fixture", AmountMinor: amount, Currency: "USD", Provenance: "Fixture", OccurredAt: time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC), RangeFrom: fixtureInvoiceRangeFrom, RangeTo: fixtureInvoiceRangeTo}
}

func TestInvoiceRechecksEveryApprovedFactBeforePosting(t *testing.T) {
	for name, statement := range map[string]string{
		"owner":                       "UPDATE rentals SET owner=''",
		"purchase":                    "UPDATE rentals SET request_key='other'",
		"released hold":               "UPDATE reservations SET state='released'",
		"revoked approval":            "UPDATE spend_admissions SET decision='refused'",
		"funding mismatch":            "UPDATE spend_admissions SET cap_currency='EUR'",
		"closed without verified end": "UPDATE rentals SET state='ended'",
		"open with old end":           "UPDATE rentals SET ended_at='2026-11-24T00:00:00Z'",
		"wrong shape":                 "UPDATE rentals SET size='another'",
		"unrelated interval":          "UPDATE rentals SET created_at='2026-12-01T00:00:00Z'",
		"amount":                      "UPDATE invoice_reconciliation_receipts SET amount_minor=-1800",
		"range":                       "UPDATE invoice_reconciliation_receipts SET range_to='2028-12-01T00:00:00Z'",
		"destination":                 "UPDATE invoice_reconciliation_receipts SET ledger_account_id='another'",
		"reservation":                 "UPDATE invoice_reconciliation_receipts SET reservation_id='another'",
		"source":                      "UPDATE invoice_reconciliation_receipts SET provider_instance_id='another'",
		"receipt":                     "DELETE FROM invoice_confirmation_receipts",
		"actor":                       "UPDATE invoice_reconciliation_receipts SET confirmation_actor='another'",
	} {
		t.Run(name, func(t *testing.T) {
			ledger := &fixtureInvoiceLedger{}
			r := InvoiceReconciler{DB: invoiceFixtureDB(t), Ledger: ledger, Destination: fixtureInvoiceDestination}
			id, err := r.RecordFixtureOrSource(t.Context(), integrityInvoice("original", -1250))
			require.NoError(t, err)
			approveInvoiceFixture(t, r.DB, id, "ask-original")
			_, err = r.DB.Exec(statement)
			require.NoError(t, err)
			_, err = r.ConfirmAndPost(t.Context(), id)
			require.Error(t, err)
			require.Zero(t, ledger.posts)
		})
	}
}

func TestInvoiceCorrectionRequiresOneBoundOriginal(t *testing.T) {
	ledger := &fixtureInvoiceLedger{}
	r := InvoiceReconciler{DB: invoiceFixtureDB(t), Ledger: ledger, Destination: fixtureInvoiceDestination}
	originalID, err := r.RecordFixtureOrSource(t.Context(), integrityInvoice("original", -1250))
	require.NoError(t, err)
	approveInvoiceFixture(t, r.DB, originalID, "ask-original")
	_, err = r.ConfirmAndPost(t.Context(), originalID)
	require.NoError(t, err)
	line := integrityInvoice("adjusted", -1100)
	correction, err := r.RecordCorrection(t.Context(), originalID, line)
	require.NoError(t, err)
	retry, err := r.RecordCorrection(t.Context(), originalID, line)
	require.NoError(t, err)
	require.Equal(t, correction, retry)
	_, err = r.RecordCorrection(t.Context(), originalID, integrityInvoice("competing", -800))
	require.Error(t, err)
	var count int
	require.NoError(t, r.DB.QueryRow("SELECT COUNT(*) FROM invoice_reconciliation_receipts").Scan(&count))
	require.Equal(t, 2, count)
	approveInvoiceFixture(t, r.DB, correction, "ask-correction")
	_, err = r.DB.Exec("UPDATE invoice_reconciliation_receipts SET ledger_posting_id='another-posting' WHERE external_id=?", originalID)
	require.NoError(t, err)
	_, err = r.ConfirmCorrectionAndPost(t.Context(), correction)
	require.Error(t, err)
	require.Equal(t, 1, ledger.posts)
	require.NoError(t, r.DB.QueryRow("SELECT COUNT(*) FROM invoice_reconciliation_receipts WHERE reversal_posting_id<>''").Scan(&count))
	require.Zero(t, count)
}

func TestInvoiceForAPersonsOwnRental(t *testing.T) {
	db := invoiceFixtureDB(t)
	r := InvoiceReconciler{DB: db, Destination: fixtureInvoiceDestination}
	// It has no quote and holds no credit. Its first server was parked since.
	_, err := db.Exec(`UPDATE rentals SET purpose='person',request_key='mine',reservation_id='',server_id='second';
		INSERT INTO rental_resources(rental_id,kind,provider_resource_id,created_at) VALUES('instance-fixture','server','provider-vm-fixture','2026-11-23T00:00:00Z')`)
	require.NoError(t, err)
	euros := integrityInvoice("euros", -1250)
	euros.Currency = "EUR"
	_, err = r.RecordFixtureOrSource(t.Context(), euros)
	require.ErrorIs(t, err, ErrInvoiceUnmatched)
	_, err = r.RecordFixtureOrSource(t.Context(), integrityInvoice("mine", -1250))
	require.NoError(t, err)

	recorded, err := (&Service{DB: db}).Recorded(t.Context(), fixtureInvoiceRangeFrom, fixtureInvoiceRangeTo)
	require.NoError(t, err)
	require.Len(t, recorded["digitalocean"], 1)
	require.Equal(t, int64(12_500_000), recorded["digitalocean"][0].Amount.Micros)
	_, err = db.Exec(`UPDATE invoice_reconciliation_receipts SET state='declined'`)
	require.NoError(t, err)
	recorded, err = (&Service{DB: db}).Recorded(t.Context(), fixtureInvoiceRangeFrom, fixtureInvoiceRangeTo)
	require.NoError(t, err)
	require.Empty(t, recorded, "a declined line is no cost")
}

func TestInvoiceScopeRequiresAnOverlappingOwnedInterval(t *testing.T) {
	db := invoiceFixtureDB(t)
	r := InvoiceReconciler{DB: db, Destination: fixtureInvoiceDestination}
	start := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	end := start.Add(62 * time.Minute)
	_, err := db.Exec("UPDATE rentals SET state='ended',ends_at=?,ended_at=?", start.Add(time.Hour).Format(time.RFC3339Nano), end.Format(time.RFC3339Nano))
	require.NoError(t, err)
	for _, tc := range []struct {
		id       string
		from, to time.Time
		admit    bool
	}{
		{"before", start.Add(-time.Hour), start, false},
		{"after", end, end.Add(time.Hour), false},
		{"first instant", start, start.Add(time.Nanosecond), true},
		{"late provider cost", end.Add(-time.Minute), end, true},
		{"month", fixtureInvoiceRangeFrom, fixtureInvoiceRangeTo, true},
	} {
		t.Run(tc.id, func(t *testing.T) {
			line := integrityInvoice(tc.id, -2)
			line.RangeFrom, line.RangeTo = tc.from, tc.to
			id, err := r.RecordFixtureOrSource(t.Context(), line)
			if tc.admit {
				require.NoError(t, err)
				require.NotEmpty(t, id)
			} else {
				require.ErrorIs(t, err, ErrInvoiceUnmatched)
				require.Empty(t, id)
			}
		})
	}
}
