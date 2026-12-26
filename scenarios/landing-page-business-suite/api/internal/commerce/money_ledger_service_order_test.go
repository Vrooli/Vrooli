package commerce

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/servicetoken"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ingestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest/ingest_v1connect"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type moneyLedgerOrderToken string

func (t moneyLedgerOrderToken) Token(context.Context) (string, error) { return string(t), nil }

func TestMoneyLedgerServiceOrderTokensRequireDedicatedWriterIdentity(t *testing.T) {
	const credential = "lpbs-test-only-money-ledger-writer-credential"
	seenCredential := ""
	tokens := NewMoneyLedgerServiceOrderTokens(func(context.Context) (string, error) {
		return credential, nil
	}, "http://127.0.0.1:1", nil, servicetoken.WithExchanger(func(_ context.Context, gotCredential string) (servicetoken.Exchanged, error) {
		seenCredential = gotCredential
		return servicetoken.Exchanged{
			AccessToken: "lpbs-test-only-money-ledger-writer-token", ExpiresAt: time.Now().Add(time.Minute),
			Subject: MoneyLedgerServiceOrderPrincipal, Audience: MoneyLedgerServiceOrderAudience,
			Scopes: []string{MoneyLedgerServiceOrderScope},
		}, nil
	}))
	got, err := tokens.Token(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if seenCredential != credential || got != "lpbs-test-only-money-ledger-writer-token" {
		t.Fatalf("writer identity exchange credential=%q token=%q", seenCredential, got)
	}
}

func successfulOrderIngest(event *sharedpb.MoneyEvent) *ingestpb.IngestEventResponse {
	event.Id = "posting-1"
	return &ingestpb.IngestEventResponse{
		Posting: &sharedpb.Posting{Id: event.Id, Actor: "landing-page-business-suite", Event: event},
		Receipt: &ingestpb.Receipt{Id: "receipt-1", Status: "succeeded", AdapterId: event.AdapterId, Read: 1, Written: 1, CreatedAt: timestamppb.Now()},
	}
}

func TestMoneyLedgerTestServiceWriterPostsScopedTestCaptureAndLinksAcceptance(t *testing.T) {
	var gotAuth string
	mux := http.NewServeMux()
	path, handler := ingestconnect.NewIngestServiceHandler(moneyLedgerIngestStub{ingest: func(ctx context.Context, request *connect.Request[ingestpb.IngestEventRequest]) (*connect.Response[ingestpb.IngestEventResponse], error) {
		gotAuth = request.Header().Get("Authorization")
		return connect.NewResponse(successfulOrderIngest(request.Msg.Event)), nil
	}})
	mux.Handle(path, handler)
	server := httptest.NewServer(mux)
	defer server.Close()
	writer, err := NewMoneyLedgerTestServiceWriter(server.URL, moneyLedgerOrderToken("scoped-test-token"), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	event := &sharedpb.MoneyEvent{OccurredAt: timestamppb.Now(), ExternalId: "service-order:order-1:capture:test", AdapterId: "lpbs-test", BookId: "cf2-test", AccountId: "service-revenue", AmountMinor: 4900, Currency: "USD", Basis: sharedpb.Basis_BASIS_DERIVED, Category: "test.service_order.sandbox"}
	got, err := writer.IngestSandboxCapture(context.Background(), event)
	if err != nil {
		t.Fatal(err)
	}
	if got != (ServiceOrderLedgerReceipt{PostingID: "posting-1", ReceiptID: "receipt-1", ExternalID: event.ExternalId}) {
		t.Fatalf("receipt = %+v", got)
	}
	if gotAuth != "Bearer scoped-test-token" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
}

func TestMoneyLedgerTestServiceWriterRejectsUnsafeOriginsAndEvents(t *testing.T) {
	if _, err := NewMoneyLedgerTestServiceWriter("https://ledger.example", moneyLedgerOrderToken("token"), http.DefaultClient); err == nil {
		t.Fatal("non-loopback service URL was accepted")
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("invalid event reached ledger") }))
	defer server.Close()
	writer, err := NewMoneyLedgerTestServiceWriter(server.URL, moneyLedgerOrderToken("token"), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = writer.IngestSandboxCapture(context.Background(), &sharedpb.MoneyEvent{ExternalId: "unrelated", AdapterId: "test", BookId: "test", AccountId: "test", AmountMinor: 4900, Currency: "USD", Basis: sharedpb.Basis_BASIS_DERIVED, Category: "test.service_order.sandbox"})
	if err == nil || !strings.Contains(err.Error(), "only positive USD test capture events") {
		t.Fatalf("invalid event error = %v", err)
	}
}

func TestMoneyLedgerTestServiceWriterRejectsIncompleteOrChangedAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*ingestpb.IngestEventResponse)
	}{
		{name: "empty IDs", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Id = ""
			response.Receipt.Id = ""
		}},
		{name: "changed amount", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Event.AmountMinor++
		}},
		{name: "changed basis", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Event.Basis = sharedpb.Basis_BASIS_AUTHORITATIVE
		}},
		{name: "changed writer", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Actor = "treasury"
		}},
		{name: "changed timestamp", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Event.OccurredAt.Seconds++
		}},
		{name: "changed receipt adapter", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Receipt.AdapterId = "some-other-adapter"
		}},
		{name: "changed event ID", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Event.Id = "unrelated"
		}},
		{name: "changed category", mutate: func(response *ingestpb.IngestEventResponse) {
			response.Posting.Event.Category = "production.service_order"
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			path, handler := ingestconnect.NewIngestServiceHandler(moneyLedgerIngestStub{ingest: func(_ context.Context, request *connect.Request[ingestpb.IngestEventRequest]) (*connect.Response[ingestpb.IngestEventResponse], error) {
				response := successfulOrderIngest(request.Msg.Event)
				tc.mutate(response)
				return connect.NewResponse(response), nil
			}})
			mux.Handle(path, handler)
			server := httptest.NewServer(mux)
			defer server.Close()
			writer, err := NewMoneyLedgerTestServiceWriter(server.URL, moneyLedgerOrderToken("token"), server.Client())
			if err != nil {
				t.Fatal(err)
			}
			event := &sharedpb.MoneyEvent{OccurredAt: timestamppb.Now(), ExternalId: "service-order:order-2:capture:test", AdapterId: "lpbs-test", BookId: "cf2-test", AccountId: "service-revenue", AmountMinor: 4900, Currency: "USD", Basis: sharedpb.Basis_BASIS_DERIVED, Category: "test.service_order.sandbox"}
			if _, err := writer.IngestSandboxCapture(context.Background(), event); err == nil {
				t.Fatal("changed or incomplete Money Ledger response was accepted")
			}
		})
	}
}

