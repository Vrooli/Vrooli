package commerce

import "testing"

func TestChargeFeeRequiresLinkedSameCurrencyBalance(t *testing.T) {
	session := map[string]any{"amount_total": 100.0, "currency": "usd", "payment_intent": "pi_one"}
	tx := map[string]any{"id": "txn_one", "source": "ch_one", "object": "balance_transaction", "type": "charge", "amount": 100.0, "net": 100.0, "fee": 0.0, "currency": "usd"}
	charge := map[string]any{"id": "ch_one", "livemode": true, "status": "succeeded", "paid": true, "captured": true, "payment_intent": "pi_one", "amount_captured": 100.0, "currency": "usd", "balance_transaction": tx}
	if id, fee, ok := chargeFee(session, charge, true); !ok || fee != 0 || id != "txn_one" {
		t.Fatal("verified zero fee lost")
	}
	for _, tc := range []struct {
		object map[string]any
		field  string
		wrong  any
	}{
		{tx, "source", "ch_other"}, {tx, "currency", "cad"}, {tx, "fee", nil}, {tx, "net", 97.0}, {tx, "amount", 101.0}, {tx, "type", "refund"}, {charge, "captured", false}, {charge, "livemode", false}, {charge, "payment_intent", "pi_other"}, {charge, "balance_transaction", "txn_one"},
	} {
		before := tc.object[tc.field]
		tc.object[tc.field] = tc.wrong
		if _, _, ok := chargeFee(session, charge, true); ok {
			t.Error(tc.field)
		}
		tc.object[tc.field] = before
	}
}
