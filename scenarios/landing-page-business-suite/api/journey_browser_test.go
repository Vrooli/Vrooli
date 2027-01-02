package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/filerouting"
	"github.com/vrooli/api-core/storage"
	entitlementclient "github.com/vrooli/vrooli/packages/entitlementclient-go"
	monetization "github.com/vrooli/vrooli/packages/monetization-go"
	"golang.org/x/crypto/bcrypt"
	adminhttp "landing-page-business-suite-api/handlers/administration"
	businesshttp "landing-page-business-suite-api/handlers/businessaccount"
	landinghttp "landing-page-business-suite-api/handlers/config"
	varianthttp "landing-page-business-suite-api/handlers/experimentation"
	pricinghttp "landing-page-business-suite-api/handlers/pricing"
	"landing-page-business-suite-api/internal/accountsecurity"
	"landing-page-business-suite-api/internal/administration"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/analytics"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/experimentation"
)

// Only the Stripe card screen/provider and upstream router are doubles. Browser
// identity, checkout construction, signed webhook handling, wallet and AI routes
// use their production owners against the parent's isolated PostgreSQL database.
func TestJourneyBrowserServer(t *testing.T) {
	dsn := os.Getenv("VROOLI_J15_DB")
	if dsn == "" {
		t.Skip("browser journey helper")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if dist := os.Getenv("VROOLI_J15_BUNDLE_UI_DIST"); dist != "" {
		runJourneyBrowserFixture(t, db, dist, "bundle-first")
		return
	}
	dist := os.Getenv("VROOLI_AT7_BROWSER_UI_DIST")
	if dist == "" {
		dist = "../ui/dist"
	}
	runJourneyBrowserFixture(t, db, dist, "")
}

func TestAquilaPlusBrowserJourney(t *testing.T) {
	runScopedSubscriptionBrowserJourney(t, "aquila-plus")
}

func TestScopedSubscriptionBrowserJourney(t *testing.T) {
	runScopedSubscriptionBrowserJourney(t, "default-account")
}

func TestAdminSignInBrowserJourney(t *testing.T) {
	if os.Getenv("VROOLI_ADMIN_BROWSER_UI_DIST") == "" {
		t.Skip("set VROOLI_ADMIN_BROWSER_UI_DIST to a freshly built isolated LPBS UI")
	}
	runAdminSignInBrowserJourney(t, setupTestDB(t), os.Getenv("VROOLI_ADMIN_BROWSER_UI_DIST"))
}

func runAdminSignInBrowserJourney(t *testing.T, db *sql.DB, uiDist string) {
	t.Helper()
	const email, password = "admin-release-rehearsal@example.invalid", "Fixture-only-admin-password-42!"
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM admin_sessions WHERE admin_email=$1`, email); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM admin_users WHERE email=$1`, email); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO admin_users (email,password_hash) VALUES ($1,$2)`, email, string(passwordHash)); err != nil {
		t.Fatal(err)
	}
	router := mux.NewRouter()
	s := &Server{router: router, db: db, sessionManager: NewCookieSessionManager("fixture-only-admin-session-secret"), authThrottle: administration.NewAuthThrottle(db)}
	adminhttp.RegisterSessionConnectRoutes(router, s.adminSessionDependencies(), adminhttp.ResetDependencies{Now: time.Now}, s.requireAdmin)
	dist, err := filepath.Abs(uiDist)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		t.Fatal("build LPBS UI before browser journey: ", err)
	}
	files := http.FileServer(http.Dir(dist))
	router.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/landing_page_business_suite.") {
			http.NotFound(w, r)
			return
		}
		if _, err := os.Stat(filepath.Join(dist, filepath.Clean(r.URL.Path))); err == nil {
			files.ServeHTTP(w, r)
			return
		}
		data, err := os.ReadFile(filepath.Join(dist, "index.html"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, strings.Replace(string(data), "<head>", `<head><base href="/">`, 1))
	})
	server := httptest.NewServer(router)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "python3", "../test/admin_sign_in_journey.py", server.URL)
	command.Env = append(os.Environ(), "VROOLI_ADMIN_BROWSER_EVIDENCE="+os.Getenv("VROOLI_ADMIN_BROWSER_EVIDENCE"))
	output, err := command.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("admin sign-in through the browser: %v", err)
	}
	var sessions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM admin_sessions WHERE admin_email=$1 AND expires_at > NOW()`, email).Scan(&sessions); err != nil || sessions != 1 {
		t.Fatalf("persisted admin sessions=%d err=%v", sessions, err)
	}
}

