package serviceorders

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"landing-page-business-suite-api/internal/commerce"
)

type runtimeStub struct {
	capacity                                  verification.Capacity
	beginRequest                              commerce.ServiceOrderOfferRequest
	beginCalls                                int
	getID, verifyID, reconcileID              string
	getErr, beginErr, verifyErr, reconcileErr error
	order                                     *commerce.ServiceOrder
	refundID                                  string
}

func (s *runtimeStub) RecoverVerificationOrder(context.Context, string, string) (*commerce.ServiceOrder, error) {
	return s.order, s.getErr
}
func (s *runtimeStub) VerificationSitePreflight(context.Context, string, verification.Input) (verification.Preflight, error) {
	return verification.Preflight{Status: "denied", Reason: "site_grant_required"}, nil
}
func (s *runtimeStub) VerificationCapacity(context.Context) verification.Capacity { return s.capacity }

func (*runtimeStub) EraseVerification(context.Context, string, string) (*commerce.EvidenceRemoval, error) {
	return nil, errors.New("unexpected verification erasure")
}

func (*runtimeStub) VerificationZIP(context.Context, string, string) (*commerce.VerificationDelivery, error) {
	return nil, errors.New("unexpected verification ZIP read")
}

func (*runtimeStub) RecordResultIssued(context.Context, string, string) error { return nil }

func (*runtimeStub) AcceptResult(context.Context, string, string, string) (*commerce.ServiceOrderResultAcceptance, error) {
	return nil, errors.New("result acceptance was not expected")
}
func (*runtimeStub) SupportsOffer(string, int) bool { return true }
func (*runtimeStub) AuthorizeOrder(context.Context, string, string) (bool, error) {
	return false, nil
}

func (s *runtimeStub) BeginFromOffer(_ context.Context, _ servicequote.Source, r commerce.ServiceOrderOfferRequest) (*commerce.ServiceOrder, error) {
	s.beginCalls++
	s.beginRequest = r
	if s.beginErr != nil {
		return nil, s.beginErr
	}
	return &commerce.ServiceOrder{ID: "order-1", JobID: "job-1", OfferID: r.OfferID, OfferVersion: r.OfferVersion, AmountMinor: 4900, Currency: "USD", Door: r.Door, Mode: "sandbox", State: commerce.ServiceOrderAuthorized}, nil
}

func (s *runtimeStub) GetOrder(_ context.Context, id string) (*commerce.ServiceOrder, error) {
	s.getID = id
	if s.order != nil {
		return s.order, s.getErr
	}
	return &commerce.ServiceOrder{ID: id}, s.getErr
}

type resultReaderStub struct{ result DeliveryResult }

func (s resultReaderStub) ReadResult(context.Context, commerce.ServiceOrder) (DeliveryResult, error) {
	return s.result, nil
}

func (s *runtimeStub) VerifyAndCapture(_ context.Context, id string) (*commerce.ServiceOrder, error) {
	s.verifyID = id
	return &commerce.ServiceOrder{ID: id, State: commerce.ServiceOrderCaptured}, s.verifyErr
}

func (s *runtimeStub) Reconcile(_ context.Context, id string) (*commerce.ServiceOrder, error) {
	s.reconcileID = id
	return &commerce.ServiceOrder{ID: id, State: commerce.ServiceOrderReconciled}, s.reconcileErr
}

func (s *runtimeStub) Refund(_ context.Context, id string) (*commerce.ServiceOrder, error) {
	s.refundID = id
	return &commerce.ServiceOrder{ID: id, State: commerce.ServiceOrderRefunded}, nil
}

type offerStub struct{}

func (offerStub) ResolveServiceOrderQuote(context.Context, string, int) (servicequote.Quote, error) {
	return servicequote.Quote{OfferID: "company-market-scan", OfferVersion: 1, AmountMinor: 4900, Currency: "USD", X402PriceID: "company-market-scan-v1"}, nil
}

