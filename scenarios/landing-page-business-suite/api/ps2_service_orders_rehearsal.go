//go:build lpbs_rehearsal

package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/commerce"
)

func configurePS2ServiceOrders(s *Server) error {
	if strings.TrimSpace(os.Getenv("LPBS_SERVICE_ORDER_TEST_MODE")) != "1" {
		return nil
	}
	if isProductionEnvironment() {
		return errors.New("PS2 test service-order routes cannot be enabled in a production environment")
	}
	offerURL := strings.TrimSpace(os.Getenv("OFFER_DESK_API_URL"))
	treasuryURL := strings.TrimSpace(os.Getenv("TREASURY_API_URL"))
	authenticatorURL := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL"))
	moneyLedgerURL := strings.TrimSpace(os.Getenv("MONEY_LEDGER_API_URL"))
	deliveryDir := strings.TrimSpace(os.Getenv("LPBS_REHEARSAL_DELIVERY_DIR"))
	adapterID := strings.TrimSpace(os.Getenv("LPBS_TEST_SERVICE_ORDER_ADAPTER_ID"))
	bookID := strings.TrimSpace(os.Getenv("LPBS_TEST_SERVICE_ORDER_BOOK_ID"))
	revenueAccountID := strings.TrimSpace(os.Getenv("LPBS_TEST_SERVICE_ORDER_REVENUE_ACCOUNT_ID"))
	if offerURL == "" || treasuryURL == "" || authenticatorURL == "" || !filepath.IsAbs(deliveryDir) {
		return errors.New("PS2 rehearsal requires Offer Desk, Treasury, Scenario Authenticator, and absolute delivery-directory settings")
	}
	ledgerConfigured := moneyLedgerURL != "" || adapterID != "" || bookID != "" || revenueAccountID != ""
	if ledgerConfigured && (moneyLedgerURL == "" || adapterID == "" || bookID == "" || revenueAccountID == "") {
		return errors.New("PS2 rehearsal Money Ledger service URL and test routing must be configured together")
	}
	offers, err := commerce.NewOfferDeskServiceOrderSource(offerURL, &http.Client{Timeout: 5 * time.Second})
	if err != nil {
		return fmt.Errorf("configure canonical Offer Desk source: %w", err)
	}
	orderTokens := commerce.NewTreasuryX402OrderTokens(rehearsalServicePrincipalCredential("treasury-x402-order"), authenticatorURL, nil)
	orderClient, err := commerce.NewTreasuryX402HTTPClient(treasuryURL, orderTokens, nil)
	if err != nil {
		return fmt.Errorf("configure Treasury order client: %w", err)
	}
	provider, err := commerce.NewTreasuryX402ServiceOrderProvider(orderClient)
	if err != nil {
		return fmt.Errorf("configure Treasury test provider: %w", err)
	}
	localProvider := commerce.NewLocalTestServiceOrderProvider()
	providers, err := commerce.NewServiceOrderProviderRouter(localProvider, provider)
	if err != nil {
		return fmt.Errorf("configure service-order provider router: %w", err)
	}
	receiptTokens := commerce.NewTreasuryX402ReceiptTokens(rehearsalServicePrincipalCredential("treasury-x402-receipt"), authenticatorURL, nil)
	receipts, err := commerce.NewTreasuryX402ReceiptReader(treasuryURL, receiptTokens, nil)
	if err != nil {
		return fmt.Errorf("configure Treasury accepted-receipt reader: %w", err)
	}
	var ledger commerce.ServiceOrderLedgerWriter
	var ledgerTarget commerce.ServiceOrderLedgerTarget
	if ledgerConfigured {
		ledgerTokens := commerce.NewMoneyLedgerServiceOrderTokens(rehearsalServicePrincipalCredential("money-ledger"), authenticatorURL, nil)
		ledger, err = commerce.NewMoneyLedgerTestServiceWriter(moneyLedgerURL, ledgerTokens, nil)
		if err != nil {
			return fmt.Errorf("configure Money Ledger test writer: %w", err)
		}
		ledgerTarget = commerce.ServiceOrderLedgerTarget{
			FixtureID: "money-ledger-test-service:ps2-local-fork", AdapterID: adapterID,
			BookID: bookID, RevenueAccountID: revenueAccountID,
		}
	}
	verifier, err := serviceorders.NewRehearsalFileVerifier(deliveryDir)
	if err != nil {
		return fmt.Errorf("configure PS2 delivery verifier: %w", err)
	}
	runtime, err := commerce.NewServiceOrderSandbox(commerce.ServiceOrderSandboxOptions{
		DB:                      s.routedDB,
		Provider:                providers,
		Verifier:                verifier,
		Ledger:                  ledger,
		TreasuryReceipts:        receipts,
		LedgerTarget:            ledgerTarget,
		PrivateMarketScanResult: strings.TrimSpace(os.Getenv("LPBS_TEST_MARKET_SCAN_PRIVATE_RESULT")) == "1",
	})
	if err != nil {
		return fmt.Errorf("configure durable PS2 service-order runtime: %w", err)
	}
	handler, err := serviceorders.NewHandler(serviceorders.Dependencies{Runtime: runtime, Offers: offers, Results: verifier, TestMode: true})
	if err != nil {
		return fmt.Errorf("configure PS2 service-order transport: %w", err)
	}
	s.serviceOrderHTTP = handler
	return nil
}

func rehearsalServicePrincipalCredential(name string) servicetoken.CredentialSource {
	return func(context.Context) (string, error) {
		authority, err := openLPBSRehearsalAuthority()
		if err != nil {
			return "", fmt.Errorf("open isolated rehearsal credential authority: %w", err)
		}
		identity, err := credentialauthority.ParseIdentity("scenario-authenticator/service-principal/landing-page-business-suite/" + name)
		if err != nil {
			return "", fmt.Errorf("parse rehearsal service-principal identity: %w", err)
		}
		scope := map[string]string{"treasury-x402-order": "treasury:x402-authorize", "treasury-x402-receipt": "treasury:x402-receipt-read", "money-ledger": "money-ledger:write"}[name]
		binding, err := administration.ResolveBoundCredentialFromAuthority(authority, identity, "credential", scope)
		if err != nil {
			return "", fmt.Errorf("resolve scoped rehearsal service credential: %w", err)
		}
		return binding.Value, nil
	}
}
