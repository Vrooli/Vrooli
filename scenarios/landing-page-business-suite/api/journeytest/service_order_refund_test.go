//go:build lpbs_qualification

package journeytest

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/commerce"
)

type refundProviderWithLostReply struct {
	*commerce.LocalTestServiceOrderProvider
	requests []commerce.ServiceOrderRefundRequest
}

func (p *refundProviderWithLostReply) Refund(ctx context.Context, request commerce.ServiceOrderRefundRequest) (commerce.ServiceOrderRefundReceipt, error) {
	p.requests = append(p.requests, request)
	receipt, err := p.LocalTestServiceOrderProvider.Refund(ctx, request)
	if err == nil && len(p.requests) == 1 {
		return commerce.ServiceOrderRefundReceipt{}, errors.New("lost sandbox provider response after refund acceptance")
	}
	return receipt, err
}

type refundLedgerWithLostReply struct {
	*commerce.MoneyLedgerTestServiceWriter
	accepted []commerce.ServiceOrderLedgerReceipt
}

func (w *refundLedgerWithLostReply) IngestSandboxRefund(ctx context.Context, event *sharedpb.MoneyEvent) (commerce.ServiceOrderLedgerReceipt, error) {
	receipt, err := w.MoneyLedgerTestServiceWriter.IngestSandboxRefund(ctx, event)
	if err != nil {
		return commerce.ServiceOrderLedgerReceipt{}, err
	}
	w.accepted = append(w.accepted, receipt)
	if len(w.accepted) == 1 {
		return commerce.ServiceOrderLedgerReceipt{}, errors.New("lost Money Ledger response after refund acceptance")
	}
	return receipt, nil
}

type inFlightRefundResult struct {
	started chan struct{}
	release chan struct{}
}

func (r inFlightRefundResult) ResolveServiceOrderQuote(context.Context, string, int) (servicequote.Quote, error) {
	return servicequote.Quote{}, errors.New("quote lookup is outside this result request")
}

func (r inFlightRefundResult) ReadResult(ctx context.Context, _ commerce.ServiceOrder) (serviceorders.DeliveryResult, error) {
	close(r.started)
	select {
	case <-r.release:
		return serviceorders.DeliveryResult{Format: "markdown", Body: []byte("# Verified result\n")}, nil
	case <-ctx.Done():
		return serviceorders.DeliveryResult{}, ctx.Err()
	}
}

