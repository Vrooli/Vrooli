package catalog

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestTrialPreview(t *testing.T) {
	sample := `{"method":"tempo","intent":"charge","chainId":4217,"token":"` + tempoOUSD + `","rawAmount":"750","paymentRequired":true,"withinBudget":true,"recurring":false}`
	if n, e := validatePreview([]byte(sample)); n != 750 || e != nil {
		t.Fatal(n, e)
	}
	for k, v := range map[string]string{"4217": "8453", "750": "10001", tempoOUSD: "other", "charge": "session", "false": "true"} {
		if _, e := validatePreview([]byte(strings.Replace(sample, k, v, 1))); e == nil {
			t.Fatal(k)
		}
	}
}
func TestTrialLogin(t *testing.T) {
	for _, mode := range []string{"new", "funded", "mismatch", "cancel", "existing", "wrongnetwork", "offline"} {
		calls := []string{}
		err := connectWallet(750, func() error {
			calls = append(calls, "prepare")
			if mode == "cancel" {
				return errors.New("no wallet")
			}
			return nil
		}, func(interactive bool, args ...string) ([]byte, error) {
			calls = append(calls, args[0])
			switch args[0] {
			case "address":
				if len(calls) == 1 && (mode == "new" || mode == "cancel") {
					return []byte(`{"code":"E_NOT_AUTHENTICATED"}`), errors.New("signed out")
				}
				if mode == "offline" {
					return nil, errors.New("offline")
				}
				network := "mainnet"
				if mode == "wrongnetwork" {
					network = "testnet"
				}
				return []byte(`{"network":"` + network + `","address":"0x1111111111111111111111111111111111111111"}`), nil
			case "login":
				if !interactive || !strings.Contains(strings.Join(args, " "), "--limit 0.01:OUSD --expiry 1d") {
					t.Fatal(args)
				}
			case "keys":
				return []byte(trialList(time.Now())), nil
			case "balance":
				amount := "0"
				if mode == "funded" {
					amount = "0.000750"
				}
				token := tempoOUSD
				if mode == "mismatch" {
					token = "other"
				}
				return []byte(`{"network":"mainnet","account":"0x1111111111111111111111111111111111111111","balances":[{"token":"` + token + `","amount":"` + amount + `"}]}`), nil
			case "fund":
			default:
				t.Fatal(args)
			}
			return nil, nil
		})
		want := map[string]string{"funded": "address keys balance", "mismatch": "address keys balance", "cancel": "address prepare", "new": "address prepare login address keys balance fund", "existing": "address keys balance fund", "wrongnetwork": "address", "offline": "address"}[mode]
		if strings.Join(calls, " ") != want || (err == nil) != (mode == "funded" || strings.HasSuffix(want, "fund")) {
			t.Fatal(mode, calls, err)
		}
	}
}

func trialList(now time.Time) string {
	return `{"network":"mainnet","keys":[{"name":"vrooli-api-trial","kind":"login","published":true,"revoked":false,"expiresAt":"` + now.Add(time.Hour).Format(time.RFC3339) + `","limits":[{"token":"` + tempoOUSD + `","limit":"0.010000","remaining":"0.003428"}]}]}`
}
func TestUnsafeTrial(t *testing.T) {
	now := time.Now()
	for _, bad := range []string{trialList(now.Add(-2 * time.Hour)), trialList(now.Add(24 * time.Hour)), strings.Replace(trialList(now), "0.010000", "0.02", 1), strings.Replace(trialList(now), tempoOUSD, "other", 1), strings.Replace(trialList(now), `"limits"`, `"revoked":true,"limits"`, 1), strings.Replace(trialList(now), `"limit"`, `"period":"1h","limit"`, 1)} {
		if _, ok := readTrial([]byte(bad), now); ok {
			t.Fatal(bad)
		}
	}
}

func TestTrialRegistration(t *testing.T) {
	now := time.Now()
	raw := strings.Replace(trialList(now), `"published":true`, `"published":false`, 1)
	k, ok := readTrial([]byte(raw), now)
	if !ok || k.Published || k.Units != 3428 {
		t.Fatal(k, ok)
	}
	for _, n := range []string{"0.02", "1e-5", "-1", "0.0000001", ""} {
		if _, ok := readTrial([]byte(strings.Replace(raw, "0.003428", n, 1)), now); ok {
			t.Fatal(n)
		}
	}
}

func TestTrialReadiness(t *testing.T) {
	key := trialState{"0.003428", "valid", 3428, true}
	for _, c := range []struct {
		price            uint64
		account, balance string
		available        uint64
		trial            trialState
		want             string
	}{
		{0, "a", "1", 10000, key, "quote_unavailable"},
		{750, "", "", 0, key, "wallet_unavailable"},
		{750, "a", "1", 10000, trialState{}, "trial_unverified"},
		{3429, "a", "1", 10000, key, "allowance_low"},
		{750, "a", "", 0, key, "balance_unverified"},
		{750, "a", "0", 0, key, "balance_low"},
		{750, "a", "1", 10000, trialState{"0.001", "valid", 1000, false}, "registration_pending"},
		{3428, "a", "1", 3428, key, "quote_covered"},
	} {
		if got := sampleState(c.price, c.account, c.balance, c.available, c.trial); got != c.want {
			t.Fatalf("got %s want %s", got, c.want)
		}
	}
}

