//go:build lpbs_rehearsal

package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	shared "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"github.com/vrooli/vrooli/scenarios/offer-desk/servicequote"
	"google.golang.org/protobuf/encoding/protojson"
	"landing-page-business-suite-api/handlers/serviceorders"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/metrics"
)

type testFilingBriefOffers struct {
	canonical servicequote.Source
}

func (s testFilingBriefOffers) ResolveServiceOrderQuote(ctx context.Context, id string, version int) (servicequote.Quote, error) {
	if id == "filing-brief" && version == 1 {
		return servicequote.Quote{OfferID: id, OfferVersion: version, AmountMinor: 3300, Currency: "USD"}, nil
	}
	return s.canonical.ResolveServiceOrderQuote(ctx, id, version)
}

type artifactJourneyLedger struct{ captures int }

func (l *artifactJourneyLedger) IngestSandboxCapture(_ context.Context, message *shared.MoneyEvent) (commerce.ServiceOrderLedgerReceipt, error) {
	l.captures++
	external := message.GetExternalId()
	return commerce.ServiceOrderLedgerReceipt{ExternalID: external, PostingID: "fixture-posting:" + external, ReceiptID: "fixture-receipt:" + external}, nil
}

func TestPS2InputSpecificResultsSurviveReaderRestart(t *testing.T) {
	ctx := t.Context()
	db := setupTestDB(t)
	root := t.TempDir()
	verifier, err := serviceorders.NewRehearsalFileVerifier(root)
	if err != nil {
		t.Fatal(err)
	}
	ledger := &artifactJourneyLedger{}
	provider := commerce.NewLocalTestServiceOrderProvider()
	options := commerce.ServiceOrderSandboxOptions{
		DB: db, Provider: provider, Bindings: []commerce.ServiceOrderBinding{commerce.CompanyMarketScanBinding(verifier, false)}, Ledger: ledger,
		LedgerTarget: commerce.ServiceOrderLedgerTarget{FixtureID: "money-ledger-test-sqlite:artifact-journey", AdapterID: "fixture", BookID: "fixture", RevenueAccountID: "fixture"},
	}
	runtime, err := commerce.NewServiceOrderSandbox(options)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.SupportsOffer("filing-brief", 1) {
		t.Fatal("an unsigned private fixture must not appear in the default runtime")
	}
	options.Bindings = append(options.Bindings, commerce.ServiceOrderBinding{
		OfferID: "filing-brief", Version: 1, Verifier: verifier,
		Validate: func(input json.RawMessage) error {
			var fields map[string]string
			if json.Unmarshal(input, &fields) != nil || len(fields) != 1 || fields["issuer"] != "NVDA" {
				return errors.New("filing brief fixture requires issuer NVDA")
			}
			return nil
		},
	})
	runtime, err = commerce.NewServiceOrderSandbox(options)
	if err != nil {
		t.Fatal(err)
	}
	offerDesk := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"offer":{"checkout_mode":"test","operator_approval":"pending","legal":{"status":"open"},"id":"company-market-scan","version":1,"proposed_price":{"amount_minor":4900,"currency":"USD"},"x402_price_id":"company-market-scan-v1"}}`))
	}))
	defer offerDesk.Close()
	canonical, err := servicequote.NewClient(offerDesk.URL, offerDesk.Client())
	if err != nil {
		t.Fatal(err)
	}
	offers := testFilingBriefOffers{canonical: canonical}
	if _, err := runtime.BeginFromOffer(ctx, offers, commerce.ServiceOrderOfferRequest{
		OfferID: "filing-brief", OfferVersion: 1, Door: commerce.ServiceOrderDoorBrowser,
		IdempotencyKey: "wrong-intake", JobInput: json.RawMessage(`{"sector":"NVIDIA"}`),
	}); err == nil || !strings.Contains(err.Error(), "requires issuer NVDA") {
		t.Fatalf("second binding accepted the first offer's intake shape: %v", err)
	}
	type completed struct {
		order *commerce.ServiceOrder
		label string
		body  []byte
	}
	var orders []completed
	for _, sample := range []struct {
		offerID, subject, inputField, input, filename, marker string
	}{
		{"company-market-scan", "Apple FY2026 public filings", "sector", "Apple FY2026 public filings", "apple.md", "Services reached about 25.7%"},
		{"company-market-scan", "NVIDIA FY2026 public filings", "sector", "NVIDIA FY2026 public filings", "nvidia.md", "Data Center revenue of $193.737B"},
		{"filing-brief", "NVIDIA revenue concentration", "issuer", "NVDA", "filing-brief.md", "Data Center revenue of $193.737B"},
	} {
		input, err := json.Marshal(map[string]string{sample.inputField: sample.input})
		if err != nil {
			t.Fatal(err)
		}
		order, err := runtime.BeginFromOffer(ctx, offers, commerce.ServiceOrderOfferRequest{
			OfferID: sample.offerID, OfferVersion: 1, Door: commerce.ServiceOrderDoorBrowser,
			IdempotencyKey: "restart-delivery-" + sample.filename, JobInput: input,
		})
		if err != nil {
			t.Fatal(err)
		}
		// A job without its checked output must stop before payment capture.
		pending, err := runtime.VerifyAndCapture(ctx, order.ID)
		if err == nil || pending != nil || ledger.captures != len(orders) {
			t.Fatalf("missing job output advanced toward settlement: order=%+v err=%v", pending, err)
		}
		source := sample.filename
		if sample.offerID == "filing-brief" {
			source = "nvidia.md"
		}
		frozen, err := os.ReadFile(filepath.Join("..", "docs", "ps4", "r2-company-report-samples", source))
		if err != nil || !strings.Contains(string(frozen), sample.marker) {
			t.Fatalf("frozen reference %s lacks its distinct expected finding: %v", sample.filename, err)
		}
		report := fmt.Sprintf("# Filing research rehearsal\n\n## Scope\nOrder-specific brief for %s. Source evidence is frozen for this local run.\n\n## Not checked\nNew filings, competitor data, and information outside the frozen source.\n\n%s", sample.subject, frozen)
		artifact := serviceorders.FileDeliveryManifest{JobID: order.JobID, OfferID: sample.offerID, OfferVersion: 1, JobInput: input, Report: report}
		encoded, err := json.Marshal(artifact)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, order.JobID+".json"), encoded, 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := runtime.VerifyAndCapture(ctx, order.ID); err != nil {
			t.Fatal(err)
		}
		reconciled, err := runtime.Reconcile(ctx, order.ID)
		if err != nil || reconciled.State != commerce.ServiceOrderReconciled {
			t.Fatalf("reconcile output-bound order: %+v %v", reconciled, err)
		}
		orders = append(orders, completed{order: reconciled, label: sample.filename, body: []byte(report)})
	}
	if ledger.captures != 3 || sha256.Sum256(orders[0].body) == sha256.Sum256(orders[1].body) || orders[2].order.AmountMinor != 3300 {
		t.Fatal("expected separate input-specific results and distinct second offer pricing")
	}
	restarted, err := serviceorders.NewRehearsalFileVerifier(root)
	if err != nil {
		t.Fatal(err)
	}
	for i := range options.Bindings {
		options.Bindings[i].Verifier = restarted
	}
	readerRuntime, err := commerce.NewServiceOrderSandbox(options)
	if err != nil {
		t.Fatal(err)
	}
	handler, err := serviceorders.NewHandler(serviceorders.Dependencies{Runtime: readerRuntime, Offers: offers, Results: restarted, TestMode: true})
	if err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	handler.RegisterRoutes(router)
	for _, done := range orders {
		for range 2 {
			request := httptest.NewRequest(http.MethodGet, "/api/v1/service-orders/"+done.order.ID+"/result", nil)
			request.Host = "127.0.0.1:8080"
			request.RemoteAddr = "127.0.0.1:40000"
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			digest := fmt.Sprintf("%x", sha256.Sum256(done.body))
			if response.Code != http.StatusOK || response.Body.String() != string(done.body) || response.Header().Get("X-Content-SHA256") != digest {
				t.Fatalf("restarted reader changed output for %s: status=%d", done.label, response.Code)
			}
			if !strings.Contains(response.Header().Get("Content-Disposition"), done.order.OfferID+"-"+done.order.JobID+".md") {
				t.Fatal("result download name did not retain offer identity")
			}
		}
		t.Logf("input=%s job=%s verified=%s sha256=%x replay_unchanged=true", done.label, done.order.JobID, done.order.VerificationID, sha256.Sum256(done.body))
		if dir := os.Getenv("LPBS_PS2_DELIVERY_EVIDENCE"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, "delivered-"+done.label), done.body, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	report, err := metrics.NewService(db).GetBusinessDigest(ctx, 30)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]int64{"company-market-scan": 2, "filing-brief": 1}
	for _, result := range report.GetCommerceFunnels() {
		if count, ok := expected[result.GetKey()]; !ok || len(result.Steps) != 5 || result.Steps[4].GetValue() != count || result.GetMode() != "test" {
			t.Fatalf("unexpected reported offer or delivered count: %+v", result)
		}
		delete(expected, result.GetKey())
	}
	if len(expected) != 0 {
		t.Fatalf("missing reporting cohorts: %v", expected)
	}
	if dir := os.Getenv("LPBS_PS2_DELIVERY_EVIDENCE"); dir != "" {
		payload, err := protojson.MarshalOptions{Indent: "  "}.Marshal(report)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "second-offer-digest.json"), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
