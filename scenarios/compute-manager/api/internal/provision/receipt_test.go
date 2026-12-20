package provision

import (
	"compute-manager/internal/intent"
	"compute-manager/internal/provider"
	"context"
	"errors"
	"testing"
	"time"
)

func TestGetSpendReceiptReturnsPersistedQuoteAndCapDecision(t *testing.T) {
	db, service, _, now := newSQLiteAdmissionService(t)
	_, _, err := service.Create(t.Context(), intent.Request{IdempotencyKey: "request-key", RequestedBy: "tenant", Provider: "hetzner", Spec: provider.Spec{Region: "nbg1", Size: "cx23", Image: "ubuntu-24.04"}}, 60)
	if err != nil {
		t.Fatal(err)
	}
	// The price remains an approved quote even if the later intent failed.
	if _, err = db.Exec("UPDATE instance_intents SET state='refused'"); err != nil {
		t.Fatal(err)
	}
	receipt, err := service.GetSpendReceipt(context.Background(), "request-key")
	if err != nil {
		t.Fatal(err)
	}
	if receipt.Owner != "tenant" || receipt.Provider != "hetzner" || receipt.OfferID != "fixture-only-cx23-nbg1" || receipt.Size != "cx23" || !receipt.IPv4 || receipt.ServerMinor != 649 || receipt.IPv4Minor != 60 || receipt.MonthlyMinor != 709 || receipt.Currency != "USD" || receipt.TaxBasis != "pre-tax" || receipt.SourceURL == "" || receipt.SourceVersion != "fixture-only-2026-11-23" || receipt.CapMonthly != 709 || receipt.Decision != "approved" || receipt.RequestState != "refused" {
		t.Fatalf("receipt = %#v", receipt)
	}
	if !receipt.ObservedAt.Equal(now.Add(-time.Hour)) || !receipt.ExpiresAt.Equal(now.Add(time.Hour)) {
		t.Fatalf("receipt times = %s/%s", receipt.ObservedAt, receipt.ExpiresAt)
	}
	if _, err := service.GetSpendReceipt(context.Background(), "missing"); !errors.Is(err, ErrSpendReceiptNotFound) {
		t.Fatalf("missing receipt error = %v", err)
	}
	for _, mutation := range []string{
		"UPDATE spend_quotes SET size='other'",
		"UPDATE spend_quotes SET server_minor=648, ipv4_minor=61",
		"UPDATE spend_quotes SET expires_at='2030-01-01T00:00:00Z'",
		"UPDATE spend_admissions SET quote_id='unrelated'",
		"UPDATE spend_admissions SET decision='refused_over_cap'",
		"UPDATE spend_admissions SET cap_monthly_minor=708",
	} {
		if _, err := db.Exec("SAVEPOINT before_change"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(mutation); err != nil {
			t.Fatal(err)
		}
		if _, err := service.GetSpendReceipt(t.Context(), "request-key"); err == nil {
			t.Fatalf("changed receipt accepted after %q", mutation)
		}
		if _, err := db.Exec("ROLLBACK TO before_change; RELEASE before_change"); err != nil {
			t.Fatal(err)
		}
	}
}
