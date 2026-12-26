package x402

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	gethcrypto "github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
	"github.com/stretchr/testify/require"
	"github.com/vrooli/vrooli/scenarios/treasury/x402order"
)

type hostedTransport func(*http.Request) (*http.Response, error)

func (f hostedTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Both authorizations expire in January 2000, before Base existed.
// The disposable signer has no funds, persistence or RPC peer.
func signHostedQuote(t *testing.T, challenge string, price Price) (payer, payment, zero, altered string) {
	t.Helper()
	key, err := gethcrypto.GenerateKey()
	require.NoError(t, err)
	payer = strings.ToLower(gethcrypto.PubkeyToAddress(key.PublicKey).Hex())
	client := Adapter{signer: cf4MemorySigner{key: key}, now: hostedFixtureClock}
	credential := Credential{Account: payer, Networks: []string{price.Network}, Assets: map[string]AssetPolicy{
		price.Asset: {Decimals: 6, Currency: "USD"},
	}}
	header := make(http.Header)
	header.Set(paymentRequiredHeader, challenge)
	quote, err := decodePaymentRequired(&http.Response{Header: header})
	require.NoError(t, err)
	_, _, _, err = selectRequirement(quote, credential, price.ResourceURL, 99, "USD")
	require.Error(t, err)
	raw, selected, _, err := selectRequirement(quote, credential, price.ResourceURL, 100, "USD")
	require.NoError(t, err)
	require.Equal(t, uint64(300), selected.MaxTimeoutSeconds)
	payment, err = client.signPayload(t.Context(), credential, quote, raw, selected, "order")
	require.NoError(t, err)
	// Sign a zero-value counteroffer, keeping both atomic amounts consistent.
	selected.Amount = "0"
	raw, err = json.Marshal(selected)
	require.NoError(t, err)
	zero, err = client.signPayload(t.Context(), credential, quote, raw, selected, "zero")
	require.NoError(t, err)
	data, err := base64.StdEncoding.DecodeString(zero)
	require.NoError(t, err)
	require.Equal(t, payer, recoverHostedPayer(data, hostedFixtureClock()))
	require.Empty(t, recoverHostedPayer(data, hostedFixtureClock().Add(5*time.Minute)))
	// Raising both amounts now matches the offer but breaks the signature.
	changed := strings.NewReplacer(
		`"amount":"0"`, `"amount":"1000000"`,
		`"value":"0"`, `"value":"1000000"`,
	).Replace(string(data))
	altered = base64.StdEncoding.EncodeToString([]byte(changed))
	return
}

func hostedFixtureClock() time.Time { return time.Unix(946684800, 0).UTC() }

// Independently reconstruct the token's typed data from the wire, using the
// same domain and type declaration as the Base fork's test facilitator.
func recoverHostedPayer(raw []byte, now time.Time) string {
	var envelope struct {
		Payload struct {
			Authorization map[string]any
			Signature     string
		}
	}
	if json.Unmarshal(raw, &envelope) != nil {
		return ""
	}
	auth := envelope.Payload.Authorization
	typed, _, sig, err := cf4Authorization(auth, envelope.Payload.Signature)
	if err != nil {
		return ""
	}
	after, _ := auth["validAfter"].(string)
	before, _ := auth["validBefore"].(string)
	start, e1 := strconv.ParseInt(after, 10, 64)
	end, e2 := strconv.ParseInt(before, 10, 64)
	if e1 != nil || e2 != nil || start >= now.Unix() || end <= now.Unix() || end > now.Unix()+300 {
		return ""
	}
	digest, _, err := apitypes.TypedDataAndHash(typed)
	if err != nil {
		return ""
	}
	pub, err := gethcrypto.SigToPub(digest, sig)
	from, _ := auth["from"].(string)
	if err != nil || !strings.EqualFold(gethcrypto.PubkeyToAddress(*pub).Hex(), from) {
		return ""
	}
	return from
}

// No network outside the disposable Offer Desk stub. The actual facilitator
// client decodes all three protocol responses, including its support probe.
func TestApprovedHostedVerification(t *testing.T) {
	ctx := t.Context()
	gate, db, _, price := newInboundFixture(t)
	gate.now = hostedFixtureClock
	state := "test"
	seller := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"offer":{"id":"website-verification","version":1,"delivery":{"retrieval_hours":24},"checkout_mode":%q,"operator_approval":"approved","legal":{"status":"pass"},"x402_price_id":"website-verification-v1","proposed_price":{"amount_minor":100,"currency":"USD"}}}`, state)
	}))
	defer seller.Close()
	source, err := NewOfferDeskPriceSource(seller.URL, seller.Client())
	require.NoError(t, err)
	price.ID, price.Amount, price.AmountMinor, price.Currency = "", "", 0, ""
	price.ResourceURL = "https://seller.example" + x402order.OrdersPath
	price.Asset = x402order.BaseUSDC
	version, verifies, settlements := 1, 0, 0
	transport := hostedTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "https://facilitator.example", "https://"+r.Host)
		var response string
		switch r.Method + " " + r.URL.Path {
		case "GET /v2/supported":
			response = fmt.Sprintf(`{"kinds":[{"x402Version":%d,"scheme":"exact","network":"eip155:8453"}]}`, version)
		case "POST /v2/verify", "POST /v2/settle":
			var input struct{ PaymentPayload, PaymentRequirements json.RawMessage }
			require.NoError(t, json.NewDecoder(r.Body).Decode(&input))
			want, err := priceRequirement(price)
			require.NoError(t, err)
			require.True(t, jsonEqual(want, input.PaymentRequirements))
			payer := recoverHostedPayer(input.PaymentPayload, gate.now())
			if r.URL.Path == "/v2/verify" {
				verifies++
				response = `{"isValid":false,"invalidReason":"invalid_signature"}`
				if payer != "" {
					response = fmt.Sprintf(`{"isValid":true,"payer":%q}`, payer)
				}
			} else {
				require.NotEmpty(t, payer)
				settlements++
				response = fmt.Sprintf(`{"success":true,"payer":%q,"transaction":"0x%s","network":"eip155:8453","amount":"1000000"}`, payer, strings.Repeat("b", 64))
			}
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(response))}, nil
	})
	gate.facilitator, err = NewHTTPFacilitator("https://facilitator.example/v2", &http.Client{Transport: transport})
	require.NoError(t, err)
	declare := func() (Price, error) {
		return gate.DeclareServiceOrderPrice(ctx, price, source, "website-verification", 1)
	}
	_, err = declare()
	require.Error(t, err, "test quote")
	state = "production"
	_, err = declare()
	require.Error(t, err, "unsupported facilitator")
	version = 2
	price, err = declare()
	require.NoError(t, err)
	const resource = "website-verification:v1"
	require.NoError(t, gate.CheckOrderQuote(ctx, price.ID, resource, 100, "USD"))
	challenge, err := gate.PaymentRequired(ctx, price.ID)
	require.NoError(t, err)
	require.NoError(t, x402order.ValidateHostedChallenge(challenge, 100, "USD", price.ResourceURL))
	require.Error(t, x402order.ValidateChallenge(challenge, 100, "USD"))
	payer, payment, zero, altered := signHostedQuote(t, challenge, price)
	_, err = gate.VerifyForResource(ctx, price.ID, "job", resource, "order", zero)
	require.ErrorIs(t, err, ErrInvalid)
	require.Zero(t, verifies)
	_, err = gate.VerifyForResource(ctx, price.ID, "job", resource, "order", altered)
	require.ErrorIs(t, err, ErrInvalid)
	require.Equal(t, 1, verifies)
	require.Empty(t, gate.recoveryVault.(*fixtureRecoveryVault).values)
	auth, err := gate.VerifyForResource(ctx, price.ID, "job", resource, "order", payment)
	require.NoError(t, err)
	require.Equal(t, payer, auth.Payer)
	require.Equal(t, "production", auth.Mode)
	again, err := gate.VerifyForResource(ctx, price.ID, "job", resource, "order", payment)
	require.NoError(t, err)
	require.Equal(t, auth.ID, again.ID)
	_, err = gate.VerifyForResource(ctx, price.ID, "job", resource, "other", payment)
	require.ErrorIs(t, err, ErrBindingConflict)
	require.Zero(t, settlements)
	for range 2 {
		settlement, err := gate.SettleAuthorization(ctx, auth.ID, "job", resource, "order")
		require.NoError(t, err)
		require.Equal(t, "settled", settlement.Status)
	}
	require.Equal(t, 2, verifies)
	require.Equal(t, 1, settlements)
	var postings int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT count(*) FROM ledger_emissions WHERE settlement_id=? AND amount_minor=100 AND currency='USD' AND basis='authoritative'`, auth.ID).Scan(&postings))
	require.Equal(t, 1, postings)
}
