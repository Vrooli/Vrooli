package catalog

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPurchaseRead(t *testing.T) {
	for _, state := range []string{"credited", "processing", "awaiting_payment", "failed", "unexpected", "redirect", "mismatch"} {
		calls := 0
		var out strings.Builder
		err := checkPurchase("pi_123", "secret", transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "GET" || r.URL.String() != "https://openrouter.ai/api/v1/credits/purchases/pi_123" || r.Header.Get("X-Api-Key") != "secret" || r.Header.Get("Authorization") != "" {
				t.Fatal("unexpected request")
			}
			code, id := 200, "pi_123"
			if state == "redirect" {
				code = 302
			}
			if state == "mismatch" {
				id = "pi_other"
			}
			body := fmt.Sprintf(`{"data":{"id":%q,"status":%q,"credit_amount_usd":"10.00","platform_fee_usd":"0.50","total_charged_usd":"10.50"}}`, id, state)
			if state == "mismatch" {
				body = strings.Replace(body, state, "credited", 1)
			}
			return &http.Response{StatusCode: code, Header: http.Header{"Location": {"https://example.org"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
		}), &out)
		if calls != 1 || (err == nil) != (state == "credited") || strings.Contains(out.String()+fmt.Sprint(err), "secret") || strings.Contains(out.String(), "10.50") != (state == "credited") {
			t.Fatal(state, err, out.String())
		}
	}
}
