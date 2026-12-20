package instance

import (
	"compute-manager/internal/setup"
	"context"
	"database/sql"
	instanceconnect "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance/instance_v1connect"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"compute-manager/internal/meter"
	"compute-manager/internal/provider"
	"connectrpc.com/connect"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
	"google.golang.org/protobuf/proto"
)

type reviewPrices struct {
	fact     provider.PriceFact
	reads    int
	changeAt int
}

func (p *reviewPrices) LookupPrice(context.Context, string, string, string, bool) (provider.PriceFact, error) {
	p.reads++
	if p.reads == p.changeAt {
		p.fact.ServerMinor++
	}
	return p.fact, nil
}

func reviewFixture(s *service, selection *v1.RequestInstanceRequest) *reviewPrices {
	now := time.Now().UTC()
	prices := &reviewPrices{fact: provider.PriceFact{Provider: selection.Provider, Region: selection.Region, Size: selection.Size, OfferID: "offer-1", Currency: "USD", TaxBasis: "pre-tax", ServerMinor: 450, IPv4Minor: 50, SourceURL: "https://fixture.invalid/rates", SourceVersion: "test", ObservedAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Hour)}}
	s.provisioner.Prices = prices
	s.provisioner.PurchaseCheck = func(context.Context, string, string, string) (bool, error) { return true, nil }
	return prices
}

func reviewed(t *testing.T, s *service, ctx context.Context, m *v1.RequestInstanceRequest) *v1.PreviewInstanceResponse {
	t.Helper()
	preview, err := s.PreviewInstance(ctx, connect.NewRequest(&v1.PreviewInstanceRequest{Selection: m}))
	if err != nil {
		t.Fatal(err)
	}
	if !preview.Msg.PurchaseReady || preview.Msg.ReviewDigest == "" {
		t.Fatalf("review was not ready: %v", preview.Msg)
	}
	m.ReviewDigest = preview.Msg.ReviewDigest
	return preview.Msg
}

func cloudSelection() *v1.RequestInstanceRequest {
	return &v1.RequestInstanceRequest{IdempotencyKey: "review-key", Provider: "hetzner", Region: "fsn1", Size: "cx23", Image: "ubuntu-24.04", LifetimeSeconds: 3600}
}

func noSpend(t *testing.T, db *sql.DB, fake *provider.Fake) {
	t.Helper()
	if fake.CreateCalls != 0 {
		t.Fatal("provider called")
	}
	for _, table := range []string{"instance_intents", "spend_quotes", "spend_admissions", "reservations"} {
		var count int
		if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s: count=%d err=%v", table, count, err)
		}
	}
}