func TestScopedSubscriptionBundleUpgradeBrowserJourney(t *testing.T) {
	runScopedSubscriptionBrowserJourney(t, "bundle-upgrade")
}

func TestScopedSubscriptionSecondAppBrowserJourney(t *testing.T) {
	runScopedSubscriptionBrowserJourney(t, "second-app-upgrade")
}

func TestScopedSubscriptionSameIdentityWorkspaceBrowserJourney(t *testing.T) {
	runScopedSubscriptionBrowserJourney(t, "same-identity-workspace")
}

func TestScopedSubscriptionAccountSwitchBrowserJourney(t *testing.T) {
	for _, journey := range []string{"account-switch-payment-after-signin", "account-switch-provider-completes"} {
		t.Run(journey, func(t *testing.T) { runScopedSubscriptionBrowserJourney(t, journey) })
	}
}

func runScopedSubscriptionBrowserJourney(t *testing.T, journey string) {
	t.Helper()
	dist := os.Getenv("VROOLI_AT7_BROWSER_UI_DIST")
	if dist == "" {
		t.Skip("set VROOLI_AT7_BROWSER_UI_DIST to a freshly built isolated LPBS UI")
	}
	t.Setenv("LPBS_SECURE_COOKIES", "false")
	t.Setenv("TEST_DATABASE_URL", "")
	runJourneyBrowserFixture(t, setupTestDB(t), dist, journey)
}

