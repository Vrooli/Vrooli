package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/commerce"
)

const (
	browserAudioPrice     = "price_at7_browser_audio"
	browserBundlePrice    = "price_at7_browser_bundle"
	browserSubscription   = "sub_at7_browser_audio"
	browserCustomer       = "cus_at7_browser_audio"
	browserUpgradeReceipt = "at7-browser-bundle-upgrade"
	upgradeFailedEvent    = "evt_at7_upgrade_failed"
	upgradePaidEvent      = "evt_at7_upgrade_paid"
	upgradeAppliedEvent   = "evt_at7_upgrade_applied"
	upgradeExpiredEvent   = "evt_at7_upgrade_expired"
)

type browserUpgradeProvider struct {
	mu                                          sync.Mutex
	db                                          *sql.DB
	baseURL, webhookBase, returnURL, account    string
	price, standalonePrice, standaloneName      string
	standaloneMinor, bundleMinor                int64
	periodStart, periodEnd, now                 time.Time
	pending, voided                             bool
	paidMinor                                   int64
	failedInvoice                               map[string]any
	portalCalls, subscriptionReads, replayReads int
}

func newBrowserUpgradeProvider(t *testing.T, db *sql.DB, webhookBase string, plans *commerce.PlanService, standalonePrice string) *browserUpgradeProvider {
	t.Helper()
	standalone, err := plans.GetPlanByPriceID(standalonePrice)
	require.NoError(t, err)
	bundle, err := plans.GetPlanByPriceID(browserBundlePrice)
	require.NoError(t, err)
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	return &browserUpgradeProvider{db: db, webhookBase: webhookBase, price: standalonePrice, standalonePrice: standalonePrice,
		standaloneName: standalone.GetPlanName(), standaloneMinor: standalone.GetAmountCents(),
		bundleMinor: bundle.GetAmountCents(), periodStart: start, periodEnd: start.AddDate(0, 0, 30), now: start.AddDate(0, 0, 12)}
}

func (p *browserUpgradeProvider) setAccount(account string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.account = account
}

func (p *browserUpgradeProvider) setBaseURL(baseURL string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.baseURL = baseURL
}

// quote computes separate provider invoice lines using remaining seconds in the
// held billing period. Fixture prices and clock fractions yield whole cents.
func (p *browserUpgradeProvider) quote() (credit, charge int64) {
	remaining := int64(p.periodEnd.Sub(p.now) / time.Second)
	period := int64(p.periodEnd.Sub(p.periodStart) / time.Second)
	return -p.standaloneMinor * remaining / period, p.bundleMinor * remaining / period
}

