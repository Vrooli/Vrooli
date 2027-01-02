//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/commerce"
)

func TestServiceOrderMarketScanAcceptsExactIssuedResultBeforeSameOrderRefund(t *testing.T) {
	ctx := t.Context()
	db := newSpineDB(t).db
	fixture := startFundingLedger(t)
	writer, err := commerce.NewMoneyLedgerTestServiceWriter(fixture["url"], serviceOrderJourneyToken(fixture["landing_page_token"]), nil)
	if err != nil {
		t.Fatal(err)
	}
	staging := t.TempDir()
	verifier, err := serviceorders.NewRehearsalFileVerifier(staging)
	if err != nil {
		t.Fatal(err)
	}
	provider := &refundProviderWithLostReply{LocalTestServiceOrderProvider: commerce.NewLocalTestServiceOrderProvider()}
	options := commerce.ServiceOrderSandboxOptions{
		DB: db, Provider: provider, Bindings: []commerce.ServiceOrderBinding{commerce.CompanyMarketScanBinding(verifier, true)}, Ledger: writer,
		LedgerTarget: commerce.ServiceOrderLedgerTarget{
			FixtureID: fixture["fixture_id"], AdapterID: fixture["adapter"], BookID: fixture["book"],
			RevenueAccountID: fixture["service_order_revenue"],
		},
	}
	service, err := commerce.NewServiceOrderSandbox(options)
	if err != nil {
		t.Fatal(err)
	}
	offer := loadCompanyMarketScan(t)
	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"offer": offer})
	}))
	defer catalog.Close()
	offers, err := servicequote.NewClient(catalog.URL, catalog.Client())
	if err != nil {
		t.Fatal(err)
	}
	handler, err := serviceorders.NewHandler(serviceorders.Dependencies{Runtime: service, Offers: offers, Results: verifier, TestMode: true})
	if err != nil {
		t.Fatal(err)
	}

	const orders = "/api/v1/service-orders"
	buyer, other := strings.Repeat("a", 64), strings.Repeat("b", 64)
	call := func(method, path, body, bearer string, status int) *httptest.ResponseRecorder {
		t.Helper()
		request := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		request.Host = "127.0.0.1:8080"
		request.RemoteAddr = "127.0.0.1:45678"
		if bearer != "" {
			request.Header.Set("Authorization", "Bearer "+bearer)
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		if response.Code != status {
			t.Fatalf("%s %s: HTTP %d, want %d: %s", method, path, response.Code, status, response.Body)
		}
		return response
	}
	const sector = "Upload-only customer file requests for Microsoft 365 and Dropbox"
	begin := func(key string) string {
		return marshalServiceOrderJSON(t, map[string]any{
			"offer_id": "company-market-scan", "offer_version": 1, "door": commerce.ServiceOrderDoorBrowser,
			"idempotency_key": key, "job_input": map[string]string{"sector": sector},
		})
	}
	call(http.MethodPost, orders, begin("market-scan-accept"), "", http.StatusForbidden)
	response := call(http.MethodPost, orders, begin("market-scan-accept"), buyer, http.StatusOK)
	order := decodeServiceOrderHTTPResponse(t, response.Body.Bytes())
	if order.AmountMinor != 4900 || order.State != commerce.ServiceOrderAuthorized || order.Mode != "sandbox" {
		t.Fatalf("unexpected exact order: %+v", order)
	}
	response = call(http.MethodPost, orders, begin("another-buyer"), buyer, http.StatusConflict)
	if strings.Contains(response.Body.String(), "pq:") ||
		!strings.Contains(response.Body.String(), commerce.ErrServiceOrderBuyerBindingConflict.Error()) {
		t.Fatalf("the second-order conflict must return a public error, got %s", response.Body)
	}
	response = call(http.MethodPost, orders, begin("another-buyer"), other, http.StatusOK)
	otherOrder := decodeServiceOrderHTTPResponse(t, response.Body.Bytes())
	base := orders + "/" + order.ID
	accept := base + "/accept"

	report := []byte("# Comparison\n\n## Scope\nCompare public help on upload-only requests.\n\n" +
		"## Sources\nReview the documented steps for keeping a sender outside the destination folder, " +
		"using https://example.com/reference as a test fixture.\n\n## Not checked\nTenant settings and real file delivery.\n")
	if path := os.Getenv("O14_MARKET_SCAN_REPORT_PATH"); path != "" {
		report, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
	}
	digest := sha256Hex(report)
	ack := marshalServiceOrderJSON(t, map[string]string{"result_sha256": digest})
	call(http.MethodPost, accept, ack, buyer, http.StatusConflict)
	manifest, err := json.Marshal(serviceorders.FileDeliveryManifest{
		JobID: order.JobID, OfferID: order.OfferID, OfferVersion: order.OfferVersion, JobInput: order.JobInput, Report: string(report),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, order.JobID+".json"), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	call(http.MethodPost, base+"/verify-capture", "", buyer, http.StatusOK)
	response = call(http.MethodPost, base+"/reconcile", "", buyer, http.StatusOK)
	captured := decodeServiceOrderHTTPResponse(t, response.Body.Bytes())
	call(http.MethodPost, accept, ack, buyer, http.StatusConflict)
	response = call(http.MethodGet, base+"/result", "", buyer, http.StatusOK)
	if !bytes.Equal(response.Body.Bytes(), report) || response.Header().Get("X-Content-SHA256") != digest {
		t.Fatal("issued result did not match the checked report")
	}
	call(http.MethodPost, accept, ack, "", http.StatusForbidden)
	call(http.MethodPost, accept, ack, other, http.StatusForbidden)
	call(http.MethodPost, orders+"/"+otherOrder.ID+"/accept", ack, buyer, http.StatusForbidden)
	call(http.MethodPost, accept, `{"result_sha256":"`+strings.Repeat("1", 64)+`"}`, buyer, http.StatusUnprocessableEntity)
	call(http.MethodPost, accept, `{"result_sha256":"`+digest+`","accepted_at":"yesterday"}`, buyer, http.StatusBadRequest)
	response = call(http.MethodPost, accept, ack, buyer, http.StatusOK)
	var accepted commerce.ServiceOrderResultAcceptance
	if err := json.Unmarshal(response.Body.Bytes(), &accepted); err != nil ||
		accepted.OrderID != order.ID || accepted.ResultSHA256 != digest || accepted.ReceiptID == "" ||
		accepted.AcceptedAt.IsZero() || accepted.Mode != "sandbox" {
		t.Fatalf("invalid exact acceptance receipt %+v, error %v", accepted, err)
	}
	fresh, err := commerce.NewServiceOrderSandbox(options)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := fresh.AcceptResult(ctx, order.ID, buyer, digest)
	if err != nil || *replayed != accepted {
		t.Fatalf("acceptance replay changed durable receipt %+v, error %v", replayed, err)
	}

	// The provider loses its first reply after accepting the refund request.
	// Acceptance remains historical, and retrying it cannot restore delivery.
	call(http.MethodPost, base+"/refund", "", buyer, http.StatusServiceUnavailable)
	call(http.MethodPost, accept, ack, buyer, http.StatusConflict)
	call(http.MethodGet, base+"/result", "", buyer, http.StatusConflict)
	response = call(http.MethodPost, base+"/refund", "", buyer, http.StatusOK)
	refunded := decodeServiceOrderHTTPResponse(t, response.Body.Bytes())
	if refunded.State != commerce.ServiceOrderRefunded || refunded.CaptureID != captured.CaptureID ||
		refunded.LedgerReceiptID != captured.LedgerReceiptID || refunded.RefundReceiptID == "" {
		t.Fatalf("refund changed capture or omitted same-order remedy: %+v", refunded)
	}
	call(http.MethodPost, accept, ack, buyer, http.StatusConflict)
	var count int
	var storedDigest string
	if err := db.QueryRowContext(ctx, `SELECT count(*), max(payload_sha256)
		FROM service_order_events WHERE order_id=$1 AND event_kind='result_accepted'`, order.ID).Scan(&count, &storedDigest); err != nil ||
		count != 1 || storedDigest != digest {
		t.Fatalf("expected the original acceptance after refund: %d %s %v", count, storedDigest, err)
	}
	postings, err := listJourneyLedgerPostings(ctx, fixture, 10)
	if err != nil {
		t.Fatal(err)
	}
	amounts := make(map[string]int64)
	for _, posting := range postings.Msg.GetPostings() {
		amounts[posting.GetId()] = posting.GetEvent().GetAmountMinor()
	}
	if len(amounts) != 2 || amounts[captured.LedgerPostingID] != 4900 || amounts[refunded.RefundPostingID] != -4900 {
		t.Fatalf("expected one isolated $49 capture and refund: %v", amounts)
	}
	t.Logf("sandbox order %s accepted %d exact bytes at %s, receipt %s, digest %s; same-order refund %s",
		order.ID, len(report), accepted.AcceptedAt, accepted.ReceiptID, digest, refunded.RefundReceiptID)
}
