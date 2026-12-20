package mpp

import (
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"
	"treasury/internal/rail"
	"treasury/internal/rail/tempopay"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func command() rail.SettleCommand {
	return rail.SettleCommand{SettlementID: "settlement", AuthorizationID: "authorization", MandateReference: "mandate", InstrumentID: "mpp-" + Digest("mandate", OpenRouter, "private input"), IdempotencyKey: "idempotency", AmountMinor: 750, Currency: Currency, Counterparty: OpenRouter, Credential: "private input"}
}
func testAdapter(t *testing.T) *Adapter {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	a, err := New("/bin/true", dir, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	return a
}
func TestPayment(t *testing.T) {
	for _, mode := range []string{"success", "rejected", "over", "under", "fee", "recipient", "currency", "input", "ambiguous", "body-lost", "missing-receipt", "interrupted"} {
		t.Run(mode, func(t *testing.T) {
			a := testAdapter(t)
			c := command()
			calls, signs := 0, 0
			encode := base64.RawURLEncoding.EncodeToString
			tx := "0x" + strings.Repeat("a", 64)
			a.sign = func(ctx context.Context, h, limit string) string {
				signs++
				if limit != "0.000750" || !strings.HasPrefix(h, "Payment ") {
					t.Fatal(limit)
				}
				if mode == "interrupted" {
					return ""
				}
				return "Payment signed"
			}
			a.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
				calls++
				raw, _ := io.ReadAll(r.Body)
				if r.URL.String() != "https://"+OpenRouter+"/v1/chat/completions" || !strings.Contains(string(raw), "private input") || r.GetBody != nil {
					t.Fatal("unexpected request")
				}
				res := &http.Response{Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"result":"private response"}`)), StatusCode: 402}
				if calls == 1 {
					if r.Header.Get("Authorization") != "" {
						t.Fatal("early credential")
					}
					request := fmt.Sprintf(`{"amount":"750","currency":"%s","recipient":"%s","methodDetails":{"chainId":4217,"feePayer":true,"machineTokenEnabled":true}}`, tempopay.OUSD, recipient)
					switch mode {
					case "over":
						request = strings.Replace(request, "750", "751", 1)
					case "under":
						request = strings.Replace(request, "750", "749", 1)
					case "fee":
						request = strings.Replace(request, "true", "false", 1)
					case "recipient":
						request = strings.Replace(request, recipient, "other", 1)
					case "rejected":
						res.StatusCode = 401
					}
					res.Header.Set("WWW-Authenticate", fmt.Sprintf(`Payment id="offer", realm="%s", method="tempo", intent="charge", request="%s", expires="2099-01-01T00:00:00Z"`, OpenRouter, encode([]byte(request))))
					return res, nil
				}
				if calls != 2 || r.Header.Get("Authorization") != "Payment signed" {
					t.Fatal("replayed or unsigned")
				}
				if mode == "ambiguous" {
					return nil, io.EOF
				}
				res.StatusCode = 200
				if mode == "body-lost" {
					res.StatusCode = 502
				}
				receipt := fmt.Sprintf(`{"method":"tempo","status":"success","timestamp":"%s","reference":"%s","fundingCurrency":"%s"}`, time.Now().UTC().Format(time.RFC3339), tx, tempopay.OUSD)
				if mode != "missing-receipt" {
					res.Header.Set("Payment-Receipt", encode([]byte(receipt)))
				}
				return res, nil
			})
			if mode == "currency" {
				c.Currency = "USD"
			}
			if mode == "input" {
				c.Credential = "changed"
			}
			result, err := a.Settle(t.Context(), c)
			switch mode {
			case "currency", "input":
				if err == nil || calls != 0 || signs != 0 {
					t.Fatal("invalid input reached provider")
				}
				return
			case "over", "under", "recipient", "fee", "rejected":
				if err != nil || result.Outcome != rail.OutcomeFailed || signs != 0 || calls != 1 {
					t.Fatal(result, err)
				}
				return
			case "success", "body-lost":
				if err != nil || result.Outcome != rail.OutcomeSettled || result.ExternalID != tx || strings.Contains(fmt.Sprint(result), "private") {
					t.Fatal(result, err)
				}
			default:
				if err != nil || result.Outcome != rail.OutcomeUnknown {
					t.Fatal(result, err)
				}
			}
			before := calls
			again, _ := a.Settle(t.Context(), c)
			query := rail.Query{Currency: c.Currency, AmountMinor: c.AmountMinor, AuthorizationID: c.AuthorizationID, MandateReference: c.MandateReference, Counterparty: c.Counterparty, Credential: c.Credential, SettlementID: c.SettlementID, InstrumentID: c.InstrumentID}
			recovered, _ := a.QueryOutcome(t.Context(), query)
			if again.Outcome != rail.OutcomeUnknown || recovered.Outcome != result.Outcome || calls != before || signs != 1 {
				t.Fatal("replay", mode, recovered)
			}
			query.ExternalID = tx
			body := a.PrivateResponse(t.Context(), query)
			if (mode == "success") != (body == `{"result":"private response"}`) || calls != before || signs != 1 {
				t.Fatalf("private delivery mismatch %s", mode)
			}
			query.ExternalID = "another"
			if a.PrivateResponse(t.Context(), query) != "" {
				t.Fatal("cross-payment read")
			}
			query.ExternalID = tx
			query.AmountMinor++
			if a.PrivateResponse(t.Context(), query) != "" {
				t.Fatal("wrong amount read")
			}
			if bad, _ := a.QueryOutcome(t.Context(), query); bad.Outcome != rail.OutcomeUnknown {
				t.Fatal("receipt reused at another amount")
			}
			info, err := os.Stat(a.path(c.SettlementID))
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("unprotected result")
			}
		})
	}
}

// This test has no signing path. Only the unpaid first request is sent.
func TestLiveUnsignedOffers(t *testing.T) {
	if os.Getenv("TREASURY_TEST_UNSIGNED_MPP") != "1" {
		t.Skip("opt in to two public quote probes")
	}
	for _, q := range []struct{ party, input, amount string }{{OpenRouter, "Reply OK", "750"}, {Firecrawl, "https://example.com", "2000"}} {
		a := testAdapter(t)
		endpoint, body, err := request(q.party, q.input)
		if err != nil {
			t.Fatal(err)
		}
		res, err := a.post(t.Context(), endpoint, body, "")
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 402 || tempopay.SelectCharge(res.Header, time.Now(), q.party, q.amount, recipient) == "" {
			t.Errorf("%s offer mismatch HTTP %d", q.party, res.StatusCode)
		}
	}
}

func TestRequestIdentity(t *testing.T) {
	if Digest("mandate", OpenRouter, "private input") != "88af34dc9b99976b0b284144c269e94df5d8658c4c556fbc427adac90c83c9a0" {
		t.Fatal("request digest differs from CLI contract")
	}
}
