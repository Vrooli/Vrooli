package openrouter

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"treasury/internal/rail"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func challenge(amount string) string {
	data := `{"currency":"` + ousd + `","amount":"` + amount + `","methodDetails":{"chainId":4217}}`
	return `Payment id="abc", realm="openrouter.ai", method="tempo", intent="charge", expires="2099-01-01T00:00:00Z", request="` + base64.RawURLEncoding.EncodeToString([]byte(data)) + `"`
}
func TestPurchase(t *testing.T) {
	for _, mode := range []string{"processing", "credited", "failed", "over", "unauthorized", "uncertain", "wrong-total"} {
		t.Run(mode, func(t *testing.T) {
			a := New("", time.Now)
			calls, signs := 0, 0
			var order string
			a.sign = func(ctx context.Context, h string) string {
				signs++
				if h != challenge("10500000") {
					t.Fatal("wrong challenge")
				}
				return "Payment test"
			}
			a.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
				calls++
				res := &http.Response{Header: http.Header{}, Body: http.NoBody}
				if r.Header.Get("X-Api-Key") != "secret" || r.Header.Get("Authorization") != "" {
					t.Fatal("missing key")
				}
				if calls < 3 {
					body, _ := io.ReadAll(r.Body)
					if r.GetBody != nil || string(body) != payload || r.Method != "POST" || r.URL.String() != endpoint {
						t.Fatal("incorrect order")
					}
					if calls == 1 {
						order = r.Header.Get("Idempotency-Key")
						if order == "" || r.Header.Get("Payment-Authorization") != "" {
							t.Fatal("unexpected paid request")
						}
						amount := "10500000"
						if mode == "over" {
							amount = "10500001"
						}
						res.StatusCode = 402
						res.Header.Set("WWW-Authenticate", challenge(amount))
					} else {
						if r.Header.Get("Idempotency-Key") != order || r.Header.Get("Payment-Authorization") != "Payment test" {
							t.Fatal("incorrect replay")
						}
						res.StatusCode = 202
						if mode == "uncertain" {
							res.StatusCode = 503
						}
						res.Header.Set("Location", "/api/v1/credits/purchases/pi_123")
					}
				} else {
					if r.Method != "GET" || r.URL.String() != endpoint+"/pi_123" || r.Header.Get("Payment-Authorization") != "" {
						t.Fatal("unsafe reconciliation")
					}
					state, total := mode, "10.50"
					if mode == "wrong-total" {
						state, total = "credited", "10.51"
					}
					res.StatusCode = 200
					res.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"data":{"id":"pi_123","status":%q,"credit_amount_usd":"10.00","total_charged_usd":%q,"platform_fee_usd":"0.50","network":"tempo","protocol":"mpp"}}`, state, total)))
				}
				if mode == "uncertain" && calls == 2 {
					res.Header.Del("Location")
					res.Body = io.NopCloser(strings.NewReader(`{"error":{"metadata":{"purchase_id":"pi_123"}}}`))
				}
				return res, nil
			})
			c := rail.SettleCommand{SettlementID: "s", AuthorizationID: "a", MandateReference: "m", InstrumentID: "i", IdempotencyKey: "k", Counterparty: "openrouter.ai", AmountMinor: 1050, Currency: "USD", Credential: "secret"}
			if mode == "unauthorized" {
				c.MandateReference = ""
			}
			result, err := a.Settle(t.Context(), c)
			if mode == "unauthorized" {
				if err == nil || calls != 0 || signs != 0 {
					t.Fatal("missing authority accepted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if mode == "over" {
				if calls != 1 || signs != 0 || result.Outcome != rail.OutcomeFailed {
					t.Fatal(result)
				}
				return
			}
			expected := rail.OutcomeUnknown
			if mode == "credited" {
				expected = rail.OutcomeSettled
			}
			if result.Outcome != expected || result.ExternalID != "pi_123" || strings.Contains(fmt.Sprint(result), "secret") {
				t.Fatal(result)
			}
			_, err = a.QueryOutcome(t.Context(), rail.Query{ExternalID: result.ExternalID, Counterparty: c.Counterparty, Credential: c.Credential})
			if err != nil || calls != 4 || signs != 1 {
				t.Fatal("reconciliation attempted payment")
			}
		})
	}
}

func TestWalletBridge(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "mock")
	script := `#!/bin/sh
for url do :; done
case "$*" in *secret*) exit 1;; esac
body='{"credit_amount_usd":"10.00"}'
curl -sS -D - -d "$body" "$url" | grep -qi 'www-authenticate: Payment id="abc"' || exit 2
curl -sS -d "$body" -H 'Authorization: Payment test' "$url"
`
	if err := os.WriteFile(binary, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if got := wallet(t.Context(), binary, challenge("10500000")); got != "Payment test" {
		t.Fatal("missing credential")
	}
}

func TestPreviewNeverSigns(t *testing.T) {
	a := New("", time.Now)
	a.sign = func(context.Context, string) string { t.Fatal("preview attempted to sign"); return "" }
	const id = "7f834a0b-82da-4a6a-85dd-cac5967fe185"
	calls := 0
	a.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Payment-Authorization") != "" || r.Header.Get("Idempotency-Key") != id || r.Header.Get("X-Api-Key") != "secret" || r.Header.Get("Authorization") != "" {
			t.Fatal("invalid preview")
		}
		h := http.Header{}
		h.Set("WWW-Authenticate", challenge("10500000"))
		return &http.Response{StatusCode: 402, Header: h, Body: http.NoBody}, nil
	})
	if err := a.preview(t.Context(), id, "secret"); err != nil || calls != 1 {
		t.Fatal(err, calls)
	}
}
