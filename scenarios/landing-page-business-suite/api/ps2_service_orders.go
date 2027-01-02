//go:build !lpbs_rehearsal

package main

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/servicetoken"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	checkoutauth "github.com/vrooli/vrooli/scenarios/device-control/verification/checkout"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/commerce"
)

// The ordinary binary is closed by default. It cannot mount the rehearsal
// provider, load a test credential, or upgrade the database on its own.
func configurePS2ServiceOrders(s *Server) error {
	if os.Getenv("LPBS_VERIFICATION_X402_ENABLED") != "1" {
		return nil
	}
	if !isProductionEnvironment() || os.Getenv("LPBS_SERVICE_ORDER_TEST_MODE") != "" || os.Getenv("LPBS_TEST_CREDENTIAL_FALLBACK") != "" || os.Getenv("LPBS_FIXTURE_MODE") == "true" {
		return errors.New("hosted verification requires a production seller without test overrides")
	}
	resource := resolvePublicBaseURL() + x402order.OrdersPath
	if !x402order.HostedResource(resource) {
		return errors.New("verification requires the exact public HTTPS order resource")
	}
	offerURL, treasuryURL, authURL := os.Getenv("OFFER_DESK_API_URL"), os.Getenv("TREASURY_API_URL"), os.Getenv("SCENARIO_AUTHENTICATOR_API_URL")
	for _, origin := range []string{offerURL, treasuryURL, authURL} {
		u, err := url.Parse(origin)
		if err != nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" || origin != "http://"+u.Host {
			return errors.New("hosted verification requires private numeric loopback HTTP service origins")
		}
	}
	client := &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	offers, err := servicequote.NewApprovedClient(offerURL, client)
	if err != nil {
		return err
	}
	const source = "landing-page-business-suite"
	const prefix = "scenario-authenticator/service-principal/" + source + "/"
	orderTokens := commerce.NewTreasuryX402OrderTokens(orderCredential(prefix+"treasury-x402-order", commerce.TreasuryX402AuthorizeScope), authURL, client)
	payments, err := commerce.NewTreasuryX402HTTPClient(treasuryURL, orderTokens, client)
	if err != nil {
		return err
	}
	receiptTokens := commerce.NewTreasuryX402ReceiptTokens(orderCredential(prefix+"treasury-x402-receipt", commerce.TreasuryX402ReceiptScope), authURL, client)
	receipts, err := commerce.NewTreasuryX402ReceiptReader(treasuryURL, receiptTokens, client)
	if err != nil {
		return err
	}
	exchange := servicetoken.AuthenticatorExchanger(client, func(context.Context) (string, error) { return authURL, nil })
	tokens := checkoutauth.Role.NewTokens(source, orderCredential(checkoutauth.Role.CredentialIdentity(source), checkoutauth.Role.Scope), servicetoken.WithExchanger(exchange))
	worker, err := commerce.NewDedicatedWebsiteVerification(os.Getenv("LPBS_VERIFICATION_WORKER_URL"), tokens, []byte(os.Getenv("LPBS_VERIFICATION_WORKER_CERT_PEM")))
	if err != nil {
		return err
	}
	// Bind paid orders to the primary connection. A request carrying a
	// test route must never redirect settlement state to a fixture pool.
	primary := s.routedDB.Primary()
	var released bool
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := primary.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM pg_constraint WHERE conrelid='service_orders'::regclass AND conname='service_orders_checkout_mode' AND convalidated)`).Scan(&released); err != nil || !released {
		return errors.New("apply the reviewed approved_verification.sql migration before enabling hosted checkout")
	}
	runtime, err := commerce.NewApprovedVerificationOrders(primary, worker, payments, receipts, resource)
	if err != nil {
		return err
	}
	handler, err := serviceorders.NewApprovedHandler(runtime, offers, func(peer string) bool {
		return strings.TrimSpace(os.Getenv("TRUSTED_PROXY_CIDRS")) != "" && isIPFromTrustedProxy(peer)
	})
	if err != nil {
		return err
	}
	if err := handler.RegisterVerificationOperations(s.router, s.requireAdmin, s.requireAdminStepUp); err != nil {
		return err
	}
	s.sweepVerifications = runtime.SweepVerificationEvidence
	s.serviceOrderHTTP = handler
	return nil
}

func orderCredential(address, scope string) servicetoken.CredentialSource {
	return func(context.Context) (string, error) {
		identity, err := credentialauthority.ParseIdentity(address)
		if err != nil {
			return "", err
		}
		binding, err := administration.ResolveBoundCredential(identity, "credential", scope)
		if err != nil {
			return "", err
		}
		return binding.Value, nil
	}
}