func newTestHandler(t *testing.T, rt Runtime) *Handler {
	t.Helper()
	h, err := NewHandler(Dependencies{Runtime: rt, Offers: offerStub{}, TestMode: true})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func request(t *testing.T, h http.Handler, method, path, body string, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host = "127.0.0.1:8080"
	req.RemoteAddr = remote
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestNewHandlerRequiresTestModeAndCanonicalOfferSource(t *testing.T) {
	rt := &runtimeStub{}
	if _, err := NewHandler(Dependencies{Runtime: rt, Offers: offerStub{}}); err == nil {
		t.Fatal("production-mode handler was constructed")
	}
	if _, err := NewHandler(Dependencies{Runtime: rt, TestMode: true}); err == nil {
		t.Fatal("handler without canonical offer source was constructed")
	}
}

func TestBeginUsesOfferIdentityAndPassesNoCallerPrice(t *testing.T) {
	rt := &runtimeStub{}
	h := newTestHandler(t, rt)
	body := `{"offer_id":"company-market-scan","offer_version":1,"door":"mcp","idempotency_key":"mcp-job-1","job_input":{"company":"Acme"},"payment_signature":"test-signature"}`
	rec := request(t, h, http.MethodPost, "/api/v1/service-orders", body, "127.0.0.1:45000")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if rt.beginCalls != 1 || rt.beginRequest.OfferID != "company-market-scan" || rt.beginRequest.OfferVersion != 1 || rt.beginRequest.Door != "mcp" || rt.beginRequest.IdempotencyKey != "mcp-job-1" {
		t.Fatalf("unexpected request passed to runtime: %+v", rt.beginRequest)
	}
	if got := string(rt.beginRequest.JobInput); got != `{"company":"Acme"}` {
		t.Fatalf("job_input = %s", got)
	}
	var response map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response["amount_minor"] != float64(4900) || response["mode"] != "sandbox" || response["job_id"] != "job-1" {
		t.Fatalf("canonical price or durable identity missing: %v", response)
	}
}

func TestOfferProjectionUsesCanonicalOfferSourceAndDoesNotCache(t *testing.T) {
	h := newTestHandler(t, &runtimeStub{})
	rec := request(t, h, http.MethodGet, "/api/v1/service-orders/offer?offer_id=company-market-scan&offer_version=1", "", "127.0.0.1:45000")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}
	var got offerResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got != (offerResponse{OfferID: "company-market-scan", OfferVersion: 1, AmountMinor: 4900, Currency: "USD"}) {
		t.Fatalf("offer = %+v", got)
	}
}

func TestOfferProjectionRejectsAmbiguousQueryAndNonLoopback(t *testing.T) {
	h := newTestHandler(t, &runtimeStub{})
	for _, tc := range []struct {
		path, remote string
		want         int
	}{
		{"?offer_id=company-market-scan&offer_version=1&amount_minor=1", "127.0.0.1:45000", http.StatusBadRequest},
		{"?offer_id=company-market-scan&offer_version=01", "127.0.0.1:45000", http.StatusBadRequest},
		{"?offer_id=company-market-scan&offer_version=1&offer_id=%", "127.0.0.1:45000", http.StatusBadRequest},
		{"?offer_id=company-market-scan&offer_version=0", "127.0.0.1:45000", http.StatusBadRequest},
		{"?offer_id=company-market-scan&offer_version=1", "192.0.2.10:45000", http.StatusForbidden},
	} {
		rec := request(t, h, http.MethodGet, "/api/v1/service-orders/offer"+tc.path, "", tc.remote)
		if rec.Code != tc.want {
			t.Errorf("query %q remote %s: status %d want %d", tc.path, tc.remote, rec.Code, tc.want)
		}
	}
}

func TestBeginRejectsPriceFieldsUnknownFieldsAndOversizedJSON(t *testing.T) {
	for _, body := range []string{
		`{"offer_id":"a","offer_id":"b","offer_version":1,"door":"browser","idempotency_key":"k"}`,
		`{"offer_id":"a","offer_version":1,"door":"browser","idempotency_key":"k","DOOR":"mcp"}`,
		`{"offer_id":"a","offer_version":1,"door":"browser","idempotency_key":"k","job_input":null}`,
		`{"offer_id":"a","offer_version":1,"door":"browser","idempotency_key":"k","job_input":{},"job_input":{}}`,
		`{"offer_id":"company-market-scan","offer_version":1,"door":"browser","idempotency_key":"k","amount_minor":1}`,
		`{"offer_id":"company-market-scan","offer_version":1,"door":"browser","idempotency_key":"k","unexpected":true}`,
		`{"offer_id":"company-market-scan","offer_version":1,"door":"browser","idempotency_key":"k"} {}`,
		`{"offer_id":"company-market-scan","offer_version":1,"door":"browser","idempotency_key":"k","job_input":"` + strings.Repeat("x", maxRequestBytes) + `"}`,
	} {
		rt := &runtimeStub{}
		rec := request(t, newTestHandler(t, rt), http.MethodPost, "/api/v1/service-orders", body, "127.0.0.1:45000")
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body was not rejected: status=%d body=%s", rec.Code, rec.Body.String())
		}
		if rt.beginCalls != 0 {
			t.Errorf("invalid body reached runtime")
		}
	}
}

