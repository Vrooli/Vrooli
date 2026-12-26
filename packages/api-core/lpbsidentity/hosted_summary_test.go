package lpbsidentity

import (
	"encoding/json"
	"testing"
)

func TestHostedSummaryRequiresExplicitLedgerBalance(t *testing.T) {
	for _, raw := range []string{`{}`, `{"balance_credits":null}`, `{"balance_credits":0}`, `{"balance_credits":""}`, `{"balance_credits":"9223372036854775808"}`} {
		var summary HostedSummary
		if err := json.Unmarshal([]byte(raw), &summary); err == nil {
			t.Errorf("accepted incomplete balance %s", raw)
		}
	}
	for _, value := range []int64{0, -1, 9007199254740993} {
		want := HostedSummary{PlanTier: "pro", SubscriptionState: "SUBSCRIPTION_STATE_ACTIVE", BalanceCredits: value, DisplayCreditsMultiplier: 0.001, DisplayCreditsLabel: "credits", Supporter: value == 0}
		wire, err := json.Marshal(want)
		if err != nil {
			t.Fatal(err)
		}
		var got HostedSummary
		if err = json.Unmarshal(wire, &got); err != nil || got != want {
			t.Fatalf("decoded %+v, want %+v, err %v", got, want, err)
		}
	}
}

func TestHostedScopePolicyIsClosed(t *testing.T) {
	for _, tc := range []struct {
		client, scope string
		want          bool
	}{
		{"web-console", HostedScopeRead, true},
		{"web-console", HostedScopeConnect, true},
		{"system-monitor", HostedScopeRead, true},
		{"system-monitor", HostedScopeConnect, false},
		{"prompt-manager", HostedScopeConnect, false},
		{"web-console", "", false},
		{"web-console", "account:spend", false},
		{"unknown", HostedScopeRead, false},
	} {
		if got := HostedScopeAllowed(tc.client, tc.scope); got != tc.want {
			t.Fatalf("%s %s: got %v", tc.client, tc.scope, got)
		}
	}
}
