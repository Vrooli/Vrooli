package commerce

import "testing"

func TestPaidCreditWarnings(t *testing.T) {
	global := TierLimit{LimitKey: "ai_credits", LimitType: "cost_based", LimitValue: 1, CostMultiplier: 100}
	app := "aquila"
	local := global
	local.AppBundleKey = &app
	conflict := local
	conflict.CostMultiplier++
	zero := global
	zero.LimitValue = 0
	unlimited := global
	unlimited.LimitValue = -1
	for _, tc := range []struct {
		name string
		rows []TierLimit
		warn bool
	}{
		{"missing", nil, true}, {"legacy", []TierLimit{local}, true}, {"zero", []TierLimit{zero}, true}, {"conflict", []TierLimit{global, conflict}, true}, {"duplicate", []TierLimit{global, global}, true}, {"matched", []TierLimit{global, local}, false}, {"unlimited", []TierLimit{unlimited}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := PaidCreditWarnings(map[string][]TierLimit{"solo": tc.rows}, []string{app})
			if (w["solo"] != "") != tc.warn || w["free"] != "" || w["pro"] == "" || w["studio"] == "" || w["business"] == "" {
				t.Fatal(w)
			}
		})
	}
}
