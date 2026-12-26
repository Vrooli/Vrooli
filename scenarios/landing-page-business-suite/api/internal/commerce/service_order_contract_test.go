package commerce

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
)

var _ ServiceOrderDB = (*database.RoutedDB)(nil)

type serviceOrderContractProvider struct{}

func (serviceOrderContractProvider) Authorize(context.Context, ServiceOrderAuthorizationRequest) (ServiceOrderAuthorizationReceipt, error) {
	return ServiceOrderAuthorizationReceipt{}, nil
}

func (serviceOrderContractProvider) Capture(context.Context, ServiceOrderCaptureRequest) (ServiceOrderCaptureReceipt, error) {
	return ServiceOrderCaptureReceipt{}, nil
}

func (serviceOrderContractProvider) Void(context.Context, ServiceOrderVoidRequest) (ServiceOrderVoidReceipt, error) {
	return ServiceOrderVoidReceipt{}, nil
}

type serviceOrderContractVerifier struct{}

func (serviceOrderContractVerifier) Verify(context.Context, ServiceOrder) (ServiceOrderVerification, error) {
	return ServiceOrderVerification{}, nil
}

type serviceOrderContractReceiptLookup struct{}

func (serviceOrderContractReceiptLookup) ReadAccepted(context.Context, string) (TreasuryX402Receipt, error) {
	return TreasuryX402Receipt{}, nil
}

type serviceOrderContractOfferSource struct{ quote servicequote.Quote }

func (s serviceOrderContractOfferSource) ResolveServiceOrderQuote(context.Context, string, int) (servicequote.Quote, error) {
	return s.quote, nil
}

func TestServiceOrderDoorContract(t *testing.T) {
	for _, door := range []string{
		ServiceOrderDoorBrowser,
		ServiceOrderDoorBrowserAgent,
		ServiceOrderDoorMCP,
		ServiceOrderDoorAgentRun,
		ServiceOrderDoorX402,
	} {
		if !validServiceOrderDoor(door) {
			t.Errorf("expected PS2 door %q to be accepted", door)
		}
	}
	for _, door := range []string{"", "plugin", "mpp_x402", "unknown"} {
		if validServiceOrderDoor(door) {
			t.Errorf("unexpected door %q was accepted", door)
		}
	}
}

func TestServiceOrderRequestRejectsUnknownDoorBeforePersistence(t *testing.T) {
	request := BeginServiceOrderRequest{
		Quote:          servicequote.Quote{OfferID: "company-market-scan", OfferVersion: 1, AmountMinor: 4900, Currency: "USD"},
		Door:           "caller-chosen-channel",
		IdempotencyKey: "door-validation-test",
		JobInput:       json.RawMessage(`{"sector":"battery storage"}`),
	}
	if err := validateServiceOrderRequest(request); err == nil {
		t.Fatal("unknown door was accepted")
	}
}

