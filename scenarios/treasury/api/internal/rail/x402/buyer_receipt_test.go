package x402

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"treasury/internal/baseusdc"
	"treasury/internal/rail"
)

func TestBuyerUndisputedRefusalOnlyReleasesAnUnsentTransfer(t *testing.T) {
	payer := "0x" + strings.Repeat("1", 40)
	tx := "0x" + strings.Repeat("a", 64)
	want := requirement{Network: "eip155:8453", Amount: "10000"}
	success := fmt.Sprintf(`{"success":true,"payer":%q,"network":"eip155:8453","transaction":%q,"amount":"10000"}`, payer, tx)
	refusal := `{"success":false,"errorReason":"insufficient_funds","transaction":"","network":"eip155:8453"}`
	pending := fmt.Sprintf(`{"success":false,"errorReason":"settlement_pending","transaction":%q,"network":"eip155:8453"}`, tx)
	for _, tc := range []struct {
		name    string
		status  int
		raw     string
		outcome rail.Outcome
		known   bool
	}{
		{"settled", 200, success, rail.OutcomeSettled, false},
		{"refused before broadcast", 402, refusal, rail.OutcomeFailed, false},
		{"wrong HTTP status", 403, refusal, rail.OutcomeUnknown, false},
		{"misleading success status", 200, refusal, rail.OutcomeUnknown, false},
		{"broadcast pending", 402, pending, rail.OutcomeUnknown, true},
		{"broadcast interrupted", 503, pending, rail.OutcomeUnknown, true},
		{"success alongside error", 409, success, rail.OutcomeUnknown, true},
		{"contradictory success", 200, strings.Replace(success, `"success":true`, `"success":true,"errorReason":"insufficient_funds"`, 1), rail.OutcomeUnknown, true},
		{"wrong amount", 200, strings.Replace(success, "10000", "9999", 1), rail.OutcomeUnknown, true},
		{"duplicate key", 200, strings.Replace(success, `"success":true`, `"success":false,"success":true`, 1), rail.OutcomeUnknown, false},
		{"duplicate header", 200, success, rail.OutcomeUnknown, false},
		{"missing receipt", 402, "", rail.OutcomeUnknown, false},
		{"invalid transaction hash", 200, strings.Replace(success, tx, "0xabc", 1), rail.OutcomeUnknown, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := &http.Response{StatusCode: tc.status, Header: make(http.Header)}
			if tc.raw != "" {
				response.Header.Add(paymentResponseHeader, base64.StdEncoding.EncodeToString([]byte(tc.raw)))
			}
			if tc.name == "duplicate header" {
				response.Header.Add(paymentResponseHeader, response.Header.Get(paymentResponseHeader))
			}
			settled, unconfirmed, _ := confirmPaidResponse(response, "synthetic", want, payer)
			if tc.outcome == rail.OutcomeSettled {
				require.Nil(t, unconfirmed)
				require.Equal(t, tx, settled.Transaction)
				return
			}
			require.NotNil(t, unconfirmed)
			require.Equal(t, tc.outcome, unconfirmed.Outcome)
			require.Equal(t, tc.known, unconfirmed.BroadcastHash != "")
			require.NotEqual(t, "synthetic", unconfirmed.ReceiptReference)
		})
	}
}

type localBuyerProof struct {
	check func(baseusdc.ExactAuthorization)
}

func (localBuyerProof) LocalOnly() bool { return true }
func (p localBuyerProof) VerifyExactAuthorization(_ context.Context, want baseusdc.ExactAuthorization) error {
	p.check(want)
	return nil
}

