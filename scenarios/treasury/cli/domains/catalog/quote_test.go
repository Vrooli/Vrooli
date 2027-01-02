package catalog

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestQuote(t *testing.T) {
	const data = `{"amount":"10500000","currency":"0x20c0000000000000000000006a37da5c996874be","methodDetails":{"chainId":4217}}`
	header := `id="test", realm="openrouter.ai", method="tempo", intent="charge", expires="2099-01-01T00:00:00Z", request="` + base64.RawURLEncoding.EncodeToString([]byte(data)) + `"`
	for _, bad := range []string{"2099", "openrouter.ai", "charge", "tempo", "request"} {
		if _, ok := tempoQuote(strings.Replace(header, bad, "bad", 1), time.Now()); ok {
			t.Fatal(bad)
		}
	}
	var out strings.Builder
	calls := 0
	err := quoteOrder("10.00", "retry", "secret", transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		body, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.URL.String() != "https://openrouter.ai/api/v1/credits/purchases" || r.Header.Get("X-Api-Key") != "secret" || r.Header.Get("Authorization") != "" || r.Header.Get("Payment-Authorization") != "" || r.Header.Get("Idempotency-Key") != "retry" || string(body) != `{"credit_amount_usd":"10.00"}` {
			t.Fatal("unexpected purchase request")
		}
		h := http.Header{}
		h.Add("WWW-Authenticate", "Payment method=\"stripe\", Payment "+header)
		return &http.Response{StatusCode: 402, Header: h, Body: http.NoBody}, nil
	}), &out)
	if err != nil || calls != 1 || !strings.Contains(out.String(), "10.500000 OUSD") || strings.Contains(out.String(), "secret") {
		t.Fatal(err, out.String())
	}
}
