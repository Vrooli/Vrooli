package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	apihttp "github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	lpbsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1"
	ingestpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest"
	ingestconnect "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/ingest/ingest_v1connect"
	sharedpb "github.com/vrooli/vrooli/packages/proto/gen/go/money-ledger/v1/shared"
	"google.golang.org/protobuf/types/known/timestamppb"
	billinghttp "landing-page-business-suite-api/handlers/commerce"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

type cf9RoutedBundleReader struct{}

func (cf9RoutedBundleReader) GetBundleProduct() (*commerce.BundleProduct, error) {
	return &commerce.BundleProduct{CreditsPerUsd: 1000}, nil
}

type cf9RoutedLedgerSink struct {
	ingestconnect.IngestServiceHandler
	mu       sync.Mutex
	postings map[string]*sharedpb.Posting
	calls    []*sharedpb.MoneyEvent
}

func (s *cf9RoutedLedgerSink) IngestEvent(_ context.Context, request *connect.Request[ingestpb.IngestEventRequest]) (*connect.Response[ingestpb.IngestEventResponse], error) {
	if request.Header().Get("Authorization") != "Bearer cf9-local-ledger-writer" {
		return nil, connect.NewError(connect.CodeUnauthenticated, fmt.Errorf("missing local writer fixture identity"))
	}
	event := request.Msg.GetEvent()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.postings == nil {
		s.postings = map[string]*sharedpb.Posting{}
	}
	posting, duplicate := s.postings[event.GetExternalId()]
	if !duplicate {
		event.Id = "posting_cf9_routed"
		posting = &sharedpb.Posting{Id: event.Id, Actor: "landing-page-business-suite", Event: event}
		s.postings[event.GetExternalId()] = posting
	}
	s.calls = append(s.calls, event)
	return connect.NewResponse(&ingestpb.IngestEventResponse{
		Posting: posting, Duplicate: duplicate,
		Receipt: &ingestpb.Receipt{Id: "receipt_cf9_routed", Status: "succeeded", Read: 1, Written: 1, AdapterId: event.AdapterId, CreatedAt: timestamppb.Now()},
	}), nil
}

type cf9RoutedLedgerToken string

func (token cf9RoutedLedgerToken) Token(context.Context) (string, error) { return string(token), nil }