func TestServiceOrderRefundRetryPreservesOneAcceptedRefundAndOriginalCapture(t *testing.T) {
	ctx := t.Context()
	spine := newSpine(t)
	fixture := startFundingLedger(t)
	writer, err := commerce.NewMoneyLedgerTestServiceWriter(fixture["url"], serviceOrderJourneyToken(fixture["landing_page_token"]), nil)
	if err != nil {
		t.Fatal(err)
	}
	ledger := &refundLedgerWithLostReply{MoneyLedgerTestServiceWriter: writer}
	local := &refundProviderWithLostReply{LocalTestServiceOrderProvider: commerce.NewLocalTestServiceOrderProvider()}
	provider, err := commerce.NewServiceOrderProviderRouter(local, &sandboxProvider{})
	if err != nil {
		t.Fatal(err)
	}
	opts := commerce.ServiceOrderSandboxOptions{
		DB: spine.db, Provider: provider, Bindings: []commerce.ServiceOrderBinding{commerce.CompanyMarketScanBinding(orderBoundVerifier{}, false)}, Ledger: ledger,
		LedgerTarget: commerce.ServiceOrderLedgerTarget{
			FixtureID: fixture["fixture_id"], AdapterID: fixture["adapter"], BookID: fixture["book"], RevenueAccountID: fixture["service_order_revenue"],
		},
	}
	service, err := commerce.NewServiceOrderSandbox(opts)
	if err != nil {
		t.Fatal(err)
	}
	offer := loadCompanyMarketScan(t)
	order, err := service.Begin(ctx, commerce.BeginServiceOrderRequest{
		Quote: servicequote.Quote{OfferID: offer.ID, OfferVersion: offer.Version, AmountMinor: offer.ProposedPrice.AmountMinor, Currency: offer.ProposedPrice.Currency},
		Door:  commerce.ServiceOrderDoorBrowser, IdempotencyKey: "service-order-refund-journey", JobInput: json.RawMessage(`{"sector":"battery storage"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Refund(ctx, order.ID); !errors.Is(err, commerce.ErrServiceOrderRefundConflict) {
		t.Fatalf("uncaptured order refund = %v", err)
	}
	if _, err := service.VerifyAndCapture(ctx, order.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Refund(ctx, order.ID); !errors.Is(err, commerce.ErrServiceOrderRefundConflict) {
		t.Fatalf("unreconciled capture refund = %v", err)
	}
	if len(local.requests) != 0 || len(ledger.accepted) != 0 {
		t.Fatal("unreconciled order triggered a refund effect")
	}
	capture, err := service.Reconcile(ctx, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	result := inFlightRefundResult{started: make(chan struct{}), release: make(chan struct{})}
	handler, err := serviceorders.NewHandler(serviceorders.Dependencies{Runtime: service, Offers: result, Results: result, TestMode: true})
	if err != nil {
		t.Fatal(err)
	}
	resultCtx, cancelResult := context.WithTimeout(ctx, 10*time.Second)
	defer cancelResult()
	resultReply := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		request := httptest.NewRequestWithContext(resultCtx, http.MethodGet, "/api/v1/service-orders/"+order.ID+"/result", nil)
		request.Host = "127.0.0.1:8080"
		request.RemoteAddr = "127.0.0.1:45000"
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		resultReply <- response
	}()
	select {
	case <-result.started:
	case <-resultCtx.Done():
		t.Fatal("result did not reach the read barrier before the refund")
	}
	if _, err := service.Refund(ctx, order.ID); !errors.Is(err, commerce.ErrServiceOrderRefundPending) {
		t.Fatalf("lost provider response = %v", err)
	}
	close(result.release)
	select {
	case response := <-resultReply:
		if response.Code != http.StatusConflict || strings.Contains(response.Body.String(), "# Verified result") {
			t.Fatalf("in-flight result was released after refund began: HTTP %d %q", response.Code, response.Body.String())
		}
	case <-resultCtx.Done():
		t.Fatal("in-flight result request did not finish")
	}
	pending, err := service.GetOrder(ctx, order.ID)
	if err != nil || pending.State != commerce.ServiceOrderRefundPending || pending.RefundID != "" || len(ledger.accepted) != 0 {
		t.Fatalf("provider pending readback = %+v, error = %v", pending, err)
	}
	if _, err := service.Refund(ctx, order.ID); !errors.Is(err, commerce.ErrServiceOrderRefundPending) {
		t.Fatalf("lost Ledger response = %v", err)
	}
	providerAccepted, err := service.GetOrder(ctx, order.ID)
	if err != nil || providerAccepted.State != commerce.ServiceOrderRefundPending || providerAccepted.RefundID == "" || providerAccepted.RefundPostingID != "" {
		t.Fatalf("Ledger pending readback = %+v, error = %v", providerAccepted, err)
	}
	if len(local.requests) != 2 || local.requests[0] != local.requests[1] || local.requests[1].CaptureID != capture.CaptureID {
		t.Fatalf("provider retry changed the original capture or idempotency key: %+v", local.requests)
	}
	if err := service.RecordResultIssued(ctx, order.ID, strings.Repeat("a", 64)); err == nil {
		t.Fatal("another result could be issued while refund was pending")
	}

	fresh, err := commerce.NewServiceOrderSandbox(opts)
	if err != nil {
		t.Fatal(err)
	}
	refunded, err := fresh.Refund(ctx, order.ID)
	if err != nil {
		t.Fatal(err)
	}
	if refunded.State != commerce.ServiceOrderRefunded || refunded.RefundID != providerAccepted.RefundID || refunded.CaptureID != capture.CaptureID || refunded.LedgerPostingID != capture.LedgerPostingID || refunded.LedgerReceiptID != capture.LedgerReceiptID {
		t.Fatalf("refund changed capture or provider identity: %+v", refunded)
	}
	if len(ledger.accepted) != 2 || ledger.accepted[0].Duplicate || !ledger.accepted[1].Duplicate ||
		refunded.RefundPostingID != ledger.accepted[0].PostingID || refunded.RefundPostingID != ledger.accepted[1].PostingID || refunded.RefundReceiptID != ledger.accepted[1].ReceiptID {
		t.Fatalf("refund retry lost the accepted posting: %+v, receipts %+v", refunded, ledger.accepted)
	}
	replayed, err := fresh.Refund(ctx, order.ID)
	if err != nil || replayed.RefundReceiptID != refunded.RefundReceiptID || len(local.requests) != 2 || len(ledger.accepted) != 2 {
		t.Fatalf("completed refund replay repeated an effect or changed a receipt: %+v, error = %v", replayed, err)
	}
	postings, err := listJourneyLedgerPostings(ctx, fixture, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(postings.Msg.GetPostings()) != 2 {
		t.Fatalf("want exactly one capture and one refund, got %v", postings.Msg.GetPostings())
	}
	for _, posting := range postings.Msg.GetPostings() {
		if posting.GetId() == refunded.RefundPostingID {
			event := posting.GetEvent()
			if event.GetAmountMinor() != -capture.AmountMinor || event.GetCurrency() != capture.Currency ||
				event.GetAccountId() != fixture["service_order_revenue"] || event.GetCategory() != "test.service_order.refund" ||
				event.GetExternalId() != "service-order:"+order.ID+":refund:"+refunded.RefundID || !strings.Contains(event.GetDescription(), capture.CaptureID) {
				t.Fatalf("refund does not offset the original order on its Ledger account: %v", event)
			}
		} else if posting.GetId() != capture.LedgerPostingID || posting.GetEvent().GetAmountMinor() != capture.AmountMinor {
			t.Fatalf("unexpected capture posting: %v", posting)
		}
	}
	var events int
	if err := spine.db.QueryRowContext(ctx, `SELECT count(*) FROM service_order_events WHERE order_id=$1 AND event_kind IN ('refund_requested','refund','refund_ledger_reconciled')`, order.ID).Scan(&events); err != nil || events != 3 {
		t.Fatalf("want one durable event per refund step, got %d: %v", events, err)
	}
	if err := spine.db.QueryRowContext(ctx, `SELECT count(*) FROM service_order_events WHERE order_id=$1 AND event_kind='result_issued'`, order.ID).Scan(&events); err != nil || events != 0 {
		t.Fatalf("in-flight issuance was recorded despite refund: %d: %v", events, err)
	}
	t.Logf("order %s job %s capture %s, refund %s, refund posting %s linked with receipt %s; net USD 0; provider and Ledger lost responses replayed; overlapping result refused", order.ID, order.JobID, refunded.CaptureID, refunded.RefundID, refunded.RefundPostingID, refunded.RefundReceiptID)
}
