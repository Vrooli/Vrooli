package x402

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/sha3"

	"treasury/internal/baseusdc"
)

func TestStagedPendingBroadcastOnlyReconcilesKnownFinalizedAuthorization(t *testing.T) {
	ctx := t.Context()
	gate, db, _, template := newInboundFixture(t)
	payer := "0x" + strings.Repeat("ab", 20)
	tx := "0x" + strings.Repeat("ab", 32)
	var calls, reads atomic.Int32
	facilitator := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/verify":
			fmt.Fprintf(w, `{"isValid":true,"payer":%q}`, payer)
		case "/settle":
			calls.Add(1)
			fmt.Fprintf(w, `{"success":false,"errorReason":"settlement_pending","transaction":%q,"network":"eip155:8453"}`, tx)
		default:
			t.Errorf("unexpected facilitator operation")
		}
	}))
	defer facilitator.Close()
	var err error
	gate.facilitator, err = NewHTTPFacilitator(facilitator.URL, facilitator.Client())
	require.NoError(t, err)
	require.NoError(t, gate.SetRuntimeMode("local-fork"))
	template.ID = "website-verification-v1"
	template.ResourceURL = "http://127.0.0.1:8100/api/v1/service-orders"
	template.Asset = baseusdc.USDCAddress
	template.deferredResource = "website-verification:v1"
	price, err := gate.Declare(ctx, template)
	require.NoError(t, err)
	challenge, err := gate.PaymentRequired(ctx, price.ID)
	require.NoError(t, err)
	header := paymentForChallenge(t, challenge, "await-finality")
	payment, err := decodeInboundPayment(header, price)
	require.NoError(t, err)
	admission, err := gate.VerifyForResource(ctx, price.ID, "job", price.deferredResource, "order", header)
	require.NoError(t, err)
	settle := func() (Admission, error) {
		return gate.SettleAuthorization(ctx, admission.ID, "job", price.deferredResource, "order")
	}
	pending := func() {
		result, err := settle()
		require.ErrorIs(t, err, ErrUnknown)
		require.Equal(t, tx, result.TransactionID)
		require.Equal(t, settlementPending, result.Detail)
		require.NotEmpty(t, result.RecoveryReference)
		require.EqualValues(t, 1, calls.Load())
		var count int
		require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ledger_emissions").Scan(&count))
		require.Zero(t, count)
	}
	pending()
	// Recover from storage with no RPC configured. Never resend the payload.
	vault := gate.recoveryVault
	gate, err = NewGate(gate.repository, gate.facilitator)
	require.NoError(t, err)
	gate.SetRecoveryVault(vault)
	require.NoError(t, gate.SetRuntimeMode("local-fork"))
	pending()
	_, err = gate.CancelAuthorization(ctx, admission.ID, "job", price.deferredResource, "order")
	require.Error(t, err)
	topic := func(value string) string {
		h := sha3.NewLegacyKeccak256()
		_, _ = h.Write([]byte(value))
		return fmt.Sprintf("0x%x", h.Sum(nil))
	}
	address := func(value string) string { return "0x" + strings.Repeat("0", 24) + value[2:] }
	block := "0x" + strings.Repeat("f", 64)
	var correctNonce, final atomic.Bool
	rpc := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reads.Add(1)
		var in struct {
			Method string
			Params []any
		}
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			t.Error("bad RPC query")
			return
		}
		var value any
		switch in.Method {
		case "eth_chainId":
			value = "0x2105"
		case "eth_getTransactionReceipt":
			if len(in.Params) != 1 || in.Params[0] != tx {
				t.Error("queried the wrong transaction")
			}
			nonce := tx
			if correctNonce.Load() {
				nonce = payment.nonce
			}
			event := func(index, data string, topics ...string) map[string]any {
				return map[string]any{"address": price.Asset, "transactionHash": tx, "blockNumber": "0x64", "blockHash": block, "logIndex": index, "topics": topics, "data": data}
			}
			value = map[string]any{"status": "0x1", "transactionHash": tx, "blockNumber": "0x64", "blockHash": block, "logs": []any{
				event("0x0", "0x", topic("AuthorizationUsed(address,bytes32)"), address(payer), nonce),
				event("0x1", fmt.Sprintf("0x%064x", 10000), topic("Transfer(address,address,uint256)"), address(payer), address(price.PayTo)),
			}}
		case "eth_getBlockByNumber":
			number := "0x64"
			if in.Params[0] == "finalized" && !final.Load() {
				number = "0x63"
			}
			value = map[string]any{"hash": block, "number": number, "timestamp": "0x6553f100"}
		default:
			t.Errorf("RPC method outside receipt read scope %q", in.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": value})
	}))
	defer rpc.Close()
	provider := func(endpoint string) *baseusdc.Verifier {
		client, err := baseusdc.NewHTTPRPC(endpoint, rpc.Client())
		require.NoError(t, err)
		v, err := baseusdc.NewVerifier(client, "receipt-fixture", time.Now)
		require.NoError(t, err)
		return v
	}
	require.Error(t, gate.SetLocalBroadcastVerifier(provider("https://example.invalid")))
	require.NoError(t, gate.SetLocalBroadcastVerifier(provider(rpc.URL)))
	pending() // wrong nonce
	correctNonce.Store(true)
	pending() // included, not finalized
	final.Store(true)
	first, err := settle()
	require.NoError(t, err)
	require.Equal(t, tx, first.TransactionID)
	require.Equal(t, "settled", first.Status)
	before := reads.Load()
	second, err := settle()
	require.NoError(t, err)
	require.Equal(t, first.TransactionID, second.TransactionID)
	require.Equal(t, before, reads.Load())
	require.EqualValues(t, 1, calls.Load())
	require.Empty(t, vault.(*fixtureRecoveryVault).values)
	var count int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT count(*) FROM ledger_emissions WHERE external_id=? AND basis='derived'", "treasury-x402-inflow:"+tx).Scan(&count))
	require.Equal(t, 1, count)
}