type moneyLedgerIngestStub struct {
	ingestconnect.UnimplementedIngestServiceHandler
	ingest func(context.Context, *connect.Request[ingestpb.IngestEventRequest]) (*connect.Response[ingestpb.IngestEventResponse], error)
}

func (s moneyLedgerIngestStub) IngestEvent(ctx context.Context, request *connect.Request[ingestpb.IngestEventRequest]) (*connect.Response[ingestpb.IngestEventResponse], error) {
	return s.ingest(ctx, request)
}

func TestMoneyLedgerTestFixtureWriterRejectsUnboundDestinations(t *testing.T) {
	const fixtureID = "money-ledger-test-sqlite:isolated"
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("fixture request followed a redirect or sent an out-of-scope event")
	}))
	defer receiver.Close()
	redirect := httptest.NewServer(http.RedirectHandler(receiver.URL, http.StatusTemporaryRedirect))
	defer redirect.Close()
	for _, bad := range []string{redirect.URL, receiver.URL + "/override", receiver.URL + "?query", receiver.URL + "#fragment", strings.Replace(receiver.URL, "http://", "http://buyer@", 1)} {
		if _, err := NewMoneyLedgerTestFixtureWriter(bad, fixtureID); err == nil {
			t.Errorf("unsafe origin %q accepted", bad)
		}
	}
	scoped := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/__journey/identity" {
			t.Error("unexpected scoped fixture call")
			return
		}
		_, _ = w.Write([]byte(`{"fixture_id":"money-ledger-test-sqlite:isolated","adapter_id":"A","book_id":"B","revenue_account_id":"C"}`))
	}))
	defer scoped.Close()
	writer, err := NewMoneyLedgerTestFixtureWriter(scoped.URL, fixtureID)
	if err != nil {
		t.Fatal(err)
	}
	event := &sharedpb.MoneyEvent{OccurredAt: timestamppb.Now(), ExternalId: "service-order:1:capture:1", AdapterId: "A", BookId: "B", AccountId: "D", AmountMinor: 100, Currency: "USD", Basis: sharedpb.Basis_BASIS_DERIVED, Category: "test.service_order.sandbox"}
	if _, err = writer.IngestSandboxCapture(t.Context(), event); err == nil {
		t.Fatal("accepted another ledger account")
	}
	event.AccountId = "C"
	event.Category = "test.service_order.treasury_x402"
	if _, err = writer.IngestSandboxCapture(t.Context(), event); err == nil {
		t.Fatal("accepted a Treasury seller event as LPBS")
	}
}