func TestRoutesReadVerifyCaptureAndReconcileStableOrderID(t *testing.T) {
	rt := &runtimeStub{}
	router := mux.NewRouter()
	newTestHandler(t, rt).RegisterRoutes(router)
	for _, tc := range []struct {
		method, path string
		state        string
	}{
		{http.MethodGet, "/api/v1/service-orders/order-abc", "get"},
		{http.MethodPost, "/api/v1/service-orders/order-abc/verify-capture", "verify"},
		{http.MethodPost, "/api/v1/service-orders/order-abc/reconcile", "reconcile"},
		{http.MethodPost, "/api/v1/service-orders/order-abc/refund", "refund"},
	} {
		rec := request(t, router, tc.method, tc.path, "", "127.0.0.1:45000")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: status %d: %s", tc.path, rec.Code, rec.Body.String())
		}
	}
	if rt.getID != "order-abc" || rt.verifyID != "order-abc" || rt.reconcileID != "order-abc" || rt.refundID != "order-abc" {
		t.Fatalf("order identity changed: %+v", rt)
	}
}

func TestResultIsOnlyAvailableAfterReconciliationAndIsReturnedAsMarkdown(t *testing.T) {
	order := &commerce.ServiceOrder{ID: "order-1", JobID: "job-1", OfferID: "company-market-scan", OfferVersion: 1, State: commerce.ServiceOrderReconciled}
	rt := &runtimeStub{order: order}
	h, err := NewHandler(Dependencies{Runtime: rt, Offers: offerStub{}, Results: resultReaderStub{result: DeliveryResult{Format: "markdown", Body: []byte("# Order result\n")}}, TestMode: true})
	if err != nil {
		t.Fatal(err)
	}
	rec := request(t, h, http.MethodGet, "/api/v1/service-orders/order-1/result", "", "127.0.0.1:45000")
	if rec.Code != http.StatusOK || rec.Body.String() != "# Order result\n" || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("result response = %d %q %v", rec.Code, rec.Body.String(), rec.Header())
	}
	if !strings.Contains(rec.Header().Get("Content-Disposition"), "company-market-scan-job-1.md") || rec.Header().Get("X-Content-SHA256") == "" {
		t.Fatalf("result response lacks a stable filename and digest: %v", rec.Header())
	}

	order.State = commerce.ServiceOrderLedgerPending
	rec = request(t, h, http.MethodGet, "/api/v1/service-orders/order-1/result", "", "127.0.0.1:45000")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "only after reconciliation") {
		t.Fatalf("unreconciled result response = %d %s", rec.Code, rec.Body.String())
	}
}

func TestTransportEnforcesLoopbackAndEmptyActionBodies(t *testing.T) {
	rt := &runtimeStub{}
	h := newTestHandler(t, rt)
	if rec := request(t, h, http.MethodPost, "/api/v1/service-orders", `{}`, "192.0.2.10:45000"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback begin status = %d", rec.Code)
	}
	if rec := request(t, h, http.MethodPost, "/api/v1/service-orders/order-1/verify-capture", `{"capture":true}`, "127.0.0.1:45000"); rec.Code != http.StatusBadRequest {
		t.Fatalf("action body status = %d", rec.Code)
	}
	if rec := request(t, h, http.MethodPost, "/api/v1/service-orders/order-1/refund", "", "192.0.2.10:45000"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback refund status = %d", rec.Code)
	}
	if rec := request(t, h, http.MethodPost, "/api/v1/service-orders/order-1/refund", `{"amount_minor":5}`, "127.0.0.1:45000"); rec.Code != http.StatusBadRequest {
		t.Fatalf("refund body status = %d", rec.Code)
	}
	if rt.beginCalls != 0 || rt.verifyID != "" || rt.refundID != "" {
		t.Fatalf("unsafe request reached runtime: %+v", rt)
	}
}

