package app

import (
	"context"
	"log/slog"
	"net/http"

	invoiceH "compute-manager/handlers/invoice"
	"compute-manager/internal/accounts"
	"compute-manager/internal/module"
	"compute-manager/internal/reconcile"

	"github.com/vrooli/api-core/askreader"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
)

// invoices serves provider bills. Without a chosen book in Money Ledger they
// are read and approved, and never posted.
func (a *App) invoices() (module.Module, error) {
	db, cfg := a.Host.DB.Primary(), a.Host.Config
	bills := reconcile.InvoiceReconciler{DB: db}
	if cfg.MoneyLedgerBookID != "" && cfg.MoneyLedgerAccountID != "" {
		bills.Destination = reconcile.InvoiceDestination{BookID: cfg.MoneyLedgerBookID, AccountID: cfg.MoneyLedgerAccountID}
		base := cfg.MoneyLedgerBaseURL
		if base == "" {
			base, _ = a.Host.Resolve(context.Background(), "money-ledger")
		}
		if base != "" {
			ledger, err := reconcile.NewConnectInvoiceLedger(base, cfg.MoneyLedgerBookID, cfg.MoneyLedgerAccountID, http.DefaultClient, reconcile.InvoiceWriterTokenSource(reconcile.NewInvoiceWriterTokens()))
			if err != nil {
				slog.Warn("provider bills cannot be posted to Money Ledger", "error", err)
			} else {
				bills.Ledger = ledger
			}
		}
	}
	return invoiceH.NewModule(db, bills, a.Host.Publisher)
}

func webhookSecret(authority *credentialauthority.Authority) string {
	secret, err := accounts.ResolveWebhookSecret(authority)
	if err != nil {
		slog.Warn("answers from the phone cannot be taken in", "error", err)
		return ""
	}
	return secret
}

// answers takes in what a person answered on their phone.
func (a *App) answers(mux mounter) {
	if a.Host.WebhookSecret == "" {
		return
	}
	db := a.Host.DB.Primary()
	reader := askreader.NewReader(scenario, func(ctx context.Context) (string, error) {
		return a.Host.Credentials.Resolve(ctx, askreader.CredentialIdentity(scenario), askreader.CredentialField)
	})
	mux.Handle(accounts.DecisionWebhookPath, accounts.DecisionWebhook(a.Host.WebhookSecret, reader, accounts.NewRepository(db), reconcile.InvoiceApprovalEffect{DB: db, Reader: reader}))
}
