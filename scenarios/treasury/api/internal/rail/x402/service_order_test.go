package x402

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestServiceOrderPriceDefersOnlyTheExactStagedQuote(t *testing.T) {
	ctx := context.Background()
	gate, handle, facilitator, template := newInboundFixture(t)
	offers := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v1/proposal-preview/service-offer?offer_id=website-verification&offer_version=1" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"offer":{"id":"website-verification","version":1,"delivery":{"retrieval_hours":24},"checkout_mode":"test","operator_approval":"pending","legal":{"status":"open"},"x402_price_id":"website-verification-v1","proposed_price":{"amount_minor":100,"currency":"USD"}}}`)
	}))
	defer offers.Close()
	source, err := NewOfferDeskPriceSource(offers.URL, offers.Client())
	require.NoError(t, err)
	template.ID, template.Amount, template.AmountMinor, template.Currency = "", "", 0, ""
	template.ResourceURL = "http://127.0.0.1:12345/api/v1/service-orders"
	declare := func(input Price) (Price, error) {
		return gate.DeclareServiceOrderPrice(ctx, input, source, "website-verification", 1)
	}
	_, err = declare(template)
	require.ErrorIs(t, err, ErrInvalid, "production may never declare a staged price")
	gate.facilitator = localOnlyFixture{facilitator}
	require.NoError(t, gate.SetRuntimeMode("local-fork"))
	for name, change := range map[string]func(*Price){
		"other network":     func(p *Price) { p.Network = "eip155:1" },
		"other decimals":    func(p *Price) { p.AssetDecimals = 18 },
		"other endpoint":    func(p *Price) { p.ResourceURL = "https://outside.example/api/v1/service-orders" },
		"other operation":   func(p *Price) { p.ResourceURL += "/admit" },
		"amount override":   func(p *Price) { p.AmountMinor = 1 },
		"atomic override":   func(p *Price) { p.Amount = "1" },
		"other identity":    func(p *Price) { p.ID = "other" },
		"currency override": func(p *Price) { p.Currency = "USD" },
	} {
		t.Run(name, func(t *testing.T) {
			bad := template
			change(&bad)
			_, err := declare(bad)
			require.ErrorIs(t, err, ErrInvalid)
		})
	}
	price, err := declare(template)
	require.NoError(t, err)
	const resource = "website-verification:v1"
	require.Equal(t, "website-verification-v1", price.ID)
	require.Equal(t, "1000000", price.Amount)
	require.Equal(t, resource, price.deferredResource)
	replay, err := declare(template)
	require.NoError(t, err)
	require.Equal(t, price, replay)
	require.NoError(t, gate.CheckOrderQuote(ctx, price.ID, resource, 100, "USD"))
	require.ErrorIs(t, gate.CheckOrderQuote(ctx, price.ID, resource, 99, "USD"), ErrBindingConflict)
	require.ErrorIs(t, gate.CheckOrderQuote(ctx, price.ID, resource, 100, "EUR"), ErrBindingConflict)
	require.ErrorIs(t, gate.CheckOrderQuote(ctx, price.ID, "website-verification:v2", 100, "USD"), ErrBindingConflict)
	require.ErrorIs(t, gate.CheckOrderQuote(ctx, "price-1", resource, 1, "USD"), ErrBindingConflict, "an immediate price cannot be used as a service quote")
	challenge, err := gate.PaymentRequired(ctx, price.ID)
	require.NoError(t, err)
	payment := paymentForChallenge(t, challenge, "nonce-1")
	raw, err := base64.StdEncoding.DecodeString(payment)
	require.NoError(t, err)
	var changed map[string]any
	require.NoError(t, json.Unmarshal(raw, &changed))
	changed["resource"] = map[string]string{"url": "http://127.0.0.1:99/api/v1/service-orders"}
	rebound, err := json.Marshal(changed)
	require.NoError(t, err)
	_, err = gate.VerifyForResource(ctx, price.ID, "job", resource, "order", base64.StdEncoding.EncodeToString(rebound))
	require.ErrorIs(t, err, ErrBindingConflict)
	require.Zero(t, facilitator.verifyCalls.Load())
	_, err = gate.Admit(ctx, price.ID, payment)
	require.ErrorIs(t, err, ErrBindingConflict)
	_, err = gate.VerifyForResource(ctx, price.ID, "job", "other", "order", payment)
	require.ErrorIs(t, err, ErrBindingConflict)
	require.Zero(t, facilitator.verifyCalls.Load())
	facilitator.verifyPayer, facilitator.settlePayer = "0xABababababababababababababababababababab", "0xabababababababababababababababababababab"
	auth, err := gate.VerifyForResource(ctx, price.ID, "job", resource, "order", payment)
	require.NoError(t, err)
	require.Zero(t, facilitator.settleCalls.Load())
	_, err = gate.VerifyForResource(ctx, price.ID, "job", resource, "order", paymentForChallenge(t, challenge, "different"))
	require.ErrorIs(t, err, ErrBindingConflict)
	require.Len(t, gate.recoveryVault.(*fixtureRecoveryVault).values, 1)
	require.NoError(t, gate.SetRuntimeMode("production"))
	_, err = gate.PaymentRequired(ctx, price.ID)
	require.ErrorIs(t, err, ErrBindingConflict)
	_, err = gate.SettleAuthorization(ctx, auth.ID, "job", resource, "order")
	require.ErrorIs(t, err, ErrBindingConflict)
	_, err = gate.CancelAuthorization(ctx, auth.ID, "job", resource, "order")
	require.ErrorIs(t, err, ErrBindingConflict)
	require.Zero(t, facilitator.settleCalls.Load())
	require.NoError(t, gate.SetRuntimeMode("local-fork"))
	facilitator.transaction = "0xtruncated"
	_, err = gate.SettleAuthorization(ctx, auth.ID, "job", resource, "order")
	require.ErrorIs(t, err, ErrUnknown)
	require.Len(t, gate.recoveryVault.(*fixtureRecoveryVault).values, 1)
	var emissions int
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT COUNT(*) FROM ledger_emissions WHERE settlement_id=?`, auth.ID).Scan(&emissions))
	require.Zero(t, emissions)
	facilitator.transaction = "0x" + strings.Repeat("AB", 32)
	for range 2 {
		settled, err := gate.SettleAuthorization(ctx, auth.ID, "job", resource, "order")
		require.NoError(t, err)
		require.Equal(t, auth.Payer, settled.Payer)
		require.Equal(t, strings.ToLower(facilitator.transaction), settled.TransactionID)
	}
	require.EqualValues(t, 2, facilitator.settleCalls.Load())
	require.Empty(t, gate.recoveryVault.(*fixtureRecoveryVault).values)
	require.NoError(t, handle.QueryRowContext(ctx, `SELECT COUNT(*) FROM ledger_emissions WHERE settlement_id=? AND amount_minor=100 AND currency='USD' AND basis='derived'`, auth.ID).Scan(&emissions))
	require.Equal(t, 1, emissions)
}

func TestPaymentNonceCannotBeRewrappedOrReusedAcrossDoors(t *testing.T) {
	ctx := context.Background()
	for _, immediate := range []bool{true, false} {
		t.Run(fmt.Sprintf("immediate-first-%t", immediate), func(t *testing.T) {
			gate, handle, facilitator, price := newInboundFixture(t)
			facilitator.verifyPayer = "0xabc"
			facilitator.settlePayer = "0xabc"
			challenge, err := gate.PaymentRequired(ctx, price.ID)
			require.NoError(t, err)
			original := paymentForChallenge(t, challenge, "nonce-1")
			raw, err := base64.StdEncoding.DecodeString(original)
			require.NoError(t, err)
			var envelope map[string]any
			require.NoError(t, json.Unmarshal(raw, &envelope))
			envelope["extensions"] = map[string]any{"requestId": "another"}
			encoded, err := json.Marshal(envelope)
			require.NoError(t, err)
			rewrapped := base64.StdEncoding.EncodeToString(encoded)
			require.NotEqual(t, original, rewrapped)
			if immediate {
				_, err = gate.Admit(ctx, price.ID, original)
			} else {
				_, err = gate.VerifyForResource(ctx, price.ID, "job", "resource", "order", original)
			}
			require.NoError(t, err)
			for _, signature := range []string{rewrapped, paymentForChallenge(t, challenge, "NONCE-1")} {
				_, err = gate.Admit(ctx, price.ID, signature)
				require.ErrorIs(t, err, ErrBindingConflict)
				_, err = gate.VerifyForResource(ctx, price.ID, "another-job", "resource", "another-order", signature)
				require.ErrorIs(t, err, ErrBindingConflict)
			}
			var count int
			require.NoError(t, handle.QueryRowContext(ctx, `SELECT COUNT(*) FROM x402_payment_payload_claims`).Scan(&count))
			require.Equal(t, 2, count, "one envelope digest and one verified payer/nonce")
			if immediate {
				require.EqualValues(t, 1, facilitator.settleCalls.Load())
				require.Empty(t, gate.recoveryVault.(*fixtureRecoveryVault).values)
			} else {
				require.Zero(t, facilitator.settleCalls.Load())
				require.Len(t, gate.recoveryVault.(*fixtureRecoveryVault).values, 1)
			}
		})
	}
}

func TestImmediateX402LocalForkCannotBecomeAProductionReceipt(t *testing.T) {
	ctx := t.Context()
	gate, handle, facilitator, price := newInboundFixture(t)
	gate.facilitator = localOnlyFixture{facilitator}
	require.NoError(t, gate.SetRuntimeMode("local-fork"))
	challenge, err := gate.PaymentRequired(ctx, price.ID)
	require.NoError(t, err)
	sig := paymentForChallenge(t, challenge, "direct-local")
	admission, err := gate.Admit(ctx, price.ID, sig)
	require.NoError(t, err)
	require.Equal(t, "local-fork", admission.Mode)
	var basis string
	require.NoError(t, handle.QueryRowContext(ctx, "SELECT basis FROM ledger_emissions WHERE settlement_id=?", admission.ID).Scan(&basis))
	require.Equal(t, "derived", basis)
	require.NoError(t, gate.SetRuntimeMode("production"))
	_, err = gate.Admit(ctx, price.ID, sig)
	require.ErrorIs(t, err, ErrBindingConflict)
	require.EqualValues(t, 1, facilitator.settleCalls.Load())
}