func TestBuyerBroadcastBlocksPaidRetryAndBindsIdentifier(t *testing.T) {
	var calls atomic.Int32
	var endpoint string
	tx := "0x" + strings.Repeat("c", 64)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get(paymentSignatureHeader) == "" {
			raw, _ := base64.StdEncoding.DecodeString(paymentRequiredValue(t, endpoint, "10000"))
			raw = []byte(strings.Replace(string(raw), `"extensions":{}`, `"extensions":{"payment-identifier":{"info":{"required":true},"schema":{"type":"object"}}}`, 1))
			w.Header().Set(paymentRequiredHeader, base64.StdEncoding.EncodeToString(raw))
			w.WriteHeader(402)
			return
		}
		res := fmt.Sprintf(`{"success":false,"transaction":%q,"network":"eip155:8453","errorReason":"settlement_pending"}`, tx)
		w.Header().Set(paymentResponseHeader, base64.StdEncoding.EncodeToString([]byte(res)))
		w.WriteHeader(402)
	}))
	defer server.Close()
	endpoint = server.URL + "/test"
	signer := &fixtureSigner{}
	adapter, err := New(server.Client(), signer)
	require.NoError(t, err)
	cmd := command(t, endpoint, 1)
	var protected string
	cmd.RecordRecoveryInput = func(_ context.Context, _, payload string) error { protected = payload; return nil }
	first, err := adapter.Settle(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, rail.OutcomeUnknown, first.Outcome)
	require.Equal(t, tx, first.BroadcastHash)
	require.Equal(t, paymentDigest(protected), first.ReceiptReference)
	raw, _ := base64.StdEncoding.DecodeString(protected)
	var signed struct {
		Extensions map[string]struct {
			Info struct {
				ID       string
				Required bool
			}
		}
		Payload struct{ Authorization struct{ Nonce string } }
	}
	require.NoError(t, json.Unmarshal(raw, &signed))
	identifier := signed.Extensions["payment-identifier"].Info
	require.True(t, identifier.Required)
	require.Regexp(t, `^pay_[0-9a-f]{64}$`, identifier.ID)
	q := rail.Query{AmountMinor: cmd.AmountMinor, Currency: cmd.Currency, IdempotencyKey: cmd.IdempotencyKey, Counterparty: cmd.Counterparty,
		Credential: cmd.Credential, ExternalID: first.ExternalID, ReceiptReference: protected, BroadcastHash: tx}
	pending, err := adapter.QueryOutcome(t.Context(), q)
	require.NoError(t, err)
	require.Equal(t, rail.OutcomeUnknown, pending.Outcome)
	require.Equal(t, tx, pending.BroadcastHash)
	require.Error(t, adapter.SetLocalBroadcastVerifier(localBuyerProof{func(baseusdc.ExactAuthorization) { t.Fatal("production adapter cannot use a fork verifier") }}))
	adapter.UseLocalFork()
	require.NoError(t, adapter.SetLocalBroadcastVerifier(localBuyerProof{func(want baseusdc.ExactAuthorization) {
		require.Equal(t, signed.Payload.Authorization.Nonce, want.Nonce)
		require.Equal(t, tx, want.TransactionHash)
		require.Equal(t, "10000", want.AtomicAmount)
	}}))
	confirmed, err := adapter.QueryOutcome(t.Context(), q)
	require.NoError(t, err)
	require.Equal(t, rail.OutcomeSettled, confirmed.Outcome)
	require.Equal(t, tx, confirmed.ExternalID)
	require.EqualValues(t, 2, calls.Load())
	require.EqualValues(t, 1, signer.calls.Load())
}

func TestBuyerRejectsAmbiguousPriceAndUnknownPaymentFlowBeforeSigning(t *testing.T) {
	for _, change := range []string{"header", "amount", "flow", "identifier", "extension", "trailing"} {
		t.Run(change, func(t *testing.T) {
			var endpoint string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get(paymentSignatureHeader) != "" {
					t.Error("unexpected signed request")
				}
				raw, _ := base64.StdEncoding.DecodeString(paymentRequiredValue(t, endpoint, "10000"))
				body := string(raw)
				switch change {
				case "header":
					w.Header().Add(paymentRequiredHeader, base64.StdEncoding.EncodeToString(raw))
				case "amount":
					body = strings.Replace(body, `"amount":"10000"`, `"amount":"1000000","amount":"10000"`, 1)
				case "flow":
					body = strings.Replace(body, `"assetTransferMethod"`, `"paymentFlow":"upfront","assetTransferMethod"`, 1)
				case "identifier":
					body = strings.Replace(body, `"extensions":{}`, `"extensions":{"payment-identifier":{"info":{"required":true,"id":"provider-supplied"}}}`, 1)
				case "extension":
					body = strings.Replace(body, `"extensions":{}`, `"extensions":{"other":{"info":{"required":true}}}`, 1)
				case "trailing":
					body += "{}"
				}
				w.Header().Add(paymentRequiredHeader, base64.StdEncoding.EncodeToString([]byte(body)))
				w.WriteHeader(402)
			}))
			defer server.Close()
			endpoint = server.URL + "/test"
			signer := &fixtureSigner{}
			adapter, err := New(server.Client(), signer)
			require.NoError(t, err)
			out, err := adapter.Settle(t.Context(), command(t, endpoint, 1))
			require.NoError(t, err)
			require.Equal(t, rail.OutcomeFailed, out.Outcome)
			require.Zero(t, signer.calls.Load())
		})
	}
}

// The general Treasury rail negotiates GET resources. Connecting it to a
// private, body-bound LPBS order must not turn GET into a purchase, even
// with an instrument that otherwise permits the synthetic asset.
func TestBuyerRejectsOrderEndpointBeforeSigning(t *testing.T) {
	port := os.Getenv("VROOLI_X402_GET_LPBS_PORT")
	if port == "" {
		t.Skip("LPBS isolated journey supplies a dedicated numeric loopback port")
	}
	n, err := strconv.ParseUint(port, 10, 16)
	require.NoError(t, err)
	require.Positive(t, n)
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/api/v1/service-orders", n)
	signer := &fixtureSigner{}
	adapter, err := New(&http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}, signer)
	require.NoError(t, err)
	adapter.UseLocalFork()
	cmd := command(t, endpoint, 100)
	cmd.RecordRecoveryInput = func(context.Context, string, string) error {
		t.Fatal("unsigned GET cannot result in recovery material")
		return nil
	}
	out, err := adapter.Settle(t.Context(), cmd)
	require.NoError(t, err)
	require.Equal(t, rail.OutcomeFailed, out.Outcome)
	require.Equal(t, "x402_price_required", out.Basis)
	require.Contains(t, out.Detail, "HTTP 405")
	require.Zero(t, signer.calls.Load())
}