func TestReviewedRequestBindsSelectionAndRechecksPriceAtAdmission(t *testing.T) {
	s, fake, db, _ := managedFixture(t, false)
	ctx := directOwnerContext("operator")
	selection := cloudSelection()
	prices := reviewFixture(s, selection)
	quote := reviewed(t, s, ctx, selection)
	if quote.TotalMinorPerMonth != 500 || quote.Ipv4MinorPerMonth != 50 || quote.CapMonthlyMinor != 709 || quote.LifetimeSeconds != 3600 || !quote.WithinCap {
		t.Fatalf("wrong terms %v", quote)
	}
	noSpend(t, db, fake)
	for _, change := range []func(*v1.RequestInstanceRequest){
		func(m *v1.RequestInstanceRequest) { m.ReviewDigest = "" },
		func(m *v1.RequestInstanceRequest) { m.Image = "different" },
		func(m *v1.RequestInstanceRequest) { m.IdempotencyKey = "new-key" },
		func(m *v1.RequestInstanceRequest) { m.LifetimeSeconds++ },
		func(m *v1.RequestInstanceRequest) { m.LifetimeSeconds = math.MaxInt64 },
		func(m *v1.RequestInstanceRequest) { m.Provider = "" },
		func(m *v1.RequestInstanceRequest) { m.SshAuthorizedKey = "injected" },
		func(m *v1.RequestInstanceRequest) { m.Region = "nbg1" },
		func(m *v1.RequestInstanceRequest) { m.Size = "cx99" },
	} {
		m := proto.Clone(selection).(*v1.RequestInstanceRequest)
		change(m)
		if _, err := s.RequestInstance(ctx, connect.NewRequest(m)); err == nil {
			t.Fatalf("accepted mismatched selection %v", m)
		}
	}
	if _, err := s.RequestInstance(directOwnerContext("other"), connect.NewRequest(selection)); err == nil {
		t.Fatal("accepted different payer")
	}
	prices.changeAt = prices.reads + 2
	if _, err := s.RequestInstance(ctx, connect.NewRequest(selection)); connect.CodeOf(err) != connect.CodeAborted || prices.reads != prices.changeAt {
		t.Fatalf("price drift between review and admission: %v", err)
	}
	noSpend(t, db, fake)
	reviewed(t, s, ctx, selection)
	if _, err := s.RequestInstance(ctx, connect.NewRequest(selection)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RequestInstance(ctx, connect.NewRequest(selection)); err == nil || fake.CreateCalls != 1 {
		t.Fatal("duplicate provisioning")
	}
	// A late retry can arrive after the original order succeeded and its
	// quote expired. Aborted would tell the UI to discard the receipt key.
	prices.fact.ExpiresAt = time.Now().Add(-time.Second)
	if _, err := s.RequestInstance(ctx, connect.NewRequest(selection)); connect.CodeOf(err) != connect.CodeAlreadyExists || fake.CreateCalls != 1 {
		t.Fatalf("expired replay must recover the original receipt: %v creates %d", err, fake.CreateCalls)
	}
	var total int64
	if err := db.QueryRow("SELECT monthly_minor FROM spend_quotes").Scan(&total); err != nil || total != 501 {
		t.Fatalf("saved price %d %v", total, err)
	}
}

func TestReviewRefusesUnreadyAndUnauthorizedPurchases(t *testing.T) {
	s, fake, db, _ := managedFixture(t, false)
	ctx := directOwnerContext("operator")
	m := cloudSelection()
	prices := reviewFixture(s, m)
	req := connect.NewRequest(&v1.PreviewInstanceRequest{Selection: m})
	req.Header().Set("X-Agent-Identity-Token", "agent")
	if _, err := s.PreviewInstance(ctx, req); connect.CodeOf(err) != connect.CodePermissionDenied || prices.reads != 0 {
		t.Fatalf("agent review: %v", err)
	}
	req.Header().Del("X-Agent-Identity-Token")
	reviewed(t, s, ctx, m)
	check := func(within bool) {
		t.Helper()
		r, err := s.PreviewInstance(ctx, req)
		if err != nil || r.Msg.WithinCap != within || r.Msg.PurchaseReady || r.Msg.UnavailableReason == "" || r.Msg.ReviewDigest != "" {
			t.Fatalf("expected unavailable review: %v %v", r, err)
		}
		if _, err = s.RequestInstance(ctx, connect.NewRequest(m)); err == nil {
			t.Fatal("accepted obsolete review")
		}
	}
	prices.fact.ServerMinor = 709
	check(false)
	prices.fact.ServerMinor = 450
	s.provisioner.PurchaseCheck = nil
	check(true)
	prices.fact.ExpiresAt = time.Now().Add(-time.Second)
	if _, err := s.PreviewInstance(ctx, req); err == nil {
		t.Fatal("expired price was quoted")
	}
	noSpend(t, db, fake)
}

// Exercise both Connect wire directions with the same SQLite facts and setup
// evaluator as production. Only the credential status, credit and cloud
// boundaries are fixtures.
func TestPurchaseReviewConnectWithSavedSetupEvidence(t *testing.T) {
	s, fake, db, _ := managedFixture(t, false)
	if _, err := db.Exec(setup.Schema()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	selection := cloudSelection()
	repo := setup.NewRepository(db)
	now := time.Now().UTC()
	for _, item := range setup.Catalogue() {
		if item.ID != selection.Provider {
			continue
		}
		for _, step := range item.ConsoleSteps {
			if _, err := repo.StartStep(ctx, setup.StepRecord{ProviderID: item.ID, StepID: step.ID, AskID: "ask-" + step.ID, EventTime: now, State: "complete", Answer: "complete", UpdatedAt: now}); err != nil {
				t.Fatal(err)
			}
		}
	}
	save := func(e setup.Evidence) {
		t.Helper()
		if err := repo.PutEvidence(ctx, selection.Provider, e); err != nil {
			t.Fatal(err)
		}
	}
	save(setup.Evidence{ID: "probe:servers", State: setup.AccountUsable, Verified: true, CheckedAt: now})
	prices := reviewFixture(s, selection)
	prices.fact.OfferID = selection.Size
	prices.fact.SourceURL = "https://api.hetzner.cloud/v1/pricing"
	prices.fact.ObservedAt = now
	prices.fact.ExpiresAt = now.Add(5 * time.Minute)
	for _, probe := range []string{"locations", "server_types"} {
		save(setup.Evidence{ID: "probe:" + probe, State: setup.Authenticated, Verified: true, CheckedAt: now})
	}
	save(setup.Evidence{ID: "price:" + selection.Region + ":" + selection.Size, State: setup.OfferAvailable, Verified: true, CheckedAt: now, SourceURL: prices.fact.SourceURL, SourceVersion: prices.fact.SourceVersion})
	if err := repo.PutPrice(ctx, prices.fact); err != nil {
		t.Fatal(err)
	}
	s.provisioner.Prices = setup.Catalog{Repo: repo, Now: time.Now}
	s.provisioner.PurchaseCheck = setup.PurchaseCheck(db, func(_ context.Context, field string) (bool, error) { return field == "hetzner-api-token", nil })
	_, handler := instanceconnect.NewInstanceServiceHandler(s)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		handler.ServeHTTP(w, r.WithContext(directOwnerContext("local-owner")))
	}))
	defer server.Close()
	client := instanceconnect.NewInstanceServiceClient(server.Client(), server.URL, connect.WithProtoJSON())
	preview := func() *v1.PreviewInstanceResponse {
		t.Helper()
		r, err := client.PreviewInstance(ctx, connect.NewRequest(&v1.PreviewInstanceRequest{Selection: selection}))
		if err != nil {
			t.Fatal(err)
		}
		return r.Msg
	}
	if preview().PurchaseReady {
		t.Fatal("missing payment evidence accepted")
	}
	save(setup.Evidence{ID: "console:payment", State: setup.PaymentValid, Verified: true, CheckedAt: now})
	r := preview()
	if !r.PurchaseReady || r.ReviewDigest == "" || r.TotalMinorPerMonth != 500 {
		t.Fatalf("unusable review %v", r)
	}
	selection.ReviewDigest = r.ReviewDigest
	save(setup.Evidence{ID: "probe:servers", State: setup.AccountUsable, Verified: true, CheckedAt: now.Add(-6 * time.Minute)})
	if _, err := client.RequestInstance(ctx, connect.NewRequest(selection)); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("expected expired readiness, got %v", err)
	}
	noSpend(t, db, fake)
	save(setup.Evidence{ID: "probe:servers", State: setup.AccountUsable, Verified: true, CheckedAt: now})
	selection.ReviewDigest = preview().ReviewDigest
	response, err := client.RequestInstance(ctx, connect.NewRequest(selection))
	if err != nil {
		t.Fatal(err)
	}
	receipt, err := client.GetSpendReceipt(ctx, connect.NewRequest(&v1.GetSpendReceiptRequest{IdempotencyKey: selection.IdempotencyKey}))
	if err != nil || receipt.Msg.Receipt.GetTotalMinorPerMonth() != r.TotalMinorPerMonth || receipt.Msg.Receipt.GetInstanceId() != response.Msg.Instance.Id || fake.CreateCalls != 1 {
		t.Fatalf("receipt=%v instance=%v err=%v", receipt, response, err)
	}
}