func runJourneyBrowserFixture(t *testing.T, db *sql.DB, uiDist, journey string) {
	t.Helper()
	scopedOffer := journey != ""
	switchAccounts := strings.HasPrefix(journey, "account-switch-")
	workspaceSwitch := journey == "same-identity-workspace"
	secondApp := journey == "second-app-upgrade"
	bundleUpgrade := journey == "bundle-upgrade" || workspaceSwitch || secondApp
	bundleFirst := journey == "bundle-first"
	checkoutPrice := "price_at7_browser_audio"
	if bundleFirst {
		checkoutPrice = "price_at7_browser_bundle"
	}
	if secondApp {
		checkoutPrice = webConsoleReplayOffer.priceID
	}
	sessionID := "cs_j15_mock"
	if bundleFirst {
		sessionID = "cs_test_j15_mock_bundle"
	}
	if secondApp {
		sessionID = "cs_test_at7_browser_second_app"
	}
	for _, schema := range []string{administration.Schema(), analytics.Schema(), analytics.IndexesSchema()} {
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
	}
	source, err := os.ReadFile("../.vrooli/plans.json")
	if err != nil {
		t.Fatal(err)
	}
	if scopedOffer && journey != "aquila-plus" {
		source = []byte(`{
		  "bundle":{"bundle_key":"business_suite","name":"Business Suite","stripe_product_id":"prod_at7_browser_fixture","credits_per_usd":1000000,"display_credits_multiplier":0.001,"display_credits_label":"credits","environment":"test"},
		  "plans":[{"stripe_price_id":"price_at7_browser_audio","plan_name":"Audio Tools","plan_tier":"pro","billing_interval":"month","amount_cents":1000,"currency":"usd","kind":"subscription","display_enabled":true,"plan_rank":2,"metadata":{"app_entitlements":{"audio-tools":{"features":["transcribe"]}}}},
		           {"stripe_price_id":"price_at7_browser_bundle","plan_name":"Business Suite","plan_tier":"pro","billing_interval":"month","amount_cents":2900,"currency":"usd","kind":"subscription","display_enabled":true,"plan_rank":3,"metadata":{"app_entitlements":{"audio-tools":{"features":["transcribe","enhanced_export"]},"web-console":{"features":["agents"]}}}}]
		}`)
	}
	if secondApp || !scopedOffer {
		var catalog struct {
			Bundle json.RawMessage   `json:"bundle"`
			Plans  []json.RawMessage `json:"plans"`
		}
		if err := json.Unmarshal(source, &catalog); err != nil {
			t.Fatal(err)
		}
		offer := webConsoleReplayOffer
		standalone, err := json.Marshal(map[string]any{
			"stripe_price_id": offer.priceID, "plan_name": "Web Console", "plan_tier": "pro",
			"billing_interval": "month", "amount_cents": offer.amount, "currency": "usd", "kind": "subscription",
			"display_enabled": true, "plan_rank": 2,
			"metadata": map[string]any{"app_entitlements": map[string]commerce.AppEntitlementPlanSpec{
				offer.app: {Features: []string{offer.feature}, Limits: map[string]int64{"ai_credits": 100}},
			}},
		})
		if err != nil {
			t.Fatal(err)
		}
		catalog.Plans = append(catalog.Plans, standalone)
		source, err = json.Marshal(catalog)
		if err != nil {
			t.Fatal(err)
		}
	}
	catalogPath := filepath.Join(t.TempDir(), "plans.json")
	if err := os.WriteFile(catalogPath, source, 0o600); err != nil {
		t.Fatal(err)
	}
	store := commerce.NewPlanStoreWithOptions(commerce.PlanStoreOptions{PlansPath: catalogPath, BundleKey: "business_suite", DisplayEnv: "test"})
	if err := store.LoadAll(); err != nil {
		t.Fatal(err)
	}
	plans := commerce.NewPlanServiceWithOptions(commerce.PlanServiceOptions{PlanStore: store, DefaultBundle: "business_suite", DisplayEnv: "test"})
	if journey == "aquila-plus" {
		checkoutPrice = ""
		for _, plan := range store.GetPlans() {
			if plan.PlanName == "Aquila Plus" && plan.DisplayEnabled {
				if checkoutPrice != "" || plan.AmountCents != 1000 || plan.MonthlyIncludedCredits != 7000000 {
					t.Fatal("expected one $10 Aquila Plus plan with 7,000 display credits")
				}
				checkoutPrice = plan.StripePriceId
			}
		}
		if checkoutPrice == "" {
			t.Fatal("Aquila Plus absent from maintained catalog")
		}
	}
	var topup *commerce.PlanOption
	for _, plan := range store.GetPlans() {
		if plan.GetKind().String() == "PLAN_KIND_CREDITS_TOPUP" && plan.GetDisplayEnabled() && !plan.GetIsVariableAmount() && plan.GetAmountCents() == 1000 {
			topup = plan
			break
		}
	}
	if !scopedOffer && topup == nil {
		t.Fatal("configured test top-up is required")
	}
	s := &Server{router: mux.NewRouter(), db: db, businessAccounts: businessaccount.NewSQLRepository(db), planService: plans}
	server := httptest.NewUnstartedServer(s.router)
	defer server.Close()
	fixtureOrigin := "http://" + server.Listener.Addr().String()
	// Keep checkout success and cancel return validation on this isolated UI.
	t.Setenv("PUBLIC_BASE_URL", fixtureOrigin)
	auth := administration.NewUserAuthService(administration.UserAuthServiceOptions{Store: db, JWTIssuer: "j15-isolated", BaseURL: fixtureOrigin + "/auth/verify", AppName: "Vrooli", OutboxEnabled: true, SenderIdentity: "signin@example.invalid"})
	s.userAuthService = auth
	s.magicLinkLimiter = NewRateLimiter(5, 15*time.Minute)
	s.authThrottle = administration.NewAuthThrottle(db)
	s.accountService = commerce.NewService(db, plans, commerce.Runtime{})
	live := false
	limits := commerce.NewLimitsService(db, "postgres", nil)
	s.usageService = commerce.NewUsageServiceWithOptions(commerce.UsageServiceOptions{DB: db, LimitsService: limits, Dialect: "postgres", LiveMode: &live})
	done := make(chan struct{})
	var once sync.Once
	s.router.HandleFunc("/__j15/stop", func(w http.ResponseWriter, r *http.Request) { once.Do(func() { close(done) }); w.WriteHeader(204) })
	showDetails := make(chan struct{})
	if scopedOffer {
		var shown sync.Once
		s.router.HandleFunc("/__j15/checkout-proceed", func(w http.ResponseWriter, _ *http.Request) {
			shown.Do(func() { close(showDetails) })
			w.WriteHeader(http.StatusNoContent)
		}).Methods(http.MethodPost)
	}
	s.router.HandleFunc("/__j15/mail", func(w http.ResponseWriter, r *http.Request) {
		recipient := r.URL.Query().Get("email")
		if recipient == "" {
			recipient = "buyer@example.invalid"
		}
		if recipient != "buyer@example.invalid" && (!(switchAccounts || secondApp) || recipient != "other-buyer@example.invalid") {
			http.NotFound(w, r)
			return
		}
		var body string
		if err := db.QueryRowContext(r.Context(), `SELECT text_body FROM email_outbox WHERE recipient=$1 ORDER BY requested_at DESC LIMIT 1`, recipient).Scan(&body); err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(body)
		json.NewEncoder(w).Encode(map[string]string{"code": code})
	})
	if switchAccounts || bundleUpgrade || journey == "aquila-plus" {
		registerFixtureLeaseVerifier(s.router, auth)
	}
	if workspaceSwitch {
		registerWorkspaceCustomerFixture(s, db)
		registerWorkspaceDesktopFixture(t, s, db, fixtureOrigin)
	}
	var upgrade *browserUpgradeProvider
	if bundleUpgrade {
		upgrade = newBrowserUpgradeProvider(t, db, fixtureOrigin, plans, checkoutPrice)
	}
	// Every delivery below represents the same billing period, even after a refund.
	start := time.Now().UTC().Add(-time.Minute)
	aquilaInvoice := func() map[string]any {
		return map[string]any{
			"id": "in_aquila_browser", "customer": browserCustomer, "subscription": browserSubscription,
			"payment_intent": "pi_j15_mock", "currency": "usd", "amount_paid": int64(1000),
			"status": "paid", "billing_reason": "subscription_create",
			"lines": map[string]any{"data": []any{map[string]any{
				"amount": int64(1000), "pricing": map[string]any{"price_details": map[string]any{"price": checkoutPrice}},
				"period": map[string]any{"start": start.Unix(), "end": start.AddDate(0, 1, 0).Unix()},
			}}},
		}
	}
	var stripe *httptest.Server
	var checkoutMu sync.Mutex
	var checkout url.Values
	var checkoutAmount int64
	var checkoutCalls int
	stripe = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if upgrade != nil && upgrade.handle(w, r) {
			return
		}
		switch {
		case r.URL.Path == "/v1/prices":
			json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"id": "price_j15_mock"}}})
		case r.URL.Path == "/v1/checkout/sessions":
			if err := r.ParseForm(); err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if r.Form.Get("metadata[business_account_id]") == "" {
				http.Error(w, "missing account attribution", 400)
				return
			}
			selected, err := plans.GetPlanByPriceID(r.Form.Get("line_items[0][price]"))
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if workspaceSwitch && r.Form.Get("customer") != "" {
				t.Errorf("personal checkout reused the customer's other workspace provider binding")
				http.Error(w, "cross-workspace provider customer", http.StatusBadRequest)
				return
			}
			if scopedOffer {
				if selected.GetStripePriceId() != checkoutPrice || r.Form.Get("mode") != "subscription" || r.Form.Get("subscription_data[metadata][business_account_id]") != r.Form.Get("metadata[business_account_id]") {
					http.Error(w, "scoped checkout lost its plan or account", 400)
					return
				}
				select {
				case <-showDetails:
				case <-r.Context().Done():
					return
				}
			}
			checkoutMu.Lock()
			checkoutCalls++
			checkout = r.Form
			checkoutAmount = selected.GetAmountCents()
			checkoutMu.Unlock()
			if upgrade != nil {
				upgrade.setAccount(r.Form.Get("metadata[business_account_id]"))
			}
			json.NewEncoder(w).Encode(map[string]any{"id": sessionID, "url": stripe.URL + "/card", "amount_total": selected.GetAmountCents(), "customer_email": r.Form.Get("customer_email")})
		case r.URL.Path == "/card" && r.Method == "GET":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><title>Mock Stripe · test only</title><h1>Mock Stripe · test only</h1><form method="post" action="/pay"><label>Test card number<input name="card" required pattern="4242 4242 4242 4242"></label><button>Pay with test card</button></form>`)
		case r.URL.Path == "/pay" && r.Method == "POST":
			_ = r.ParseForm()
			if r.Form.Get("card") != "4242 4242 4242 4242" {
				http.Error(w, "test card required", 400)
				return
			}
			checkoutMu.Lock()
			values := checkout
			amount := checkoutAmount
			checkoutMu.Unlock()
			paid := map[string]any{"id": sessionID, "customer_email": values.Get("customer_email"), "payment_intent": "pi_j15_mock", "payment_status": "paid", "amount_total": amount, "currency": "usd"}
			if scopedOffer {
				paid["subscription"] = "sub_at7_browser_audio"
				paid["customer"] = "cus_at7_browser_audio"
			}
			if bundleFirst || secondApp {
				runID := "py1-j15-browser-bundle"
				if secondApp {
					runID = "at7-browser-second-app"
				}
				paid["metadata"] = map[string]string{"lpbs_py1_test_run_id": runID, "lpbs_py1_test_outcome": "checkout_success"}
				paid["payment_status"] = "unpaid"
				if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, "evt_j15_waiting", "checkout.session.completed", paid); err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
				var access int
				if err := db.QueryRow("SELECT COUNT(*) FROM subscriptions WHERE subscription_id='sub_at7_browser_audio'").Scan(&access); err != nil || access != 0 {
					http.Error(w, "unpaid checkout cannot provision access", 500)
					return
				}
				paid["payment_status"] = "paid"
				for range 2 {
					if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, "evt_j15_paid", "checkout.session.async_payment_succeeded", paid); err != nil {
						http.Error(w, err.Error(), 500)
						return
					}
				}
			} else if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, "evt_j15_paid", "checkout.session.completed", paid); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			if journey == "aquila-plus" {
				var count int
				if err := db.QueryRow("SELECT count(*) FROM credit_funding_lots").Scan(&count); err != nil || count != 0 {
					http.Error(w, "checkout alone must not grant credits", 500)
					return
				}
				for _, event := range []string{"evt_aquila_invoice", "evt_aquila_invoice", "evt_aquila_invoice_again"} {
					if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, event, "invoice.paid", aquilaInvoice()); err != nil {
						t.Errorf("Aquila invoice: %v", err)
						http.Error(w, err.Error(), 500)
						return
					}
				}
				var grants, matching int
				err := db.QueryRow(`SELECT count(*),count(*) FILTER (WHERE business_account_id=$1 AND granted=7000000 AND remaining=granted AND NOT livemode AND paid_amount_minor=1000) FROM credit_funding_lots`, values.Get("metadata[business_account_id]")).Scan(&grants, &matching)
				if err != nil || grants != 1 || matching != 1 {
					t.Errorf("Aquila grants after invoice replay: total=%d matching=%d err=%v", grants, matching, err)
					http.Error(w, "invoice replay changed account funding", 500)
					return
				}
			}
			if workspaceSwitch {
				if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, "evt_j15_paid", "checkout.session.completed", paid); err != nil {
					http.Error(w, err.Error(), http.StatusInternalServerError)
					return
				}
			}
			http.Redirect(w, r, values.Get("success_url"), http.StatusSeeOther)
		case journey == "aquila-plus" && r.URL.Path == "/v1/subscriptions/"+browserSubscription:
			json.NewEncoder(w).Encode(map[string]any{
				"id": browserSubscription, "customer": browserCustomer, "status": "active",
				"items": map[string]any{"data": []any{map[string]any{"id": "si_aquila_browser", "price": map[string]any{"id": checkoutPrice}}}},
			})
		case strings.HasPrefix(r.URL.Path, "/v1/payment_intents/"):
			json.NewEncoder(w).Encode(map[string]any{"id": "pi_j15_mock", "latest_charge": "ch_j15_mock"})
		case strings.HasPrefix(r.URL.Path, "/v1/charges/"):
			checkoutMu.Lock()
			amount := checkoutAmount
			checkoutMu.Unlock()
			json.NewEncoder(w).Encode(map[string]any{"id": "ch_j15_mock", "payment_intent": "pi_j15_mock", "amount": amount, "currency": "usd", "livemode": false})
		default:
			http.NotFound(w, r)
		}
	}))
	defer stripe.Close()
	if upgrade != nil {
		upgrade.setBaseURL(stripe.URL)
	}
	payment := commerce.NewPaymentSettingsServiceWithCredentials(db, func(context.Context, string) (string, error) { return "", nil }, nil)
	s.stripeService = NewStripeServiceWithSettings(db, plans, payment)
	s.stripeService.UseConfigLoader(func(context.Context) (stripeRuntimeConfig, error) {
		return stripeRuntimeConfig{secretKey: "sk_test_j15_mock", publishableKey: "pk_test_j15_mock", webhookSecret: "whsec_j15_mock", hasSecret: true, hasPublishable: true, hasWebhook: true, apiBase: stripe.URL}, nil
	})
	if err := s.stripeService.RefreshConfig(context.Background()); err != nil {
		t.Fatal(err)
	}
	registerAuthRoutes(s)
	businesshttp.RegisterRoutes(s.router, businesshttp.Dependencies{Repository: s.businessAccounts, UserID: getUserID, UserEmail: getUserEmail}, s.requireUserAuth)
	registerBillingRoutes(s)
	registerCreditsRoutes(s)
	if scopedOffer {
		s.accountSecurityService = accountsecurity.NewService(accountsecurity.Options{Store: db, Auth: auth})
		registerAccountRoutes(s)
	}
	brandingRoot := t.TempDir()
	variantsDir := filepath.Join(brandingRoot, "variants")
	if err := os.MkdirAll(variantsDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if journey == "aquila-plus" {
		s.router.HandleFunc("/__j15/refund-aquila", s.requireUserAuth(func(w http.ResponseWriter, r *http.Request) {
			refund := map[string]any{"id": "ch_j15_mock", "payment_intent": "pi_j15_mock", "amount_refunded": 1000}
			for range 2 {
				if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, "evt_aquila_refund", "charge.refunded", refund); err != nil {
					http.Error(w, err.Error(), 500)
					return
				}
			}
			if err := deliverFixtureStripeEvent(r.Context(), fixtureOrigin, "evt_aquila_delayed", "invoice.paid", aquilaInvoice()); err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})).Methods(http.MethodPost)
		// Keep the account page's app names tied to the storefront revision a buyer sees.
		control, err := os.ReadFile("../config/variants/control.json")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(variantsDir, "control.json"), control, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(filepath.Join(brandingRoot, "presentations", "control"), os.DirFS("../config/presentations/control")); err != nil {
			t.Fatal(err)
		}
	}
	branding, err := os.ReadFile("../config/branding.json")
	if err != nil {
		t.Fatal(err)
	}
	var publicConfig map[string]any
	if err := json.Unmarshal(branding, &publicConfig); err != nil {
		t.Fatal(err)
	}
	delete(publicConfig, "smtp_password")
	branding, _ = json.Marshal(publicConfig)
	brandingPath := filepath.Join(brandingRoot, "branding.json")
	if err := os.WriteFile(brandingPath, branding, 0o600); err != nil {
		t.Fatal(err)
	}
	s.configStore = experimentation.NewConfigStoreWithOptions(experimentation.ConfigStoreOptions{VariantsDir: variantsDir, BrandingPath: brandingPath})
	if err := s.configStore.LoadAll(); err != nil {
		t.Fatal(err)
	}
	if journey == "aquila-plus" {
		s.configStore.SetPresentationStorage(filerouting.New(storage.Paths{ConfigDir: brandingRoot}), nil)
		landinghttp.RegisterLandingConfigConnectRoutes(s.router, newLandingConfigService(s.configStore, plans, nil))
	}
	varianthttp.RegisterBrandingConnectRoutes(s.router, s.configStore, s.requireAdminStepUp)
	pricinghttp.RegisterRoutes(s.router, plans.GetPricingOverview)
	if !scopedOffer {
		// The fixture inserts the separate subscription directly in its own DB.
		s.accountService.SetCacheTTL(0)
		registerAIDoorRoutes(s, &aidoor.Door{
			Keys: aidoor.KeyStore{DB: db},
			Wallet: commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
				DB: db, Limits: limits, Dialect: "postgres", LiveMode: &live,
			}),
			GatewayURL: os.Getenv("VROOLI_J15_GATEWAY"),
			// Only the isolated journey gateway accepts this fixture assertion.
			SignCreditAssertion: func(aidoor.Key, string, string) (string, error) {
				return "fixture-credit-assertion", nil
			},
		})
	}
	dist, err := filepath.Abs(uiDist)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dist, "index.html")); err != nil {
		t.Fatal("build LPBS UI before browser journey: ", err)
	}
	files := http.FileServer(http.Dir(dist))
	s.router.PathPrefix("/").HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/landing_page_business_suite.") {
			http.NotFound(w, r)
			return
		}
		if _, err := os.Stat(filepath.Join(dist, filepath.Clean(r.URL.Path))); err != nil {
			// Match the production UI server's root base for Vite's relative assets.
			data, err := os.ReadFile(filepath.Join(dist, "index.html"))
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			io.WriteString(w, strings.Replace(string(data), "<head>", `<head><base href="/">`, 1))
			return
		}
		files.ServeHTTP(w, r)
	})
	server.Start()
	if scopedOffer {
		testScopedSubscriptionBrowser(t, db, server.URL, journey, sessionID, checkoutPrice)
		if upgrade != nil {
			upgrade.assertReceipts(t, db)
		}
		checkoutMu.Lock()
		defer checkoutMu.Unlock()
		if checkoutCalls != 1 {
			t.Fatalf("provider saw %d checkout requests, want one original checkout", checkoutCalls)
		}
		return
	}
	fmt.Println("BROWSER_URL=" + server.URL)
	<-done
}

func testScopedSubscriptionBrowser(t *testing.T, db *sql.DB, base, journey, sessionID, checkoutPrice string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "python3", "../test/scoped_subscription_journey.py", base, journey, checkoutPrice)
	output, err := command.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("scoped subscription through the browser: %v", err)
	}
	var status, account, price, checkoutAccount string
	if err := db.QueryRow(`SELECT s.status,s.business_account_id,s.price_id,c.business_account_id
		FROM subscriptions s JOIN checkout_sessions c ON c.subscription_id=s.subscription_id
		WHERE s.subscription_id='sub_at7_browser_audio' AND c.session_id=$1`, sessionID).Scan(&status, &account, &price, &checkoutAccount); err != nil {
		t.Fatal(err)
	}
	finalPrice := checkoutPrice
	if journey == "bundle-upgrade" || journey == "bundle-first" || journey == "same-identity-workspace" || journey == "second-app-upgrade" {
		finalPrice = "price_at7_browser_bundle"
	}
	if status != "active" || !strings.HasPrefix(account, "personal:") || account != checkoutAccount || price != finalPrice {
		t.Fatalf("unexpected subscription projection: %s %s %s", status, account, price)
	}
	if journey == "aquila-plus" {
		var remaining, lots int64
		if err := db.QueryRow("SELECT sum(remaining),count(*) FROM credit_funding_lots WHERE business_account_id=$1 AND NOT livemode", account).Scan(&remaining, &lots); err != nil || remaining != 0 || lots != 1 {
			t.Fatalf("Aquila remaining credits after duplicate refund: %d err=%v", remaining, err)
		}
	}
	if strings.HasPrefix(journey, "account-switch-") || journey == "second-app-upgrade" {
		var owner, alternate string
		for _, fixture := range []struct {
			email string
			id    *string
		}{{"buyer@example.invalid", &owner}, {"other-buyer@example.invalid", &alternate}} {
			if err := db.QueryRow(`SELECT id FROM business_accounts WHERE billing_email=$1`, fixture.email).Scan(fixture.id); err != nil {
				t.Fatal(err)
			}
		}
		if account != owner || account == alternate {
			t.Fatal("checkout completed on a different business account")
		}
		var alternateSubscriptions int
		if err := db.QueryRow(`SELECT count(*) FROM subscriptions WHERE business_account_id=$1`, alternate).Scan(&alternateSubscriptions); err != nil || alternateSubscriptions != 0 {
			t.Fatalf("alternate account subscription count = %d (%v)", alternateSubscriptions, err)
		}
	}
	if journey == "same-identity-workspace" {
		var alternateAccount, alternateStatus, alternateCustomer string
		if err := db.QueryRow(`SELECT business_account_id,status,customer_id FROM subscriptions WHERE subscription_id='sub_at7_workspace_poison'`).Scan(&alternateAccount, &alternateStatus, &alternateCustomer); err != nil {
			t.Fatal(err)
		}
		if alternateAccount == account || alternateStatus != "unpaid" || alternateCustomer != "cus_at7_workspace_fixture" {
			t.Fatal("personal purchase or upgrade changed the workspace fixture")
		}
		var purchases int
		if err := db.QueryRow(`SELECT count(*) FROM checkout_sessions WHERE business_account_id=$1`, alternateAccount).Scan(&purchases); err != nil || purchases != 0 {
			t.Fatalf("workspace received %d checkout records (%v)", purchases, err)
		}
	}
	var conversions int
	if err := db.QueryRow(`SELECT count(*) FROM metrics_events WHERE event_id=$1`, "conversion:"+sessionID).Scan(&conversions); err != nil || conversions != 1 {
		t.Fatalf("expected exactly one durable checkout conversion, got %d (%v)", conversions, err)
	}
}

// Poison the legacy email lookup with a newer inactive subscription in an
// older workspace of the same human. The authored checkout must create its own
// provider customer and the later personal portal must open only that customer.
func registerWorkspaceCustomerFixture(s *Server, db *sql.DB) {
	s.router.HandleFunc("/__j15/workspace-customer", s.requireUserAuth(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		account, err := s.businessAccounts.ResolveForUser(ctx, getUserID(ctx), getUserEmail(ctx), r.URL.Query().Get("business_account_id"))
		if err != nil || strings.HasPrefix(account.ID, "personal:") {
			http.Error(w, "workspace fixture requires a valid alternate membership", http.StatusForbidden)
			return
		}
		tx, err := db.BeginTx(ctx, nil)
		if err == nil {
			defer tx.Rollback()
			_, err = tx.ExecContext(ctx, `UPDATE business_accounts SET created_at=NOW()-INTERVAL '1 day' WHERE id=$1`, account.ID)
		}
		if err == nil {
			_, err = tx.ExecContext(ctx, `INSERT INTO subscriptions (subscription_id,customer_id,customer_email,business_account_id,status,updated_at)
				VALUES ('sub_at7_workspace_poison','cus_at7_workspace_fixture',$1,$2,'unpaid',NOW()+INTERVAL '1 hour')`, getUserEmail(ctx), account.ID)
		}
		if err == nil {
			err = tx.Commit()
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})).Methods(http.MethodPost)
}

func deliverFixtureStripeEvent(ctx context.Context, baseURL, eventID, eventType string, object map[string]any) error {
	body, err := json.Marshal(map[string]any{"id": eventID, "type": eventType, "livemode": false, "data": map[string]any{"object": object}})
	if err != nil {
		return err
	}
	timestamp := fmt.Sprint(time.Now().Unix())
	mac := hmac.New(sha256.New, []byte("whsec_j15_mock"))
	mac.Write([]byte(timestamp + "."))
	mac.Write(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/v1/webhooks/stripe", strings.NewReader(string(body)))
	if err != nil {
		return err
	}
	req.Header.Set("Stripe-Signature", "t="+timestamp+",v1="+hex.EncodeToString(mac.Sum(nil)))
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
		return fmt.Errorf("fixture Stripe webhook returned HTTP %d: %s", response.StatusCode, data)
	}
	return nil
}

func registerFixtureLeaseVerifier(router *mux.Router, auth *administration.UserAuthService) {
	router.HandleFunc("/__j15/verify-entitlement", func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Lease        string   `json:"lease"`
			Account      string   `json:"account"`
			Installation string   `json:"installation"`
			Resource     string   `json:"resource"`
			Audience     string   `json:"audience"`
			Link         string   `json:"link"`
			Scopes       []string `json:"scopes"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&request); err != nil || request.Account == "" {
			http.Error(w, "invalid local verification request", http.StatusBadRequest)
			return
		}
		public, err := auth.PublicKeySet()
		if err != nil {
			http.Error(w, "fixture public key unavailable", http.StatusInternalServerError)
			return
		}
		keys, err := consumeridentity.ParseJWKS(public)
		if err != nil {
			http.Error(w, "invalid fixture public key", http.StatusInternalServerError)
			return
		}
		claims, err := entitlementclient.VerifyFor(request.Lease, keys, time.Now(), entitlementclient.LeaseBinding{
			BusinessAccountID: request.Account, InstallationID: request.Installation, Resource: request.Resource,
			Audience: request.Audience, LinkID: request.Link, Scopes: request.Scopes,
		})
		if err != nil {
			http.Error(w, "lease refused for this account", http.StatusForbidden)
			return
		}
		json.NewEncoder(w).Encode(map[string]bool{
			"audio_tools": monetization.StatusDecisionForApp(claims, "audio-tools", "/pricing").Allowed,
			"web_console": monetization.StatusDecisionForApp(claims, "web-console", "/pricing").Allowed,
		})
	}).Methods(http.MethodPost)
}
