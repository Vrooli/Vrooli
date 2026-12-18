package commerce

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/servicetoken"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ingestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest/ingest_v1connect"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
)

const (
	MoneyLedgerServiceOrderPrincipal = "landing-page-business-suite-money-ledger-writer"
	MoneyLedgerServiceOrderAudience  = "scenario-authenticator:money-ledger"
	MoneyLedgerServiceOrderScope     = "money-ledger:write"
)

type MoneyLedgerServiceOrderTokenSource interface {
	Token(context.Context) (string, error)
}

// MoneyLedgerTestServiceWriter posts explicitly test-only LPBS payment events to an
// isolated loopback Money Ledger service. Production/non-loopback destinations
// are rejected, and Treasury x402 captures must continue to use Treasury's
// accepted seller receipt rather than this writer.
type MoneyLedgerTestServiceWriter struct {
	client ingestconnect.IngestServiceClient
	tokens MoneyLedgerServiceOrderTokenSource
}

func NewMoneyLedgerServiceOrderTokens(credentials servicetoken.CredentialSource, authenticatorURL string, client *http.Client, options ...servicetoken.Option) *servicetoken.Tokens {
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	} else {
		clone := *client
		client = &clone
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	exchange := servicetoken.AuthenticatorExchanger(client, func(context.Context) (string, error) {
		if strings.TrimSpace(authenticatorURL) == "" {
			return "", errors.New("Scenario Authenticator URL is unavailable")
		}
		return strings.TrimRight(strings.TrimSpace(authenticatorURL), "/"), nil
	})
	configured := []servicetoken.Option{servicetoken.WithExchanger(exchange)}
	configured = append(configured, options...)
	return servicetoken.New(servicetoken.Config{
		Name:       "LPBS Money Ledger test-order writer",
		Credential: credentials,
		Expect:     servicetoken.ExpectIdentity(MoneyLedgerServiceOrderPrincipal, MoneyLedgerServiceOrderAudience, MoneyLedgerServiceOrderScope),
		IssueHint:  "the operator configures and issues the LPBS Money Ledger service-order principal",
	}, configured...)
}

func NewMoneyLedgerTestServiceWriter(endpoint string, tokens MoneyLedgerServiceOrderTokenSource, client *http.Client) (*MoneyLedgerTestServiceWriter, error) {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || (parsed.Path != "" && parsed.Path != "/") {
		return nil, errors.New("Money Ledger test service endpoint must be an origin URL")
	}
	if parsed.Scheme != "http" || !isLoopbackHost(parsed.Hostname()) {
		return nil, errors.New("Money Ledger test service endpoint must use loopback HTTP")
	}
	if tokens == nil {
		return nil, errors.New("Money Ledger service-order token source is required")
	}
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	} else {
		clone := *client
		client = &clone
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &MoneyLedgerTestServiceWriter{client: ingestconnect.NewIngestServiceClient(client, strings.TrimRight(parsed.String(), "/")), tokens: tokens}, nil
}

func (w *MoneyLedgerTestServiceWriter) IngestSandboxCapture(ctx context.Context, event *sharedpb.MoneyEvent) (ServiceOrderLedgerReceipt, error) {
	if event == nil || !strings.HasPrefix(event.GetExternalId(), "service-order:") || !strings.HasPrefix(event.GetCategory(), "test.service_order.") || event.GetCategory() == serviceOrderRefundCategory || event.GetAmountMinor() <= 0 || event.GetCurrency() != "USD" {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger service-order writer accepts only positive USD test capture events")
	}
	return w.ingestSandboxEvent(ctx, event)
}

func (w *MoneyLedgerTestServiceWriter) IngestSandboxRefund(ctx context.Context, event *sharedpb.MoneyEvent) (ServiceOrderLedgerReceipt, error) {
	if err := validateSandboxRefundEvent(event); err != nil {
		return ServiceOrderLedgerReceipt{}, err
	}
	return w.ingestSandboxEvent(ctx, event)
}

func validateSandboxRefundEvent(event *sharedpb.MoneyEvent) error {
	externalID, namespaced := strings.CutPrefix(event.GetExternalId(), "service-order:")
	orderID, refundID, refund := strings.Cut(externalID, ":refund:")
	if !namespaced || !refund || orderID == "" || refundID == "" || event.GetCategory() != serviceOrderRefundCategory || event.GetAmountMinor() >= 0 || event.GetCurrency() != "USD" {
		return errors.New("Money Ledger service-order writer accepts only negative USD test refund events linked to an order")
	}
	return nil
}

func (w *MoneyLedgerTestServiceWriter) ingestSandboxEvent(ctx context.Context, event *sharedpb.MoneyEvent) (ServiceOrderLedgerReceipt, error) {
	if w == nil || w.client == nil || w.tokens == nil {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger test service writer is unavailable")
	}
	token, err := w.tokens.Token(ctx)
	if err != nil {
		return ServiceOrderLedgerReceipt{}, err
	}
	if strings.TrimSpace(token) == "" {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger service-order token is empty")
	}
	request := connect.NewRequest(&ingestpb.IngestEventRequest{Event: event})
	request.Header().Set("Authorization", "Bearer "+token)
	response, err := w.client.IngestEvent(ctx, request)
	if err != nil {
		return ServiceOrderLedgerReceipt{}, err
	}
	return acceptedSandboxOrderEvent(event, response.Msg)
}

func acceptedSandboxOrderEvent(event *sharedpb.MoneyEvent, response *ingestpb.IngestEventResponse) (ServiceOrderLedgerReceipt, error) {
	posting, receipt := response.GetPosting(), response.GetReceipt()
	if posting.GetEvent() == nil || receipt.GetStatus() != "succeeded" || strings.TrimSpace(posting.GetId()) == "" || strings.TrimSpace(receipt.GetId()) == "" {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger did not accept the LPBS test service-order event")
	}
	accepted := posting.GetEvent()
	if accepted.GetExternalId() != event.GetExternalId() || accepted.GetAdapterId() != event.GetAdapterId() || accepted.GetBookId() != event.GetBookId() || accepted.GetAccountId() != event.GetAccountId() || accepted.GetAmountMinor() != event.GetAmountMinor() || accepted.GetCurrency() != event.GetCurrency() || accepted.GetCategory() != event.GetCategory() {
		return ServiceOrderLedgerReceipt{}, errors.New("Money Ledger returned a posting for a different service-order event")
	}
	return ServiceOrderLedgerReceipt{PostingID: posting.GetId(), ReceiptID: receipt.GetId(), ExternalID: accepted.GetExternalId(), Duplicate: response.GetDuplicate()}, nil
}
