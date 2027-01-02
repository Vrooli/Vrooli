package agentspend

import (
	"context"
	v1 "github.com/vrooli/vrooli/packages/proto/gen/go/treasury/v1/authorization"
	"testing"
	"treasury/internal/authorization"
	"treasury/internal/identity"
	"treasury/internal/rail"
	"treasury/internal/settlement"
)

type testDelivery struct {
	calls int
	data  string
}

func (d *testDelivery) PrivateResponse(ctx context.Context, q rail.Query) string {
	d.calls++
	if q.ExternalID != "tx" || q.SettlementID != "s" || q.InstrumentID != "mpp-i" || q.AuthorizationID != "a" || q.AmountMinor != 750 || q.Currency != "OUSD" {
		return ""
	}
	return d.data
}

func TestPrivateDeliveryBinding(t *testing.T) {
	d := &testDelivery{data: `{"private":true}`}
	h := connectHandler{delivery: d}
	auth := authorization.Record{ID: "a", RequestingAgent: "owner", MandateID: "m", Counterparty: "provider", AmountMinor: 750, Currency: "OUSD", SettlementID: "s", InstrumentID: "mpp-i", SettlementIdempotencyKey: "k"}
	charge := settlement.Record{ID: "s", AuthorizationID: "a", MandateID: "m", InstrumentID: "mpp-i", IdempotencyKey: "k", Rail: "tempo-mpp", Counterparty: "provider", AmountMinor: 750, Currency: "OUSD", Outcome: settlement.OutcomeSettled, ExternalID: "tx"}
	msg := &v1.ReportOutcomeRequest{AuthorizationId: "a", SettlementId: "s", InstrumentId: "mpp-i", IdempotencyKey: "k"}
	reply := func(owner string, c settlement.Record) *v1.ReportOutcomeResponse {
		r := h.settlementReply(t.Context(), msg, identity.Claims{Subject: owner}, auth, c)
		if msg.Delivery != "" && r.Header().Get("Cache-Control") != "private, no-store" {
			t.Fatal("cacheable")
		}
		return r.Msg
	}
	if r := reply("owner", charge); r.DeliveryState != "" || r.UntrustedResponseJson != "" {
		t.Fatal("unexpected delivery")
	}
	msg.Delivery = "private-json"
	reply("other", charge)
	for _, edit := range []func(*settlement.Record){
		func(c *settlement.Record) { c.Outcome = settlement.OutcomeUnknown },
		func(c *settlement.Record) { c.Rail = "manual" },
		func(c *settlement.Record) { c.AuthorizationID = "other" },
		func(c *settlement.Record) { c.IdempotencyKey = "other" },
		func(c *settlement.Record) { c.AmountMinor++ },
	} {
		bad := charge
		edit(&bad)
		reply("owner", bad)
	}
	if d.calls != 0 {
		t.Fatal("mismatched charge read")
	}
	if r := reply("owner", charge); r.DeliveryState != "delivered" || r.UntrustedResponseJson != d.data {
		t.Fatal("delivery missing")
	}
	d.data = ""
	if r := reply("owner", charge); r.DeliveryState != "unavailable" || r.Settlement == nil {
		t.Fatal("missing body changed payment")
	}
}