func TestRenewalBoundaries(t *testing.T) {
	for _, mode := range []string{"expired", "depleted", "sufficient", "ambiguous", "changed", "denied", "overlimit"} {
		renewed := false
		err := renewTrial(750, func(interactive bool, args ...string) ([]byte, error) {
			switch args[0] {
			case "address":
				digit := "1"
				if renewed && mode == "changed" {
					digit = "2"
				}
				return []byte(`{"network":"mainnet","address":"0x` + strings.Repeat(digit, 40) + `"}`), nil
			case "keys":
				data := trialList(time.Now())
				if !renewed {
					switch mode {
					case "sufficient":
					case "ambiguous":
						parts := strings.Split(data, `"keys":[`)
						item := strings.TrimSuffix(parts[1], "]}")
						data = parts[0] + `"keys":[` + item + "," + item + "]}"
					case "expired":
						data = strings.Replace(trialList(time.Now().Add(-2*time.Hour)), `"published"`, `"expired":true,"published"`, 1)
					default:
						data = strings.Replace(data, "0.003428", "0.0001", 1)
					}
				} else if mode == "overlimit" {
					data = strings.Replace(data, "0.010000", "1", 1)
				}
				return []byte(data), nil
			case "login":
				if !interactive || renewed || strings.Join(args, " ") != "login --force --network mainnet --name vrooli-api-trial --limit 0.01:OUSD --expiry 1d" {
					t.Fatal(args)
				}
				renewed = true
				if mode == "denied" {
					return nil, errors.New("denied")
				}
			default:
				t.Fatal(args)
			}
			return nil, nil
		})
		if (err == nil) != (mode == "expired" || mode == "depleted") || renewed != (mode != "sufficient" && mode != "ambiguous") {
			t.Fatal(mode, renewed, err)
		}
	}
}

func TestTrialHistory(t *testing.T) {
	hash := "0x" + strings.Repeat("a", 64)
	for _, mode := range []string{"ok", "account", "sender", "hash", "offline", "other"} {
		r := trialReport{Account: "owner"}
		r.recent(func(args ...string) []byte {
			if args[0] == "activity" {
				raw := `{"network":"mainnet","account":"owner","items":[{"key":"vrooli-api-trial","direction":"out","type":"transfer","token":"` + tempoOUSD + `","hash":"` + hash + `","service":"Firecrawl","amount":"0.002"}]}`
				if mode == "account" {
					raw = strings.Replace(raw, "owner", "other", 1)
				}
				if mode == "other" {
					raw = strings.Replace(raw, "Firecrawl", "private", 1)
				}
				return []byte(raw)
			}
			if mode == "offline" {
				return nil
			}
			raw := `{"network":"mainnet","from":"owner","hash":"` + hash + `","status":"success"}`
			if mode == "sender" {
				raw = strings.Replace(raw, "owner", "other", 1)
			}
			if mode == "hash" {
				raw = strings.Replace(raw, hash, "other", 1)
			}
			return []byte(raw)
		})
		if mode == "account" || mode == "other" {
			if len(r.Charges) != 0 {
				t.Fatal(mode)
			}
			continue
		}
		if len(r.Charges) != 1 || (r.Charges[0].Status == "success") != (mode == "ok") {
			t.Fatal(mode, r)
		}
	}
}

func TestBoundRequestPlan(t *testing.T) {
	p := makePlan("mandate", "openrouter.mpp.tempo.xyz", "private input", 750)
	if p.InputRef != "vrooli/treasury/tempo-mpp/88af34dc9b99976b0b284144c269e94df5d8658c4c556fbc427adac90c83c9a0" {
		t.Fatal("request digest differs from gateway contract")
	}
	for _, args := range [][]string{p.Register, p.Propose, p.Settle} {
		s := strings.Join(args, " ")
		if strings.Contains(s, "private input") || !strings.Contains(s, "mpp-88af34dc") {
			t.Fatal("unbound or sensitive plan")
		}
	}
	if !strings.Contains(strings.Join(p.Propose, " "), "--amount-minor 750 --currency OUSD") {
		t.Fatal("amount is not exact")
	}
	changed := makePlan("mandate", "openrouter.mpp.tempo.xyz", "private input", 751)
	if len(p.Targets) != 2 || p.Targets[0] == changed.Targets[0] || p.Targets[1] == changed.Targets[1] || p.Policy != "treasury-spending" {
		t.Fatal("amount did not bind both grants")
	}
	other := makePlan("another", "openrouter.mpp.tempo.xyz", "private input", 750)
	if p.ResultFile == other.ResultFile || p.InputRef == other.InputRef {
		t.Fatal("different mandates share identity")
	}
}