func (p *browserUpgradeProvider) handle(w http.ResponseWriter, r *http.Request) bool {
	switch r.Method + " " + r.URL.Path {
	case "POST /v1/billing_portal/sessions":
		if err := r.ParseForm(); err != nil {
			http.Error(w, "invalid portal request", http.StatusBadRequest)
			return true
		}
		if r.Form.Get("customer") != browserCustomer || r.Form.Get("return_url") != p.webhookBase+"/account" {
			http.Error(w, "portal request lost the checkout customer or account return", http.StatusBadRequest)
			return true
		}
		p.mu.Lock()
		p.portalCalls++
		p.returnURL = r.Form.Get("return_url")
		portal := p.baseURL + "/portal"
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": "bps_at7_loopback", "customer": browserCustomer, "url": portal})
	case "GET /v1/subscriptions/" + browserSubscription:
		p.mu.Lock()
		p.subscriptionReads++
		subscription := p.subscription()
		p.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(subscription)
	case "GET /portal":
		p.mu.Lock()
		credit, charge := p.quote()
		pending := p.pending
		p.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><title>Test Billing Portal</title><h1>Upgrade to Business Suite</h1>
			<p>Unused %s credit: %s</p><p>Remaining Business Suite charge: %s</p><p>Total due today: %s</p>`,
			p.standaloneName, fixtureDollars(credit), fixtureDollars(charge), fixtureDollars(credit+charge))
		if pending {
			fmt.Fprint(w, `<form method="post" action="/portal/void"><button>Cancel pending upgrade</button></form>`)
		} else {
			fmt.Fprint(w, `<form method="post" action="/portal/decline"><button>Use declined test card</button></form>
				<form method="post" action="/portal/pay"><button>Pay prorated amount</button></form>`)
		}
	case "POST /portal/decline", "POST /portal/void", "POST /portal/pay":
		returnURL, err := p.transition(r.Context(), r.URL.Path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
		} else {
			http.Redirect(w, r, returnURL, http.StatusSeeOther)
		}
	default:
		return false
	}
	return true
}

func fixtureDollars(minor int64) string {
	if minor < 0 {
		return "-" + fixtureDollars(-minor)
	}
	return fmt.Sprintf("$%d.%02d", minor/100, minor%100)
}

func (p *browserUpgradeProvider) subscription() map[string]any {
	out := map[string]any{"id": browserSubscription, "customer": browserCustomer, "customer_email": "buyer@example.invalid", "status": "active",
		"metadata": map[string]any{"business_account_id": p.account, "bundle_key": "business_suite", "plan_tier": "pro"},
		"items":    map[string]any{"data": []any{map[string]any{"id": "si_at7_browser", "price": map[string]any{"id": p.price}}}}}
	if p.pending {
		out["pending_update"] = map[string]any{"expires_at": p.now.Add(time.Hour).Unix(),
			"subscription_items": []any{map[string]any{"id": "si_at7_browser", "price": browserBundlePrice}}}
	}
	return out
}

func (p *browserUpgradeProvider) invoice(id string, credit, charge int64, paid bool) map[string]any {
	details := map[string]any{"subscription": browserSubscription, "metadata": map[string]any{
		"lpbs_py1_test_run_id": browserUpgradeReceipt, "lpbs_py1_test_outcome": "upgrade",
	}}
	line := func(id string, amount int64) map[string]any {
		return map[string]any{"amount": amount, "price": map[string]any{"id": id}, "proration": true}
	}
	invoice := map[string]any{"id": id, "customer": browserCustomer, "customer_email": "buyer@example.invalid", "currency": "usd",
		"billing_reason": "subscription_update", "amount_due": credit + charge,
		"parent": map[string]any{"type": "subscription_details", "subscription_details": details}}
	if paid {
		invoice["status"], invoice["amount_paid"] = "paid", credit+charge
		invoice["lines"] = map[string]any{"data": []any{line(p.standalonePrice, credit), line(browserBundlePrice, charge)}}
	} else {
		// Older API subscriptions also carry a top-level reference. Put the
		// proposed price first to prove the failure cannot provision it.
		invoice["subscription"], invoice["status"] = browserSubscription, "open"
		invoice["lines"] = map[string]any{"data": []any{line(browserBundlePrice, charge), line(p.standalonePrice, credit)}}
	}
	return invoice
}

func (p *browserUpgradeProvider) transition(ctx context.Context, path string) (string, error) {
	p.mu.Lock()
	credit, charge := p.quote()
	returnURL := p.returnURL
	var id, kind string
	var event map[string]any
	switch {
	case path == "/portal/decline" && !p.pending && !p.voided:
		p.pending = true
		id, kind = upgradeFailedEvent, "invoice.payment_failed"
		event = p.invoice("in_at7_unpaid", credit, charge, false)
		p.failedInvoice = event
	case path == "/portal/void" && p.pending:
		p.pending, p.voided = false, true
		p.now = p.periodStart.AddDate(0, 0, 18)
		id, kind, event = upgradeExpiredEvent, "customer.subscription.pending_update_expired", p.subscription()
	case path == "/portal/pay" && p.voided && p.paidMinor == 0:
		p.pending = true
		p.paidMinor = credit + charge
		id, kind = upgradePaidEvent, "invoice.paid"
		event = p.invoice("in_at7_paid", credit, charge, true)
	default:
		p.mu.Unlock()
		return "", fmt.Errorf("invalid fixture provider transition")
	}
	p.mu.Unlock()

	if err := deliverFixtureStripeEvent(ctx, p.webhookBase, id, kind, event); err != nil {
		return "", err
	}
	if path == "/portal/pay" {
		// Invoice delivery can precede application of the pending update.
		var price, status string
		if err := p.db.QueryRowContext(ctx, "SELECT price_id,status FROM subscriptions WHERE subscription_id=$1", browserSubscription).Scan(&price, &status); err != nil {
			return "", err
		}
		if price != p.standalonePrice || status != "active" {
			return "", fmt.Errorf("invoice changed permissions before provider application: %s (%s)", price, status)
		}
		p.mu.Lock()
		p.price, p.pending = browserBundlePrice, false
		applied := p.subscription()
		lateFailure := p.failedInvoice
		p.mu.Unlock()
		if err := deliverFixtureStripeEvent(ctx, p.webhookBase, upgradeAppliedEvent, "customer.subscription.pending_update_applied", applied); err != nil {
			return "", err
		}
		p.mu.Lock()
		beforeReplay := p.subscriptionReads
		p.mu.Unlock()
		if err := deliverFixtureStripeEvent(ctx, p.webhookBase, id, kind, event); err != nil {
			return "", err
		}
		if err := deliverFixtureStripeEvent(ctx, p.webhookBase, upgradeAppliedEvent, "customer.subscription.pending_update_applied", applied); err != nil {
			return "", err
		}
		p.mu.Lock()
		p.replayReads = p.subscriptionReads - beforeReplay
		p.mu.Unlock()
		if err := deliverFixtureStripeEvent(ctx, p.webhookBase, "evt_at7_upgrade_delayed_failure", "invoice.payment_failed", lateFailure); err != nil {
			return "", err
		}
	}
	return returnURL, nil
}

func (p *browserUpgradeProvider) assertReceipts(t *testing.T, db *sql.DB) {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	require.Equal(t, 3, p.portalCalls, "normal Manage billing path for each attempt")
	require.Equal(t, 0, p.replayReads, "exact replay must not refresh or apply the subscription twice")
	require.True(t, p.voided)
	wantPaidMinor := 760
	if p.standalonePrice == webConsoleReplayOffer.priceID {
		wantPaidMinor = 680
	}
	require.EqualValues(t, wantPaidMinor, p.paidMinor)
	var amount int64
	var count int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(amount_minor),0) FROM py1_test_lifecycle_receipts
		WHERE run_id=$1 AND event_type='invoice.paid' AND stripe_object_id='in_at7_paid' AND billing_reason='subscription_update'
		      AND subscription_id=$2 AND currency='usd'`, browserUpgradeReceipt, browserSubscription).Scan(&count, &amount))
	require.Equal(t, 1, count)
	require.Equal(t, p.paidMinor, amount)
	for _, id := range []string{upgradePaidEvent, upgradeFailedEvent, upgradeAppliedEvent, upgradeExpiredEvent} {
		var status string
		var attempts int
		require.NoError(t, db.QueryRow("SELECT status,attempts FROM stripe_webhook_events WHERE stripe_event_id=$1", id).Scan(&status, &attempts))
		require.Equal(t, "processed", status, id)
		require.Equal(t, 1, attempts, id)
	}
	t.Logf("provider calculated %d cents, LPBS recorded %d cents once and replay performed %d subscription reads", p.paidMinor, amount, p.replayReads)
}
