//go:build lpbs_rehearsal

package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/commerce"
)

func configurePS2ServiceOrders(s *Server) error {
	if strings.TrimSpace(os.Getenv("LPBS_SERVICE_ORDER_TEST_MODE")) != "1" {
		return nil
	}
	if err := validateRehearsalEnvironment(); err != nil {
		return err
	}
	offerURL := strings.TrimSpace(os.Getenv("OFFER_DESK_API_URL"))
	treasuryURL := strings.TrimSpace(os.Getenv("TREASURY_API_URL"))
	authenticatorURL := strings.TrimSpace(os.Getenv("SCENARIO_AUTHENTICATOR_API_URL"))
	moneyLedgerURL := strings.TrimSpace(os.Getenv("MONEY_LEDGER_API_URL"))
	deliveryDir := strings.TrimSpace(os.Getenv("LPBS_REHEARSAL_DELIVERY_DIR"))
	deviceURL := strings.TrimSpace(os.Getenv("LPBS_TEST_DEVICE_CONTROL_URL"))
	adapterID := strings.TrimSpace(os.Getenv("LPBS_TEST_SERVICE_ORDER_ADAPTER_ID"))
	bookID := strings.TrimSpace(os.Getenv("LPBS_TEST_SERVICE_ORDER_BOOK_ID"))
	revenueAccountID := strings.TrimSpace(os.Getenv("LPBS_TEST_SERVICE_ORDER_REVENUE_ACCOUNT_ID"))
	if offerURL == "" || treasuryURL == "" || authenticatorURL == "" || (deliveryDir == "" && deviceURL == "") || (deliveryDir != "" && !filepath.IsAbs(deliveryDir)) {
		return errors.New("PS2 rehearsal requires Offer Desk, Treasury, Scenario Authenticator, and either a Device Control origin or an absolute delivery directory")
	}
	for _, origin := range []string{offerURL, treasuryURL, authenticatorURL, moneyLedgerURL, deviceURL} {
		if origin != "" && !localRehearsalOrigin(origin) {
			return errors.New("PS2 rehearsal service URLs must be numeric loopback origins")
		}
	}
	ledgerConfigured := moneyLedgerURL != "" || adapterID != "" || bookID != "" || revenueAccountID != ""
	if ledgerConfigured && (moneyLedgerURL == "" || adapterID == "" || bookID == "" || revenueAccountID == "") {
		return errors.New("PS2 rehearsal Money Ledger service URL and test routing must be configured together")
	}
	offers, err := servicequote.NewClient(offerURL, &http.Client{Timeout: 5 * time.Second})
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
	var results serviceorders.ResultReader
	var bindings []commerce.ServiceOrderBinding
	if deliveryDir != "" {
		verifier, err := serviceorders.NewRehearsalFileVerifier(deliveryDir)
		if err != nil {
			return fmt.Errorf("configure PS2 delivery verifier: %w", err)
		}
		results = verifier
		bindings = append(bindings, commerce.CompanyMarketScanBinding(verifier, strings.TrimSpace(os.Getenv("LPBS_TEST_MARKET_SCAN_PRIVATE_RESULT")) == "1"))
	}
	if deviceURL != "" {
		const source = "landing-page-business-suite"
		client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		exchange := servicetoken.AuthenticatorExchanger(client, func(context.Context) (string, error) { return authenticatorURL, nil })
		tokens := checkoutauth.Role.NewTokens(source,
			rehearsalCredential(checkoutauth.Role.CredentialIdentity(source), checkoutauth.Role.Scope),
			servicetoken.WithExchanger(exchange))
		website, err := commerce.NewDedicatedWebsiteVerification(deviceURL, tokens, []byte(os.Getenv("LPBS_TEST_DEVICE_CONTROL_CERT_PEM")))
		if err != nil {
			return fmt.Errorf("configure Device Control verification: %w", err)
		}
		bindings = append(bindings, website.Binding())
	}
	runtime, err := commerce.NewServiceOrderSandbox(commerce.ServiceOrderSandboxOptions{
		Bindings:         bindings,
		Challenges:       orderClient,
		DB:               s.routedDB,
		Provider:         providers,
		Ledger:           ledger,
		TreasuryReceipts: receipts,
		LedgerTarget:     ledgerTarget,
	})
	if err != nil {
		return fmt.Errorf("configure durable PS2 service-order runtime: %w", err)
	}
	handler, err := serviceorders.NewHandler(serviceorders.Dependencies{Runtime: runtime, Offers: offers, Results: results, TestMode: true})
	if err != nil {
		return fmt.Errorf("configure PS2 service-order transport: %w", err)
	}
	if dir := strings.TrimSpace(os.Getenv("LPBS_VERIFICATION_PAGE_DIR")); dir != "" {
		if !filepath.IsAbs(dir) {
			return errors.New("LPBS_VERIFICATION_PAGE_DIR must be an absolute trusted directory")
		}
		if err := handler.RegisterVerificationPages(s.router, dir); err != nil {
			return fmt.Errorf("configure verification rehearsal pages: %w", err)
		}
	}
	if deviceURL != "" {
		if err := handler.RegisterVerificationOperations(s.router, s.requireAdmin, s.requireAdminStepUp); err != nil {
			return err
		}
		s.sweepVerifications = runtime.SweepVerificationEvidence
	}
	s.serviceOrderHTTP = handler
	return nil
}

func rehearsalServicePrincipalCredential(name string) servicetoken.CredentialSource {
	scope := map[string]string{"treasury-x402-order": "treasury:x402-authorize", "treasury-x402-receipt": "treasury:x402-receipt-read", "money-ledger": "money-ledger:write"}[name]
	return rehearsalCredential("scenario-authenticator/service-principal/landing-page-business-suite/"+name, scope)
}

func rehearsalCredential(address, scope string) servicetoken.CredentialSource {
	return func(context.Context) (string, error) {
		authority, err := openLPBSRehearsalAuthority()
		if err != nil {
			return "", fmt.Errorf("open isolated rehearsal credential authority: %w", err)
		}
		identity, err := credentialauthority.ParseIdentity(address)
		if err != nil {
			return "", fmt.Errorf("parse rehearsal service-principal identity: %w", err)
		}
		binding, err := administration.ResolveBoundCredentialFromAuthority(authority, identity, "credential", scope)
		if err != nil {
			return "", fmt.Errorf("resolve scoped rehearsal service credential: %w", err)
		}
		return binding.Value, nil
	}
}

func localRehearsalOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") &&
		net.ParseIP(u.Hostname()).IsLoopback() && u.User == nil &&
		(u.Path == "" || u.Path == "/") && u.RawQuery == "" && !u.ForceQuery && u.Fragment == ""
}
