//go:build lpbs_qualification

package journeytest

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"landing-page-business-suite-api/internal/commerce"
)

func TestJ15_BundleStripeBuyerBrowserReconcilesOnce(t *testing.T) {
	spine := newSpine(t)
	ctx := t.Context()
	dist := os.Getenv("VROOLI_AT7_BROWSER_UI_DIST")
	if dist == "" {
		uiRoot, err := filepath.Abs("../../ui")
		if err != nil {
			t.Fatal(err)
		}
		dist = filepath.Join(t.TempDir(), "bundle-ui")
		build := exec.CommandContext(ctx, "pnpm", "exec", "vite", "build", "--outDir", dist)
		build.Dir = uiRoot
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build isolated LPBS browser UI: %v\n%s", err, output)
		}
	}
	child := exec.CommandContext(ctx, "go", "test", ".", "-count=1", "-v", "-run", "^TestJourneyBrowserServer$")
	child.Dir = ".."
	child.Env = append(os.Environ(), "GOWORK=off", "LPBS_SECURE_COOKIES=false", "VROOLI_J15_DB="+spine.dbURL, "VROOLI_J15_BUNDLE_UI_DIST="+dist)
	output, err := child.CombinedOutput()
	t.Log(string(output))
	if err != nil {
		t.Fatalf("maintained bundle buyer browser failed: %v", err)
	}
	ledger := startFundingLedger(t)
	writer, err := commerce.NewMoneyLedgerPY1TestServiceWriter(ledger["url"], py1JourneyLedgerToken(ledger["landing_page_token"]), nil)
	if err != nil {
		t.Fatal(err)
	}
	target := commerce.PY1TestLedgerTarget{AdapterID: ledger["adapter"], BookID: ledger["book"], RevenueAccountID: ledger["service_order_revenue"]}
	webhook := commerce.NewStripeWebhookService(commerce.StripeWebhookOptions{DB: spine.db})
	posted, err := webhook.DispatchTestEconomicReceipt(ctx, writer, target, "py1-j15-browser-bundle", "checkout_success")
	if err != nil || posted == nil || posted.AmountMinor != 2900 || posted.CheckoutSessionID != "cs_test_j15_mock_bundle" ||
		posted.MoneyLedgerPostingID == "" || posted.MoneyLedgerReceiptID == "" {
		t.Fatalf("browser checkout did not reconcile to a scoped test receipt: %+v err=%v", posted, err)
	}
	replay, err := webhook.DispatchTestEconomicReceipt(ctx, writer, target, "py1-j15-browser-bundle", "checkout_success")
	if err != nil || replay == nil || replay.MoneyLedgerPostingID != posted.MoneyLedgerPostingID || replay.MoneyLedgerReceiptID != posted.MoneyLedgerReceiptID {
		t.Fatalf("browser checkout replay changed its accepted receipt: %+v err=%v", replay, err)
	}
	postings, err := listJourneyLedgerPostings(ctx, ledger, 10)
	if err != nil || len(postings.Msg.GetPostings()) != 1 {
		t.Fatalf("browser checkout must post exactly once: %v", err)
	}
	if path := os.Getenv("LPBS_J15_BUNDLE_RECEIPT"); path != "" {
		data, err := json.MarshalIndent(posted, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("browser bundle order=%s subscription=%s posting=%s receipt=%s", posted.CheckoutSessionID, posted.SubscriptionID, posted.MoneyLedgerPostingID, posted.MoneyLedgerReceiptID)
}
