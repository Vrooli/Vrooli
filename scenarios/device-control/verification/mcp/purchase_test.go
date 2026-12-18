package main

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	contract "github.com/vrooli/vrooli/scenarios/device-control/verification"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

func approvedBuyerFixture(t *testing.T) (*adapter, string) {
	t.Helper()
	dir := t.TempDir()
	file := filepath.Join(dir, "plan.json")
	plan := purchase{Origin: "https://seller.example", Amount: 100, PayTo: "0x" + strings.Repeat("3", 40), Payer: "0x" + strings.Repeat("4", 40), Key: "one", Input: contract.Input{URL: "https://site.example/check", Profile: "quick"}}
	data, err := json.Marshal(plan)
	if err != nil || writePrivate(file, data) != nil {
		t.Fatal("cannot create fixture plan")
	}
	p, err := readPlan(file, "", 100)
	if err != nil {
		t.Fatal(err)
	}
	a := &adapter{service: true, base: p.Origin, client: &http.Client{}, remote: true, readOnly: true}
	if err := a.bindPurchase(p, file, 100); err != nil {
		t.Fatal(err)
	}
	return a, file
}

func TestOnePaidPlanCannotBecomeGeneralCheckout(t *testing.T) {
	a, file := approvedBuyerFixture(t)
	for _, cap := range []int64{-1, 0, 99} {
		if _, err := readPlan(file, "", cap); err == nil {
			t.Fatalf("accepted budget %d", cap)
		}
	}
	for _, item := range a.tools() {
		if item["name"] == tool || item["name"] == repeatTool {
			t.Fatal("advertised checkout without wallet handoff")
		}
	}
	if a.purchase.matches(a.purchase.Input, "another") || a.purchase.matches(contract.Input{URL: "fixture://healthy", Profile: "quick"}, a.purchase.Key) {
		t.Fatal("plan escaped its scope")
	}
	raw, _ := json.Marshal(a.purchase)
	for _, change := range [][2]string{
		{"https://seller.example", "http://seller.example"}, {"https://seller.example", "https://127.0.0.1"},
		{"https://site.example/check", "fixture://healthy"}, {`"amount_minor":100`, `"amount_minor":200,"amount_minor":100`},
		{`"origin"`, `"ORIGIN"`}, {a.purchase.Payer, a.purchase.PayTo},
	} {
		bad := filepath.Join(t.TempDir(), "bad.json")
		if err := writePrivate(bad, []byte(strings.Replace(string(raw), change[0], change[1], 1))); err != nil {
			t.Fatal(err)
		}
		if _, err := readPlan(bad, "", 100); err == nil {
			t.Errorf("accepted %q", change[1])
		}
	}
	changed := *a.purchase
	changed.digest = strings.Repeat("d", 64)
	if err := a.bindPurchase(&changed, file, 100); err == nil {
		t.Fatal("reused a prior buyer after changing the plan")
	}
}

func TestExactWalletAndSettlementBindings(t *testing.T) {
	a, _ := approvedBuyerFixture(t)
	p := a.purchase
	now := time.Unix(1800000000, 0)
	resource := map[string]string{"url": p.Origin + orderPath, "description": "fixture", "mimeType": jsonType}
	accepted := object{"amount": "1000000", "asset": x402order.BaseUSDC, "payTo": p.PayTo, "maxTimeoutSeconds": 300, "network": x402order.Network, "scheme": "exact", "extra": map[string]string{"assetTransferMethod": "eip3009", "name": "USD Coin", "version": "2"}}
	encode := func(text string) string { return base64.StdEncoding.EncodeToString([]byte(text)) }
	raw, _ := json.Marshal(object{"x402Version": 2, "resource": resource, "accepts": []any{accepted}, "extensions": object{}})
	q, err := a.reviewPayment(encode(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	nonce := "0x" + strings.Repeat("b", 64)
	auth := map[string]string{"from": p.Payer, "to": p.PayTo, "value": "1000000", "nonce": nonce, "validAfter": strconv.FormatInt(now.Unix()-1, 10), "validBefore": strconv.FormatInt(now.Unix()+300, 10)}
	wire, _ := json.Marshal(object{"x402Version": 2, "resource": resource, "accepted": accepted, "payload": object{"authorization": auth, "signature": "0x" + strings.Repeat("e", 130)}, "extensions": object{}})
	if !q.accepts(encode(string(wire)), now) {
		t.Fatal("matching wallet wire response was rejected")
	}
	for _, change := range [][2]string{
		{"seller.example", "other.example"}, {p.PayTo, p.Payer}, {p.Payer, p.PayTo}, {x402order.Network, "eip155:1"},
		{x402order.BaseUSDC, p.Payer}, {"1000000", "1000001"}, {"eip3009", "other"}, {"1800000300", "1800000900"},
		{"1800000300", "1800000001"}, {nonce, "0x00"}, {`"value":`, `"value":"9999","value":`},
	} {
		if q.accepts(encode(strings.ReplaceAll(string(wire), change[0], change[1])), now) {
			t.Errorf("accepted changed %s", change[0])
		}
	}
	for _, bad := range []string{strings.Replace(string(raw), p.PayTo, p.Payer, 1), strings.Replace(string(raw), "1000000", "1000001", 1), strings.Replace(string(raw), "300,", "1,", 1)} {
		if _, err := a.reviewPayment(encode(bad)); err == nil {
			t.Error("emitted mismatched challenge")
		}
	}
	o := order{terms: q.terms, State: "reconciled", Transaction: nonce, ExternalID: "treasury-x402-inflow:" + nonce, Posting: "p", Receipt: "r"}
	header := make(http.Header)
	receipt, _ := x402order.SettlementHeader(nonce, p.Payer, x402order.Network, 100, "USD")
	header.Set("Payment-Response", receipt)
	if a.confirmPayment(o, header) != nil {
		t.Fatal("matching confirmation rejected")
	}
	wrong, _ := x402order.SettlementHeader(nonce, p.PayTo, x402order.Network, 100, "USD")
	for _, values := range [][]string{{}, {wrong}, {receipt, receipt}} {
		header["Payment-Response"] = values
		if a.confirmPayment(o, header) == nil {
			t.Error("unmatched settlement accepted")
		}
	}
}
