package commerce

import (
	"context"
	"errors"
	"strings"
)

// FundingLedgerSinkConfig is non-secret, per-mode routing/account metadata for
// the domain-owned outbox. The worker still obtains its scoped credential from
// the runtime binding and checks that the stored endpoint matches it.
type FundingLedgerSinkConfig struct {
	AdapterID, BookID, LossAccountID, RefundAccountID, FeeAccountID string
}

func (c FundingLedgerSinkConfig) validate() error {
	if strings.TrimSpace(c.AdapterID) == "" || strings.TrimSpace(c.BookID) == "" || strings.TrimSpace(c.LossAccountID) == "" || strings.TrimSpace(c.RefundAccountID) == "" || strings.TrimSpace(c.FeeAccountID) == "" {
		return errors.New("funding Ledger sink configuration requires adapter, book, loss, refund, and fee accounts")
	}
	return nil
}

// EnsureFundingLedgerSink persists the configured mode's route in the
// commerce-owned store. It never overwrites an existing binding implicitly.
func EnsureFundingLedgerSink(ctx context.Context, db UsageStore, live bool, endpoint string, config FundingLedgerSinkConfig) error {
	if db == nil {
		return errors.New("funding Ledger sink store is unavailable")
	}
	if err := config.validate(); err != nil {
		return err
	}
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	if endpoint == "" {
		return errors.New("funding Ledger sink endpoint is required")
	}
	_, err := db.ExecContext(ctx, `INSERT INTO funding_ledger_sinks(livemode,endpoint,adapter_id,book_id,loss_account_id,refund_account_id,fee_account_id) VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT(livemode) DO NOTHING`, live, endpoint, strings.TrimSpace(config.AdapterID), strings.TrimSpace(config.BookID), strings.TrimSpace(config.LossAccountID), strings.TrimSpace(config.RefundAccountID), strings.TrimSpace(config.FeeAccountID))
	if err != nil {
		return err
	}
	var actual FundingLedgerSinkConfig
	var actualEndpoint string
	if err := db.QueryRowContext(ctx, `SELECT endpoint,adapter_id,book_id,loss_account_id,refund_account_id,fee_account_id FROM funding_ledger_sinks WHERE livemode=$1`, live).Scan(&actualEndpoint, &actual.AdapterID, &actual.BookID, &actual.LossAccountID, &actual.RefundAccountID, &actual.FeeAccountID); err != nil {
		return err
	}
	if strings.TrimRight(strings.TrimSpace(actualEndpoint), "/") != endpoint || actual != config {
		return errors.New("funding Ledger sink configuration conflicts with the durable mode binding")
	}
	return nil
}
