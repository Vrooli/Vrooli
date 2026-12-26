package commerce

import (
	"context"
	"errors"
	"net/http"
	"strings"

	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
)

// MoneyLedgerPY1TestServiceWriter is restricted to positive, test-only Stripe
// Checkout captures and a loopback Money Ledger test endpoint.
type MoneyLedgerPY1TestServiceWriter struct {
	writer *MoneyLedgerTestServiceWriter
}

func NewMoneyLedgerPY1TestServiceWriter(endpoint string, tokens MoneyLedgerServiceOrderTokenSource, client *http.Client) (*MoneyLedgerPY1TestServiceWriter, error) {
	writer, err := NewMoneyLedgerTestServiceWriter(endpoint, tokens, client)
	if err != nil {
		return nil, err
	}
	return &MoneyLedgerPY1TestServiceWriter{writer: writer}, nil
}

func (w *MoneyLedgerPY1TestServiceWriter) IngestSandboxCapture(ctx context.Context, event *sharedpb.MoneyEvent) (ServiceOrderLedgerReceipt, error) {
	if w == nil || w.writer == nil {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger PY1 test writer is unavailable")
	}
	checkout := event != nil && strings.HasPrefix(event.GetExternalId(), "lpbs-py1-checkout:cs_test_") && event.GetCategory() == "test.py1.stripe_checkout" && strings.HasPrefix(event.GetDescription(), "PY1 test Checkout cs_test_")
	invoice := event != nil && strings.HasPrefix(event.GetExternalId(), "lpbs-py1-invoice:in_") && event.GetCategory() == "test.py1.stripe_subscription_invoice" && strings.HasPrefix(event.GetDescription(), "PY1 test subscription invoice in_")
	if event == nil || (!checkout && !invoice) || event.GetAmountMinor() <= 0 || event.GetCurrency() != "USD" || event.Basis != sharedpb.Basis_BASIS_DERIVED {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger PY1 test writer accepts only positive USD Stripe test Checkout or subscription invoices")
	}
	return w.writer.ingestSandboxEvent(ctx, event)
}