type previewPayer struct{ account, session string }

func (p *previewPayer) Payer(string) (string, error) { return p.account, nil }
func (p *previewPayer) CheckComputeMinutes(_ context.Context, expected string, _ int64) error {
	if p.session != expected {
		return context.Canceled
	}
	return nil
}
func TestReviewBindsSubscriptionAndChecksSession(t *testing.T) {
	s, fake, db, _ := managedFixture(t, false)
	ctx := directOwnerContext("operator")
	m := cloudSelection()
	reviewFixture(s, m)
	billing := &previewPayer{account: "a", session: "b"}
	s.provisioner.Billing = billing
	preview, err := s.PreviewInstance(ctx, connect.NewRequest(&v1.PreviewInstanceRequest{Selection: m}))
	if err != nil || preview.Msg.PurchaseReady || preview.Msg.ReviewDigest != "" || preview.Msg.UnavailableReason == "" {
		t.Fatalf("wrong session preview %v %v", preview, err)
	}
	billing.session = "a"
	reviewed(t, s, ctx, m)
	billing.account = "b"
	if _, err := s.RequestInstance(ctx, connect.NewRequest(m)); connect.CodeOf(err) != connect.CodeAborted {
		t.Fatalf("payer changed: %v", err)
	}
	noSpend(t, db, fake)
}

