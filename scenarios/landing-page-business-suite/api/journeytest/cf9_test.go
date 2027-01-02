//go:build lpbs_qualification

package journeytest

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
)

func TestCF9StripeChargebackFixtureAppliesOnceToOriginLot(t *testing.T) {
	data, err := os.ReadFile("../internal/commerce/testdata/cf9/stripe-chargeback.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		CaseID      string `json:"case_id"`
		Rail        string `json:"rail"`
		Livemode    bool   `json:"livemode"`
		SourceEvent struct {
			ID     string         `json:"id"`
			Type   string         `json:"type"`
			Object map[string]any `json:"object"`
		} `json:"source_event"`
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture.CaseID == "" || fixture.Rail != "stripe" || fixture.Livemode || fixture.SourceEvent.ID == "" {
		t.Fatal("CF9 Stripe fixture must identify an isolated test-mode source event")
	}

	c := newCheckout(t)
	c.event(t, "cf9-paid", "checkout.session.completed", "paid")
	if err := c.reversal(t, fixture.SourceEvent.ID, fixture.SourceEvent.Type, fixture.SourceEvent.Object); err != nil {
		t.Fatalf("apply fixture reversal: %v", err)
	}
	var lotStatus string
	var remaining, granted int64
	if err := c.s.db.QueryRow(`SELECT status,remaining,granted FROM credit_funding_lots WHERE provider='stripe' AND provider_ref=$1`, fixture.SourceEvent.Object["payment_intent"]).Scan(&lotStatus, &remaining, &granted); err != nil {
		t.Fatalf("read source lot after chargeback: %v", err)
	}
	if lotStatus != "frozen" || remaining != granted {
		t.Fatalf("source lot status=%s remaining=%d; want frozen with the original unspent credits=%d", lotStatus, remaining, granted)
	}
	if err := c.reversal(t, fixture.SourceEvent.ID, fixture.SourceEvent.Type, fixture.SourceEvent.Object); err != nil {
		t.Fatalf("identical source replay: %v", err)
	}
	var eventCount int
	if err := c.s.db.QueryRow(`SELECT COUNT(*) FROM funding_provider_events WHERE event_id=$1 AND livemode=FALSE`, fixture.SourceEvent.ID).Scan(&eventCount); err != nil || eventCount != 1 {
		t.Fatalf("source event count=%d error=%v; want one accepted event", eventCount, err)
	}
	changed := map[string]any{}
	for key, value := range fixture.SourceEvent.Object {
		changed[key] = value
	}
	changed["amount"] = float64(1199)
	if err := c.reversal(t, fixture.SourceEvent.ID, fixture.SourceEvent.Type, changed); err == nil {
		t.Fatal("changed payload under an accepted Stripe event identity was not rejected")
	}
}

func TestCF9LegacyFundingOutboxRetainsExactUnTypedReplay(t *testing.T) {
	data, err := os.ReadFile("../internal/commerce/testdata/cf9/stripe-chargeback.json")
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
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	c := newCheckout(t)
	c.event(t, "cf9-legacy-paid", "checkout.session.completed", "paid")
	if err := c.reversal(t, fixture.SourceEvent.ID, fixture.SourceEvent.Type, fixture.SourceEvent.Object); err != nil {
		t.Fatalf("create pending legacy reversal: %v", err)
	}
	if _, err := c.s.db.Exec(`UPDATE funding_ledger_outbox SET source_event_id='',source_event_type='' WHERE delivered_at IS NULL`); err != nil {
		t.Fatal(err)
	}
	var lotID string
	var outboxID int64
	if err := c.s.db.QueryRow(`SELECT lot_id,id FROM funding_ledger_outbox WHERE delivered_at IS NULL`).Scan(&lotID, &outboxID); err != nil {
		t.Fatal(err)
	}
	config := startFundingLedger(t)
	if _, err := c.s.db.Exec(`INSERT INTO funding_ledger_sinks VALUES(FALSE,$1,$2,$3,$4,$5,$6)`, config["url"], config["adapter"], config["book"], config["loss"], config["refund"], config["fee"]); err != nil {
		t.Fatal(err)
	}
	startJourneyFundingWorker(t, c.s, config)
	waitFundingLedgerDelivery(t, c.s)
	postings, err := listJourneyLedgerPostings(context.Background(), config, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(postings.Msg.GetPostings()) != 1 {
		t.Fatalf("legacy outbox must produce one posting: %v", postings.Msg)
	}
	first := postings.Msg.GetPostings()[0]
	event := first.GetEvent()
	wantExternalID := fmt.Sprintf("lpbs-funding:%s:%d", lotID, outboxID)
	if event.GetExternalId() != wantExternalID || event.GetCategory() != "funding.credit_topup.dispute" ||
		event.GetDescription() != "LPBS attributed funding reversal" || event.GetCreditLotTransition() != nil {
		t.Fatalf("legacy retry changed its original payload: %v", event)
	}
	if _, err := c.s.db.Exec(`UPDATE funding_ledger_outbox SET delivered_at=NULL WHERE delivered_at IS NOT NULL`); err != nil {
		t.Fatal(err)
	}
	waitFundingLedgerDelivery(t, c.s)
	replayed, err := listJourneyLedgerPostings(context.Background(), config, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(replayed.Msg.GetPostings()) != 1 || replayed.Msg.GetPostings()[0].GetId() != first.GetId() {
		t.Fatalf("legacy exact retry duplicated or changed its posting: %v", replayed.Msg)
	}
}