func TestServiceErrorsMapConflictAndNotFound(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want int
	}{{commerce.ErrTreasuryX402Unavailable, http.StatusServiceUnavailable}, {commerce.ErrServiceOrderIdempotencyConflict, http.StatusConflict}, {sql.ErrNoRows, http.StatusNotFound}} {
		rt := &runtimeStub{beginErr: tc.err}
		rec := request(t, newTestHandler(t, rt), http.MethodPost, "/api/v1/service-orders", `{"offer_id":"x","offer_version":1,"door":"browser","idempotency_key":"k"}`, "127.0.0.1:45000")
		if rec.Code != tc.want {
			t.Errorf("error %v status=%d want %d", tc.err, rec.Code, tc.want)
		}
	}
}

func TestTransportRequiresDirectLocalOriginOnBothMounts(t *testing.T) {
	h := newTestHandler(t, &runtimeStub{})
	router := mux.NewRouter()
	h.RegisterRoutes(router)
	for _, handler := range []http.Handler{h, router} {
		for _, test := range []struct {
			host, header, value string
			want                int
		}{
			{"localhost:4100", "Origin", "http://localhost:4100", http.StatusOK},
			{"[::1]:4100", "Sec-Fetch-Site", "same-origin", http.StatusOK},
			{"remote.invalid", "", "", http.StatusForbidden},
			{"127.0.0.1:4100", "Forwarded", "for=198.51.100.7", http.StatusForbidden},
			{"127.0.0.1:4100", "X-Forwarded-For", "198.51.100.7", http.StatusForbidden},
			{"127.0.0.1:4100", "Origin", "https://remote.invalid", http.StatusForbidden},
			{"127.0.0.1:4100", "Origin", "http://127.0.0.1:4200", http.StatusForbidden},
			{"127.0.0.1:4100", "Sec-Fetch-Site", "cross-site", http.StatusForbidden},
		} {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/service-orders/offer?offer_id=company-market-scan&offer_version=1", nil)
			req.Host, req.RemoteAddr = test.host, "[::1]:40000"
			if test.header != "" {
				req.Header.Set(test.header, test.value)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != test.want || rec.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%+v got %d with %v", test, rec.Code, rec.Header())
			}
		}
	}
}

type availableOffer struct{ err error }

func (o availableOffer) ResolveServiceOrderQuote(_ context.Context, id string, version int) (servicequote.Quote, error) {
	return servicequote.Quote{OfferID: id, OfferVersion: version, AmountMinor: 375, Currency: "USD"}, o.err
}

func TestOfferAvailabilityUsesCanonicalPriceAndNoCheckout(t *testing.T) {
	const base = "/api/v1/service-orders/availability?offer_id="
	const version = "&offer_version=1"
	rt := &runtimeStub{capacity: verification.Capacity{Status: "busy", Slots: 2, Available: 0}}
	h, err := NewHandler(Dependencies{Runtime: rt, Offers: availableOffer{}, TestMode: true})
	if err != nil {
		t.Fatal(err)
	}
	query := func(offer string) *httptest.ResponseRecorder {
		return request(t, h, http.MethodGet, base+offer+version, "", "127.0.0.1:3210")
	}
	rec := query(commerce.WebsiteVerificationOffer)
	var data struct {
		offerResponse
		Mode     string                `json:"mode"`
		Capacity verification.Capacity `json:"capacity"`
	}
	if rec.Code != 200 || rec.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(rec.Body.Bytes(), &data) != nil || data.Mode != "sandbox" || data.AmountMinor != 375 || data.Currency != "USD" || data.OfferID != commerce.WebsiteVerificationOffer || data.OfferVersion != 1 || data.Capacity != rt.capacity {
		t.Fatalf("unexpected availability %d %s", rec.Code, rec.Body.String())
	}
	if rec = query("company-market-scan"); rec.Code != 404 {
		t.Fatalf("unsupported offer %d", rec.Code)
	}
	h.deps.Offers = availableOffer{err: errors.New("private price source address")}
	if rec = query(commerce.WebsiteVerificationOffer); rec.Code != 503 || strings.Contains(rec.Body.String(), "private") {
		t.Fatalf("missing price returned %d %s", rec.Code, rec.Body.String())
	}
	if rt.beginCalls != 0 || rt.verifyID != "" || rt.reconcileID != "" {
		t.Fatal("availability changed an order")
	}
}

