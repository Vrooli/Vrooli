package x402

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPaymentRejectsAmbiguousIdentityBeforeFacilitator(t *testing.T) {
	gate, _, facilitator, price := newInboundFixture(t)
	challenge, err := gate.PaymentRequired(t.Context(), price.ID)
	require.NoError(t, err)
	encoded := paymentForChallenge(t, challenge, "test")
	data, err := base64.StdEncoding.DecodeString(encoded)
	require.NoError(t, err)
	for name, edit := range map[string][2]string{
		"duplicate amount":   {`"amount":`, `"amount":"1","amount":`},
		"case alias nonce":   {`"nonce":`, `"Nonce":"changed","nonce":`},
		"escaped duplicate":  {`"nonce":`, `"n\u006fnce":"changed","nonce":`},
		"fractional timeout": {`"maxTimeoutSeconds":300`, `"maxTimeoutSeconds":300.0000000000000001`},
		"extra object":       {`"x402Version":2`, `"x402Version":1,"x402Version":2`},
	} {
		t.Run(name, func(t *testing.T) {
			text := strings.Replace(string(data), edit[0], edit[1], 1)
			require.NotEqual(t, string(data), text)
			_, err := gate.Admit(t.Context(), price.ID, base64.StdEncoding.EncodeToString([]byte(text)))
			require.ErrorIs(t, err, ErrInvalid)
		})
	}
	require.Zero(t, facilitator.verifyCalls.Load())
	require.Zero(t, facilitator.settleCalls.Load())
}

func TestResourceIncompleteFacilitatorSettlementRetainsRecovery(t *testing.T) {
	gate, _, _, price := newInboundFixture(t)
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/verify" {
			fmt.Fprint(w, `{"isValid":true,"payer":"fixture-payer"}`)
			return
		}
		calls++
		switch calls {
		case 1:
			fmt.Fprint(w, `{"status":"processing"}`)
		case 2:
			fmt.Fprint(w, `{"success":false,"success":true,"payer":"fixture-payer","network":"eip155:8453","transaction":"untrusted"}`)
		case 3:
			fmt.Fprint(w, `{"success":true,"payer":"fixture-payer","network":"eip155:8453","transaction":"confirmed"}`)
		default:
			fmt.Fprintf(w, `{"success":true,"payer":"fixture-payer","network":"eip155:8453","transaction":"0x%s"}`, strings.Repeat("a", 64))
		}
	}))
	defer server.Close()
	adapter, err := NewHTTPFacilitator(server.URL, server.Client())
	require.NoError(t, err)
	gate.facilitator = adapter
	challenge, err := gate.PaymentRequired(t.Context(), price.ID)
	require.NoError(t, err)
	verification, err := gate.VerifyForResource(t.Context(), price.ID, "job", "resource", "order", paymentForChallenge(t, challenge, "settlement"))
	require.NoError(t, err)
	// Missing, ambiguous and non-hash receipts all keep the original hold.
	for range 3 {
		outcome, err := gate.SettleAuthorization(t.Context(), verification.ID, "job", "resource", "order")
		require.ErrorIs(t, err, ErrUnknown)
		require.Equal(t, "unknown", outcome.Status)
		require.Len(t, gate.recoveryVault.(*fixtureRecoveryVault).values, 1)
	}
	outcome, err := gate.SettleAuthorization(t.Context(), verification.ID, "job", "resource", "order")
	require.NoError(t, err)
	require.Equal(t, "0x"+strings.Repeat("a", 64), outcome.TransactionID)
	require.Empty(t, gate.recoveryVault.(*fixtureRecoveryVault).values)
}

func TestHTTPFacilitatorPreservesLargeNumbers(t *testing.T) {
	body := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		body <- string(data)
		fmt.Fprint(w, `{"isValid":true,"payer":"verified"}`)
	}))
	defer server.Close()
	adapter, err := NewHTTPFacilitator(server.URL, server.Client())
	require.NoError(t, err)
	_, err = adapter.Verify(t.Context(), json.RawMessage(`{"identifier":9007199254740993}`), json.RawMessage(`{"amount":"100"}`))
	require.NoError(t, err)
	require.Contains(t, <-body, `"identifier":9007199254740993`)
}