// TestCF9StripeAndCryptoUseTheRequestRoutedCommerceStore exercises the
// production Stripe checkout repository, signed webhook/reversal path and
// accepted crypto receipt repository against one LPBS test-mode pool. The
// primary database is checked independently for accidental leakage.
func TestCF9StripeAndCryptoUseTheRequestRoutedCommerceStore(t *testing.T) {
	primary := setupTestDB(t)
	routed, testURL := installCF9CommerceTestPool(t, primary)
	store := commerce.NewRequestRoutedStripeStore(primary, routed)
	testCtx := database.WithTestMode(context.Background())
	const accountID, email = "cf9-routed-account", "cf9-routed@example.test"
	if _, err := routed.ExecContext(testCtx, `INSERT INTO business_accounts(id,display_name,billing_email) VALUES($1,$2,$3)`, accountID, "CF9 routed fixture", email); err != nil {
		t.Fatal(err)
	}

	// Fixed test-mode catalog. The operator's active catalog can switch modes.
	const topupPriceID = "price_fixture_routed"
	plans := createTestPlanService(t, testBundle("business_suite", "test"), []planFileFormat{{
		StripePriceID: topupPriceID, PlanName: "Test credits", PlanTier: "credits", Kind: "credits_topup", BillingInterval: "one_time", Currency: "usd", AmountCents: 1000, DisplayEnabled: true,
	}})
	plan, err := plans.GetPlanByPriceID(topupPriceID)
	if err != nil || plan.AmountCents != 1000 || plan.Kind.String() != "PLAN_KIND_CREDITS_TOPUP" {
		t.Fatalf("load current CF9 test top-up plan=%+v error=%v", plan, err)
	}
	const checkoutID, paymentIntentID, chargeID = "cs_cf9_routed", "pi_cf9_routed", "ch_cf9_routed"
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/checkout/sessions" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":%q,"url":"http://stripe.test/cf9","status":"open","customer_email":%q,"customer":"cus_cf9_routed","amount_total":1000}`, checkoutID, email)
	}))
	t.Cleanup(provider.Close)
	service := NewStripeServiceWithSettings(store, plans, commerce.NewPaymentSettingsService(primary))
	service.UseHTTPClient(provider.Client())
	service.UseConfigLoader(func(context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{publishableKey: "pk_test_cf9_local", secretKey: "sk_test_cf9_local", webhookSecret: "whsec_cf9_local", hasPublishable: true, hasSecret: true, hasWebhook: true, source: "fixture", apiBase: provider.URL}, nil
	})
	if err := service.RefreshConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	checkoutHandler := billinghttp.NewConnectHandler(billinghttp.ConnectDependencies{
		Payments: service, ValidateEmail: ValidateEmail, PublicBaseURL: "https://cf9.example.test", UserID: func(context.Context) string { return "cf9-routed-user" },
		UserEmail: func(context.Context) string { return email },
		ResolveBusinessAccount: func(context.Context, string, string, string) (businessaccount.Account, error) {
			return businessaccount.Account{ID: accountID, BillingEmail: email}, nil
		},
	})
	created, err := checkoutHandler.CreateCheckoutSession(testCtx, connect.NewRequest(&lpbsv1.CreateCheckoutSessionRequest{
		PriceId: topupPriceID, CustomerEmail: email, SuccessUrl: "https://cf9.example.test/ok",
		CancelUrl: "https://cf9.example.test/cancel", SessionKind: lpbsv1.SessionKind_SESSION_KIND_CREDITS_TOPUP,
		BusinessAccountId: accountID, UtmContent: "pl_G8MumkG3LARfD_rvhou7yA", UtmSource: "youtube", UtmMedium: "organic_social", UtmCampaign: "aquila-first-customers", LandingPath: "/apps/aquila",
	}))
	if err != nil || created.Msg.GetSession().GetSessionId() != checkoutID {
		t.Fatalf("create routed checkout session=%v error=%v", created, err)
	}
	var placement string
	if err := routed.QueryRowContext(testCtx, "SELECT utm_content FROM checkout_sessions WHERE session_id=$1", checkoutID).Scan(&placement); err != nil || placement != "pl_G8MumkG3LARfD_rvhou7yA" {
		t.Fatalf("checkout lost placement in the request-scoped store: %v", err)
	}
	if err := postCF9SignedStripeEvent(billinghttp.Webhook(billingWebhookDependencies(service)), "whsec_cf9_local", map[string]any{
		"id": "evt_cf9_routed_paid", "type": "checkout.session.completed", "livemode": false,
		"data": map[string]any{"object": map[string]any{"id": checkoutID, "customer_email": email, "customer": "cus_cf9_routed", "payment_intent": paymentIntentID, "payment_status": "paid", "currency": "usd", "amount_total": 1000}},
	}); err != nil {
		t.Fatalf("signed checkout completion: %v", err)
	}

	fixtureBytes, err := os.ReadFile("internal/commerce/testdata/cf9/stripe-chargeback.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		SourceEvent struct {
			ID     string         `json:"id"`
			Type   string         `json:"type"`
			Object map[string]any `json:"object"`
		} `json:"source_event"`
	}
	if err := json.Unmarshal(fixtureBytes, &fixture); err != nil {
		t.Fatal(err)
	}
	fixture.SourceEvent.Object["payment_intent"] = paymentIntentID
	fixture.SourceEvent.Object["charge"] = chargeID
	webhook := billinghttp.Webhook(billingWebhookDependencies(service))
	chargeback := map[string]any{"id": fixture.SourceEvent.ID, "type": fixture.SourceEvent.Type, "livemode": false, "data": map[string]any{"object": fixture.SourceEvent.Object}}
	if err := postCF9SignedStripeEvent(webhook, "whsec_cf9_local", chargeback); err != nil {
		t.Fatalf("signed chargeback: %v", err)
	}
	if err := postCF9SignedStripeEvent(webhook, "whsec_cf9_local", chargeback); err != nil {
		t.Fatalf("exact chargeback replay: %v", err)
	}

	cryptoFixtureBytes, err := os.ReadFile("internal/commerce/testdata/cf9/crypto-no-chargeback.json")
	if err != nil {
		t.Fatal(err)
	}
	var cryptoFixture struct {
		Receipt struct {
			ID                  string `json:"id"`
			PostingID           string `json:"posting_id"`
			AcceptedBy          string `json:"accepted_by"`
			AtomicDelta         string `json:"atomic_delta"`
			ValuationCurrency   string `json:"valuation_currency"`
			Network             string `json:"network"`
			AssetID             string `json:"asset_id"`
			PayerIdentity       string `json:"payer_identity"`
			PayerAddress        string `json:"payer_address"`
			ValuationDeltaMinor int64  `json:"valuation_delta_minor"`
			NoChargeback        bool   `json:"no_chargeback"`
		} `json:"accepted_receipt"`
	}
	if err := json.Unmarshal(cryptoFixtureBytes, &cryptoFixture); err != nil {
		t.Fatal(err)
	}
	cryptoFixture.Receipt.PayerIdentity = "customer:cf9-routed"
	cryptoFixture.Receipt.PayerAddress = "0x00000000000000000000000000000000000000cf"
	const cryptoAccountID, cryptoEmail = "cf9-routed-crypto-account", "cf9-routed-crypto@example.test"
	if _, err := routed.ExecContext(testCtx, `INSERT INTO business_accounts(id,display_name,billing_email) VALUES($1,$2,$3)`, cryptoAccountID, "CF9 crypto fixture", cryptoEmail); err != nil {
		t.Fatal(err)
	}
	if _, err := routed.ExecContext(testCtx, `INSERT INTO crypto_payer_customer_bindings(payer_identity,payer_address,business_account_id,customer_email,enabled) VALUES($1,$2,$3,$4,TRUE)`, cryptoFixture.Receipt.PayerIdentity, cryptoFixture.Receipt.PayerAddress, cryptoAccountID, cryptoEmail); err != nil {
		t.Fatal(err)
	}
	if _, err := routed.ExecContext(testCtx, `INSERT INTO funding_source_policies(id,provider,source_kind,young_account_seconds,young_hold_seconds,young_cap_credits,mature_cap_credits) VALUES('cf9-routed-crypto-policy','money-ledger','crypto_topup',3600,3600,1000,10000)`); err != nil {
		t.Fatal(err)
	}
	receipt := &ingestpb.AcceptedCryptoReceipt{
		Id: cryptoFixture.Receipt.ID, PostingId: cryptoFixture.Receipt.PostingID, AcceptedBy: cryptoFixture.Receipt.AcceptedBy,
		AcceptedAt: timestamppb.Now(), Action: ingestpb.CryptoReceiptAction_CRYPTO_RECEIPT_ACTION_ORIGINAL,
		Source: &ingestpb.TreasuryReceiptLink{OperatorIdentity: "operator"}, AtomicDelta: cryptoFixture.Receipt.AtomicDelta, NoChargeback: true,
		Observation: &ingestpb.PreviewCryptoObservationRequest{Network: cryptoFixture.Receipt.Network, AssetId: cryptoFixture.Receipt.AssetID, AtomicAmount: cryptoFixture.Receipt.AtomicDelta, Decimals: 6, State: ingestpb.CryptoObservationState_CRYPTO_OBSERVATION_STATE_FINALIZED},
		Valuation:   &ingestpb.CryptoValuation{AmountMinor: cryptoFixture.Receipt.ValuationDeltaMinor, Currency: cryptoFixture.Receipt.ValuationCurrency, Basis: sharedpb.Basis_BASIS_OPERATOR_ASSERTED, BasisReference: "CF9 shared-store test fixture", ValuedAt: timestamppb.Now()},
		Attribution: &ingestpb.CryptoPayerAttribution{PayerAddress: cryptoFixture.Receipt.PayerAddress, PayerIdentity: cryptoFixture.Receipt.PayerIdentity},
	}
	cryptoGrant := &commerce.CryptoReceiptGrantService{DB: routed, Plans: cf9RoutedBundleReader{}, Wallet: commerce.NewCreditWalletService(store), LiveMode: false}
	cryptoLot, err := cryptoGrant.GrantAcceptedReceipt(testCtx, receipt)
	if err != nil {
		t.Fatalf("grant routed accepted crypto receipt: %v", err)
	}

	ledgerSink := &cf9RoutedLedgerSink{}
	ledgerPath, ledgerHandler := ingestconnect.NewIngestServiceHandler(ledgerSink)
	ledgerMux := http.NewServeMux()
	ledgerMux.Handle(ledgerPath, ledgerHandler)
	ledgerServer := httptest.NewServer(ledgerMux)
	t.Cleanup(ledgerServer.Close)
	sinkConfig := &commerce.FundingLedgerSinkConfig{AdapterID: "cf9-lpbs", BookID: "cf9-book", LossAccountID: "cf9-loss", RefundAccountID: "cf9-refund", FeeAccountID: "cf9-fee"}
	liveMode := false
	newUsageService := func(db *database.RoutedDB) *commerce.UsageService {
		return commerce.NewUsageServiceWithOptions(commerce.UsageServiceOptions{
			DB: db, Dialect: "postgres", LiveMode: &liveMode,
			FundingLedger: func(context.Context) (string, commerce.MoneyLedgerServiceOrderTokenSource, error) {
				return ledgerServer.URL, cf9RoutedLedgerToken("cf9-local-ledger-writer"), nil
			},
			FundingLedgerSink:          sinkConfig,
			FundingLedgerStoreContexts: runtimeCommerceStoreContexts(db),
		})
	}
	usage := newUsageService(routed)
	sent, err := usage.DispatchFundingLedger(context.Background())
	if err != nil || sent != 1 {
		t.Fatalf("dispatch routed chargeback outbox: sent=%d error=%v", sent, err)
	}
	var primaryEndpoint, primaryAdapter, primaryBook string
	if err := primary.QueryRow(`SELECT endpoint,adapter_id,book_id FROM funding_ledger_sinks WHERE livemode=FALSE`).Scan(&primaryEndpoint, &primaryAdapter, &primaryBook); err != nil {
		t.Fatalf("read primary sink provisioned through the domain seam: %v", err)
	}
	var routedEndpoint, routedAdapter, routedBook string
	if err := routed.QueryRowContext(testCtx, `SELECT endpoint,adapter_id,book_id FROM funding_ledger_sinks WHERE livemode=FALSE`).Scan(&routedEndpoint, &routedAdapter, &routedBook); err != nil {
		t.Fatalf("read routed sink provisioned through the domain seam: %v", err)
	}
	if primaryEndpoint != ledgerServer.URL || routedEndpoint != ledgerServer.URL || primaryAdapter != "cf9-lpbs" || routedAdapter != "cf9-lpbs" || primaryBook != "cf9-book" || routedBook != "cf9-book" {
		t.Fatalf("sink config primary=%q/%q/%q routed=%q/%q/%q", primaryEndpoint, primaryAdapter, primaryBook, routedEndpoint, routedAdapter, routedBook)
	}
	stripeLotID := ""
	if err := store.QueryRowContext(testCtx, `SELECT id::text FROM credit_funding_lots WHERE provider='stripe' AND provider_ref=$1 AND livemode=FALSE`, paymentIntentID).Scan(&stripeLotID); err != nil {
		t.Fatal(err)
	}
	ledgerSink.mu.Lock()
	if len(ledgerSink.postings) != 1 || len(ledgerSink.calls) != 1 {
		ledgerSink.mu.Unlock()
		t.Fatalf("local Money Ledger accepted postings=%d calls=%d", len(ledgerSink.postings), len(ledgerSink.calls))
	}
	var postedEvent *sharedpb.MoneyEvent
	for _, posted := range ledgerSink.postings {
		postedEvent = posted.GetEvent()
	}
	ledgerSink.mu.Unlock()
	transition := postedEvent.GetCreditLotTransition()
	if transition == nil || transition.GetRail() != sharedpb.CreditLotRail_CREDIT_LOT_RAIL_STRIPE || transition.GetRecourse() != sharedpb.CreditLotRecourse_CREDIT_LOT_RECOURSE_CHARGEBACK || transition.GetCreditLotId() != stripeLotID || transition.GetOriginPaymentId() != paymentIntentID || transition.GetSourceEventId() != fixture.SourceEvent.ID {
		t.Fatalf("routed outbox Money Ledger transition mismatch: %+v", transition)
	}
	if _, err := routed.ExecContext(testCtx, `UPDATE funding_ledger_outbox SET delivered_at=NULL WHERE lot_id=$1 AND source_event_id=$2`, stripeLotID, fixture.SourceEvent.ID); err != nil {
		t.Fatal(err)
	}
	sent, err = usage.DispatchFundingLedger(context.Background())
	if err != nil || sent != 1 {
		t.Fatalf("replay routed chargeback outbox: sent=%d error=%v", sent, err)
	}
	ledgerSink.mu.Lock()
	postingCount, ingestCalls := len(ledgerSink.postings), len(ledgerSink.calls)
	ledgerSink.mu.Unlock()
	if postingCount != 1 || ingestCalls != 2 {
		t.Fatalf("outbox replay duplicated Money Ledger posting: postings=%d calls=%d", postingCount, ingestCalls)
	}

	assertCF9RoutedLotState(t, store, testCtx, paymentIntentID, fixture.SourceEvent.ID, cryptoFixture.Receipt.ID, cryptoLot.ID)
	var primaryRows int
	if err := primary.QueryRow(`SELECT COUNT(*) FROM checkout_sessions WHERE session_id=$1`, checkoutID).Scan(&primaryRows); err != nil || primaryRows != 0 {
		t.Fatalf("Stripe checkout leaked to primary pool: count=%d error=%v", primaryRows, err)
	}
	if err := primary.QueryRow(`SELECT COUNT(*) FROM credit_funding_lots WHERE money_ledger_receipt_id=$1`, cryptoFixture.Receipt.ID).Scan(&primaryRows); err != nil || primaryRows != 0 {
		t.Fatalf("crypto lot leaked to primary pool: count=%d error=%v", primaryRows, err)
	}
	if err := primary.QueryRow(`SELECT COUNT(*) FROM credit_funding_lots WHERE provider='stripe' AND provider_ref=$1`, paymentIntentID).Scan(&primaryRows); err != nil || primaryRows != 0 {
		t.Fatalf("Stripe lot leaked to primary pool: count=%d error=%v", primaryRows, err)
	}
	if err := primary.QueryRow(`SELECT COUNT(*) FROM stripe_webhook_events WHERE stripe_event_id IN ('evt_cf9_routed_paid',$1)`, fixture.SourceEvent.ID).Scan(&primaryRows); err != nil || primaryRows != 0 {
		t.Fatalf("Stripe webhook receipt leaked to primary pool: count=%d error=%v", primaryRows, err)
	}

	// Reopen the same persisted pool as a fresh LPBS owner would after restart.
	if err := routed.ClearTestPool("cf9-routed-lease"); err != nil {
		t.Fatal(err)
	}
	routed = database.NewFromPrimary(primary)
	store = commerce.NewRequestRoutedStripeStore(primary, routed)
	routed.SetTestPoolInitializer(func(ctx context.Context, testDB *sql.DB) error { return applyRuntimeSchema(testDB) })
	if err := routed.InstallTestPool(context.Background(), testURL, "cf9-routed-restart", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = routed.ClearTestPool("cf9-routed-restart") })
	assertCF9RoutedLotState(t, store, database.WithTestMode(context.Background()), paymentIntentID, fixture.SourceEvent.ID, cryptoFixture.Receipt.ID, cryptoLot.ID)
	var deliveredRows int
	if err := store.QueryRowContext(database.WithTestMode(context.Background()), `SELECT COUNT(*) FROM funding_ledger_outbox WHERE lot_id=$1 AND source_event_id=$2 AND delivered_at IS NOT NULL`, stripeLotID, fixture.SourceEvent.ID).Scan(&deliveredRows); err != nil || deliveredRows != 1 {
		t.Fatalf("routed Money Ledger outbox restart state count=%d error=%v", deliveredRows, err)
	}
	usageAfterRestart := newUsageService(routed)
	sent, err = usageAfterRestart.DispatchFundingLedger(context.Background())
	if err != nil || sent != 0 {
		t.Fatalf("restarted dispatcher replayed acknowledged outbox: sent=%d error=%v", sent, err)
	}
	ledgerSink.mu.Lock()
	postingCount, ingestCalls = len(ledgerSink.postings), len(ledgerSink.calls)
	ledgerSink.mu.Unlock()
	if postingCount != 1 || ingestCalls != 2 {
		t.Fatalf("restart duplicated accepted Money Ledger posting: postings=%d calls=%d", postingCount, ingestCalls)
	}
}

func installCF9CommerceTestPool(t *testing.T, primary *sql.DB) (*database.RoutedDB, string) {
	t.Helper()
	baseURL, configured := configuredTestDatabaseURL()
	if !configured {
		baseURL = startTestContainerDB(t)
	}
	name := fmt.Sprintf("cf9_routed_%d", time.Now().UnixNano())
	adminURL, err := databaseURLWithName(baseURL, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	admin, err := sql.Open("postgres", adminURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(`CREATE DATABASE ` + quoteDatabaseIdentifier(name)); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	testURL, err := databaseURLWithName(baseURL, name)
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(`DROP DATABASE IF EXISTS ` + quoteDatabaseIdentifier(name) + ` WITH (FORCE)`)
		_ = admin.Close()
	})
	routed := database.NewFromPrimary(primary)
	routed.SetTestPoolInitializer(func(ctx context.Context, testDB *sql.DB) error {
		return seedDefaultData(testDB)
	})
	if err := routed.InstallTestPool(context.Background(), testURL, "cf9-routed-lease", 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = routed.ClearTestPool("cf9-routed-lease") })
	return routed, testURL
}

func postCF9SignedStripeEvent(handler http.Handler, secret string, event map[string]any) error {
	payload, err := json.Marshal(event)
	if err != nil {
		return err
	}
	timestamp := fmt.Sprintf("%d", time.Now().Unix())
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(timestamp + "." + string(payload)))
	signature := "t=" + timestamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
	request := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/stripe", strings.NewReader(string(payload)))
	request.Header.Set("Stripe-Signature", signature)
	request.Header.Set(apihttp.TestModeHeader, apihttp.TestModeValue)
	response := httptest.NewRecorder()
	apihttp.TestModeMiddleware(handler).ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		return fmt.Errorf("webhook status %d: %s", response.Code, response.Body.String())
	}
	return nil
}

func assertCF9RoutedLotState(t *testing.T, store *commerce.RequestRoutedStripeStore, ctx context.Context, paymentIntentID, sourceEventID, receiptID, cryptoLotID string) {
	t.Helper()
	var stripeLotID, stripeStatus, cryptoStatus string
	var granted, remaining int64
	if err := store.QueryRowContext(ctx, `SELECT id::text,status,granted,remaining FROM credit_funding_lots WHERE provider='stripe' AND provider_ref=$1 AND livemode=FALSE`, paymentIntentID).Scan(&stripeLotID, &stripeStatus, &granted, &remaining); err != nil {
		t.Fatal(err)
	}
	if stripeStatus != "frozen" || granted != 10_000_000 || remaining != 10_000_000 {
		t.Fatalf("Stripe origin lot status=%s granted=%d remaining=%d", stripeStatus, granted, remaining)
	}
	var eventCount, outboxCount int
	if err := store.QueryRowContext(ctx, `SELECT COUNT(*) FROM funding_provider_events WHERE event_id=$1 AND livemode=FALSE`, sourceEventID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("Stripe source event count=%d error=%v", eventCount, err)
	}
	if err := store.QueryRowContext(ctx, `SELECT COUNT(*) FROM funding_ledger_outbox WHERE lot_id=$1 AND source_event_id=$2`, stripeLotID, sourceEventID).Scan(&outboxCount); err != nil || outboxCount != 1 {
		t.Fatalf("Stripe source-linked outbox rows=%d error=%v", outboxCount, err)
	}
	if err := store.QueryRowContext(ctx, `SELECT status FROM credit_funding_lots WHERE id=$1`, cryptoLotID).Scan(&cryptoStatus); err != nil || cryptoStatus != "open" {
		t.Fatalf("crypto no-chargeback lot status=%s error=%v", cryptoStatus, err)
	}
	var noChargeback bool
	var receipt string
	if err := store.QueryRowContext(ctx, `SELECT crypto_no_chargeback,money_ledger_receipt_id FROM credit_funding_lots WHERE id=$1`, cryptoLotID).Scan(&noChargeback, &receipt); err != nil || !noChargeback || receipt != receiptID {
		t.Fatalf("crypto attribution no_chargeback=%t receipt=%s error=%v", noChargeback, receipt, err)
	}
}