func TestTransportRecoveryIsAReadDuringCapacityAndPriceOutage(t *testing.T) {
	rt := &runtimeStub{order: &commerce.ServiceOrder{ID: "known", State: commerce.ServiceOrderReconciled}}
	h := newTestHandler(t, rt)
	const key = `{"idempotency_key":"lost"}`
	for _, tc := range []struct {
		body, suffix string
		storage      error
		status       int
	}{
		{key, "", nil, 200},
		{key, "", sql.ErrNoRows, 404},
		{key, "", errors.New("private database failure"), 503},
		{`{"idempotency_key":"lost","idempotency_key":"second"}`, "", nil, 400},
		{`{"idempotency_key":"lost","payment_signature":"forbidden"}`, "", nil, 400},
		{key, "?key=lost", nil, 400},
		{`{"idempotency_key":null}`, "", nil, 400},
	} {
		rt.getErr = tc.storage
		req := httptest.NewRequest(http.MethodPost, "/api/v1/service-orders/recover"+tc.suffix, strings.NewReader(tc.body))
		req.Host = "127.0.0.1:8080"
		req.RemoteAddr = "127.0.0.1:9000"
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+strings.Repeat("a", 64))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != tc.status || rec.Header().Get("Cache-Control") != "no-store" || rec.Header().Get("Payment-Required") != "" || strings.Contains(rec.Body.String(), "private database") || rt.beginCalls != 0 || rt.verifyID != "" || rt.reconcileID != "" {
			t.Fatalf("lookup returned %d, want %d with no checkout work", rec.Code, tc.status)
		}
	}
}

func (s *runtimeStub) CancelVerification(_ context.Context, id, buyer string) (*commerce.ServiceOrder, error) {
	return &commerce.ServiceOrder{ID: id, State: commerce.ServiceOrderVoided}, nil
}
func (s *runtimeStub) RequestX402RefundReview(_ context.Context, id, buyer string) (*commerce.X402RefundReview, error) {
	return &commerce.X402RefundReview{OrderID: id, Status: "requested"}, nil
}

func TestServiceOrderErrorsDoNotExposeProviderOrStoreDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		cause error
		want  int
	}{
		{errors.New("internal store diagnostic"), 422},
		{errors.Join(commerce.ErrServiceOrderRefundPending, errors.New("provider diagnostic")), 503},
		{errors.Join(commerce.ErrServiceOrderBuyerProof, errors.New("unknown diagnostic")), 403},
		{errors.Join(commerce.ErrVerificationGone, errors.New("unknown diagnostic")), 410},
	} {
		rec := httptest.NewRecorder()
		writeServiceError(rec, tc.cause)
		if rec.Code != tc.want || strings.Contains(rec.Body.String(), "diagnostic") {
			t.Errorf("error boundary returned %d %s", rec.Code, rec.Body)
		}
	}
}

func TestRehearsalOfferDiscovery(t *testing.T) {
	h := newTestHandler(t, &runtimeStub{})
	for path, method := range map[string]string{
		"/api/v1/service-orders/offer": http.MethodGet,
		"/api/v1/service-orders":       http.MethodPost,
	} {
		rec := request(t, h, http.MethodOptions, path, "", "127.0.0.1:45000")
		if rec.Code != http.StatusNoContent || rec.Header().Get("Allow") != method+", OPTIONS" || rec.Body.Len() != 0 || rec.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: got %d %v %s", path, rec.Code, rec.Header(), rec.Body.String())
		}
		remote := request(t, h, http.MethodOptions, path, "", "192.0.2.1:45000")
		if remote.Code != http.StatusForbidden || remote.Header().Get("Allow") != "" {
			t.Errorf("nonlocal discovery for %s: %d", path, remote.Code)
		}
	}
}