func TestCompanyMarketScanRequestEnforcesItsPublishedInputLimit(t *testing.T) {
	if err := validateCompanyMarketScanInput(json.RawMessage(`{"sector":"Battery storage"}`)); err != nil {
		t.Fatalf("valid sector request rejected: %v", err)
	}
	for name, input := range map[string]string{
		"missing field": `{"company":"Acme"}`,
		"extra field":   `{"sector":"Acme","notes":"private"}`,
		"blank field":   `{"sector":"  "}`,
		"over limit":    `{"sector":"` + strings.Repeat("x", 501) + `"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if err := validateCompanyMarketScanInput(json.RawMessage(input)); err == nil {
				t.Fatalf("invalid job input %s was accepted", name)
			}
		})
	}
}

func TestAgentManagerX402ServiceOrderRequiresRunIdentityAndKeepsItDoorScoped(t *testing.T) {
	base := BeginServiceOrderRequest{
		Quote: servicequote.Quote{OfferID: "company-market-scan", OfferVersion: 1, AmountMinor: 4900, Currency: "USD", X402PriceID: "company-market-scan-v1"},
		Door:  ServiceOrderDoorAgentRun, IdempotencyKey: "run-identity-validation", PaymentSignature: "synthetic-test-signature",
		JobInput: json.RawMessage(`{"sector":"battery storage"}`),
	}
	if err := validateServiceOrderRequest(base); err == nil {
		t.Fatal("Agent Manager x402 order without run identity was accepted")
	}
	for _, id := range []string{"not-a-uuid", "00000000-0000-0000-0000-000000000000", "c2df5c38daf14fd3a2f9279904b6e82f", "c2df5c38-daf1-4fd3-a2f9-279904b6e82f "} {
		base.AgentManagerRunID = id
		if err := validateServiceOrderRequest(base); err == nil {
			t.Errorf("Agent Manager x402 order with malformed run identity %q was accepted", id)
		}
	}
	base.AgentManagerRunID = "c2df5c38-daf1-4fd3-a2f9-279904b6e82f"
	if err := validateServiceOrderRequest(base); err != nil {
		t.Fatalf("valid run-bound Agent Manager x402 order rejected: %v", err)
	}
	base.Door = ServiceOrderDoorBrowser
	if err := validateServiceOrderRequest(base); err == nil {
		t.Fatal("browser order accepted Agent Manager run identity")
	}
}

func TestServiceOrderAcceptsTreasuryReceiptOnlyComposition(t *testing.T) {
	service, err := NewServiceOrderSandbox(ServiceOrderSandboxOptions{
		DB:               &sql.DB{},
		Provider:         serviceOrderContractProvider{},
		Bindings:         []ServiceOrderBinding{CompanyMarketScanBinding(serviceOrderContractVerifier{}, false)},
		TreasuryReceipts: serviceOrderContractReceiptLookup{},
	})
	if err != nil {
		t.Fatalf("Treasury receipt-only service order composition rejected: %v", err)
	}
	if service == nil {
		t.Fatal("Treasury receipt-only composition returned nil service")
	}
}

func TestServiceOrderReceiptOnlyCompositionRejectsNonX402Door(t *testing.T) {
	service, err := NewServiceOrderSandbox(ServiceOrderSandboxOptions{
		DB:               &sql.DB{},
		Provider:         serviceOrderContractProvider{},
		Bindings:         []ServiceOrderBinding{CompanyMarketScanBinding(serviceOrderContractVerifier{}, false)},
		TreasuryReceipts: serviceOrderContractReceiptLookup{},
	})
	if err != nil {
		t.Fatalf("Treasury receipt-only service order composition rejected: %v", err)
	}
	_, err = service.Begin(context.Background(), BeginServiceOrderRequest{
		Quote: servicequote.Quote{OfferID: "company-market-scan", OfferVersion: 1, AmountMinor: 4900, Currency: "USD"},
		Door:  ServiceOrderDoorBrowser, IdempotencyKey: "must-require-ledger-writer",
		JobInput: json.RawMessage(`{"sector":"Example"}`),
	})
	if err == nil || err.Error() != "non-x402 orders require an isolated Money Ledger writer" {
		t.Fatalf("Begin() error = %v; want missing Money Ledger writer refusal", err)
	}
}

func TestServiceOrderBeginFromOfferRejectsSourceIdentityMismatchBeforePersistence(t *testing.T) {
	service, err := NewServiceOrderSandbox(ServiceOrderSandboxOptions{
		DB:               &sql.DB{},
		Provider:         serviceOrderContractProvider{},
		Bindings:         []ServiceOrderBinding{CompanyMarketScanBinding(serviceOrderContractVerifier{}, false)},
		TreasuryReceipts: serviceOrderContractReceiptLookup{},
	})
	if err != nil {
		t.Fatalf("NewServiceOrderSandbox() error = %v", err)
	}
	_, err = service.BeginFromOffer(context.Background(), serviceOrderContractOfferSource{quote: servicequote.Quote{
		OfferID: "other-offer", OfferVersion: 7, AmountMinor: 1, Currency: "USD", X402PriceID: "other-price",
	}}, ServiceOrderOfferRequest{
		OfferID: "company-market-scan", OfferVersion: 1, Door: ServiceOrderDoorAgentRun,
		IdempotencyKey: "source-identity-mismatch", JobInput: json.RawMessage(`{"sector":"Example"}`),
		PaymentSignature: "opaque-test-signature",
	})
	if err == nil || err.Error() != "service offer source returned a different offer identity or version" {
		t.Fatalf("BeginFromOffer() error = %v, want canonical identity mismatch", err)
	}
}

func TestServiceOrderDirectX402RequiresWebsiteAndNoAgentRun(t *testing.T) {
	request := BeginServiceOrderRequest{
		Quote: servicequote.Quote{OfferID: WebsiteVerificationOffer, OfferVersion: 1, AmountMinor: 100, Currency: "USD", X402PriceID: "website-verification-v1"},
		Door:  ServiceOrderDoorX402, IdempotencyKey: "direct", JobInput: json.RawMessage(`{"url":"fixture://healthy","profile":"quick"}`),
	}
	if err := validateServiceOrderRequest(request); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*BeginServiceOrderRequest){
		"agent-run":     func(r *BeginServiceOrderRequest) { r.AgentManagerRunID = "2b468291-73d0-4fb4-8fd5-38afeaa21c03" },
		"market-scan":   func(r *BeginServiceOrderRequest) { r.Quote.OfferID = "company-market-scan" },
		"version":       func(r *BeginServiceOrderRequest) { r.Quote.OfferVersion = 2 },
		"missing-price": func(r *BeginServiceOrderRequest) { r.Quote.X402PriceID = "" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := request
			change(&bad)
			if validateServiceOrderRequest(bad) == nil {
				t.Fatal("accepted mismatched direct checkout")
			}
		})
	}
}