func TestSubscriptionReferenceSurvivesAccountChange(t *testing.T) {
	s, _, _, _ := managedFixture(t, false)
	ctx := directOwnerContext("operator")
	m := cloudSelection()
	reviewFixture(s, m)
	billing := &previewPayer{account: "private-account", session: "private-account"}
	s.provisioner.Billing = billing
	ref := reviewed(t, s, ctx, m).PayerReference
	if len(ref) != 12 || ref == billing.account {
		t.Fatalf("invalid account reference %q", ref)
	}
	if _, err := s.RequestInstance(ctx, connect.NewRequest(m)); err != nil {
		t.Fatal(err)
	}
	billing.account = "replacement"
	billing.session = billing.account
	r, err := s.GetSpendReceipt(ctx, connect.NewRequest(&v1.GetSpendReceiptRequest{IdempotencyKey: m.IdempotencyKey}))
	if err != nil || r.Msg.Receipt.PayerReference != ref {
		t.Fatalf("original reference lost %v %v", r, err)
	}
	m.IdempotencyKey = "different-purchase"
	if reviewed(t, s, ctx, m).PayerReference == ref {
		t.Fatal("reference followed a different account")
	}
}

type renewalCredits struct{ lifecycleCredits }

func (c *renewalCredits) RefreshReservation(_ context.Context, _ string, previous meter.Reservation, _ int64, window time.Duration) (meter.Reservation, error) {
	c.reserved = true
	previous.ExpiresAt = previous.ExpiresAt.Add(window / 2)
	return previous, nil
}

func TestRenewalPreservesOriginalSubscription(t *testing.T) {
	s, _, db, _ := managedFixture(t, false)
	ctx := directOwnerContext("operator")
	m := cloudSelection()
	reviewFixture(s, m)
	billing := &previewPayer{account: "original", session: "original"}
	s.provisioner.Billing = billing
	reviewed(t, s, ctx, m)
	if _, err := s.RequestInstance(ctx, connect.NewRequest(m)); err != nil {
		t.Fatal(err)
	}
	clock := time.Now().Add(31 * time.Minute)
	s.provisioner.Now = func() time.Time { return clock }
	credits := &renewalCredits{}
	s.provisioner.Meter.Credits = credits
	billing.account = "another"
	billing.session = billing.account
	if err := s.provisioner.RenewReservations(ctx); err == nil || credits.reserved {
		t.Fatalf("new payer received a hold: %v", err)
	}
	var current string
	check := func(want string) {
		t.Helper()
		if err := db.QueryRow("SELECT i.reservation_id FROM instances i JOIN reservations r ON r.id=i.reservation_id AND r.state='held'").Scan(&current); err != nil || current != want {
			t.Fatalf("hold %q want %q err %v", current, want, err)
		}
	}
	check("reservation-1")
	billing.account = "original"
	billing.session = billing.account
	if err := s.provisioner.RenewReservations(ctx); err != nil {
		t.Fatal(err)
	}
	check("reservation-1")
	if !credits.reserved {
		t.Fatal("original reservation did not refresh")
	}
}

func TestReviewCountsExistingAndInFlightHoldsWithoutChangingCapacity(t *testing.T) {
	s, fake, db, _ := managedFixture(t, false)
	ctx := directOwnerContext("operator")
	m := cloudSelection()
	m.LifetimeSeconds = 45
	reviewFixture(s, m)
	clock := time.Now().UTC()
	s.provisioner.Now = func() time.Time { return clock }
	s.provisioner.Meter.TenantCeilingMinutes = 1
	guard := meter.Service{TenantCeilingMinutes: 1, DB: db, Now: s.provisioner.Now}
	hold, err := guard.AcquireCeilingHold(ctx, "operator", 1, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	check := func() {
		t.Helper()
		reply, err := s.PreviewInstance(ctx, connect.NewRequest(&v1.PreviewInstanceRequest{Selection: m}))
		if err != nil || reply.Msg.PurchaseReady || !reply.Msg.WithinCap || reply.Msg.ReviewDigest != "" || reply.Msg.UnavailableReason == "" {
			t.Fatalf("no available minute for a 45 second request: %v %v", reply, err)
		}
		if used, err := meter.CeilingUsage(ctx, db, "operator", clock); err != nil || used != 1 {
			t.Fatalf("preview altered capacity: %d %v", used, err)
		}
	}
	check()
	noSpend(t, db, fake)
	clock = clock.Add(time.Minute)
	reviewed(t, s, ctx, m)
	noSpend(t, db, fake)
	if err = guard.ReleaseCeilingHold(ctx, hold); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO instance_intents(id,idempotency_key,requested_by,provider,state,created_at) VALUES ('held-intent','held-key','operator','hetzner','open','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec(`INSERT INTO reservations(id,intent_id,meter_key,state,held_at,quantity) VALUES ('held','held-intent','compute_minutes','held','2026-01-01T00:00:00Z',1)`); err != nil {
		t.Fatal(err)
	}
	check()
	if _, err = s.RequestInstance(ctx, connect.NewRequest(m)); err == nil || fake.CreateCalls != 0 {
		t.Fatalf("obsolete review crossed admission: %v", err)
	}
}
