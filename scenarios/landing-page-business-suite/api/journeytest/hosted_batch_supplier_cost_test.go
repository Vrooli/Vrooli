//go:build lpbs_qualification

package journeytest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/commerce"
)

func TestHostedBatchSignsAndTransportsPersistedSupplierCostCeiling(t *testing.T) {
	fixture := newSpineDB(t)
	_, err := fixture.db.ExecContext(t.Context(), aidoor.BatchSchema())
	require.NoError(t, err)

	// Interrupt only the queued-to-running transaction. Admission and its
	// funding hold commit first, just as they would before a dispatch crash.
	_, err = fixture.db.ExecContext(t.Context(), `
		CREATE FUNCTION fixture_interrupt_batch_start() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			RAISE EXCEPTION 'fixture blocked queued-to-running transition';
		END;
		$$;
		CREATE TRIGGER fixture_interrupt_batch_start BEFORE UPDATE ON ai_batch_deliveries
		FOR EACH ROW WHEN (OLD.phase='queued' AND NEW.phase='running')
		EXECUTE FUNCTION fixture_interrupt_batch_start();
	`)
	require.NoError(t, err)

	const (
		admittedCap  = int64(37)
		newPolicyCap = int64(91)
		atCap        = "00000000-0000-4000-8000-000000005091"
		overCap      = "00000000-0000-4000-8000-000000005092"
	)
	signer, err := consumeridentity.GenerateSigner("supplier-cost-fixture", "supplier-cost.fixture.invalid", time.Minute)
	require.NoError(t, err)
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	verifier := consumeridentity.NewVerifier(keys, signer.Issuer, 0)

	var calls atomic.Int32
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var payload struct {
			OperationID   string `json:"operation_id"`
			MaxCostMicros int64  `json:"max_cost_micros"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil || r.Method != http.MethodPost ||
			r.URL.Path != "/api/v1/private/provider-routes/batch" || (payload.OperationID != atCap && payload.OperationID != overCap) {
			t.Errorf("unexpected private speech dispatch: %s %s operation=%q, decode=%v", r.Method, r.URL.Path, payload.OperationID, err)
			http.Error(w, "unexpected fixture request", http.StatusBadRequest)
			return
		}
		expected := consumeridentity.CreditAssertionExpectation{
			BusinessAccountID: "account", ActorID: "actor", AppKey: lpbsbatch.SpeechApp, FeatureID: lpbsbatch.TranscriptionFeature,
			MaxCredits: 2, MaxCostMicros: admittedCap, Audience: consumeridentity.CreditGatewayAudience,
			OperationID: payload.OperationID, Source: consumeridentity.CreditAssertionSource,
		}
		_, assertionErr := consumeridentity.VerifyCreditAssertion(*verifier, consumeridentity.RequestAccessToken(r), expected)
		if payload.MaxCostMicros != admittedCap || assertionErr != nil {
			t.Errorf("admitted ceiling=%d, private JSON ceiling=%d, assertion verification=%v", admittedCap, payload.MaxCostMicros, assertionErr)
			http.Error(w, "unbound fixture spend", http.StatusBadRequest)
			return
		}
		t.Logf("operation=%s persisted and signed supplier ceiling=%d micro-units", payload.OperationID, payload.MaxCostMicros)
		cost := admittedCap
		if payload.OperationID == overCap {
			cost++
		}
		_ = json.NewEncoder(w).Encode(aidoor.BatchResult{
			Text: "Synthetic speech.", Language: "en", Provider: "fixture-stt", Model: "fixture-model",
			ReceiptID: "fixture-provider-receipt-" + payload.OperationID, ProcessedSamples: 16000, CostMicros: cost,
		})
	}))
	t.Cleanup(gateway.Close)

	live := false
	wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
		DB: fixture.db, Limits: commerce.NewLimitsService(fixture.db, "postgres", nil), Dialect: "postgres", LiveMode: &live,
	})
	startDoor := func(ceiling int64) *httptest.Server {
		t.Helper()
		door := &aidoor.BatchDoor{
			Door:  &aidoor.Door{Wallet: wallet, GatewayURL: gateway.URL},
			Store: aidoor.BatchStore{DB: fixture.db},
			Features: map[string]aidoor.BatchFeature{lpbsbatch.TranscriptionFeature: {
				AppKey: lpbsbatch.SpeechApp, MeterVersion: "fixture-samples-v1", UnitsPerCredit: 8000,
				InputUnits: fixturePCMUnits, MaxInputBytes: lpbsbatch.MaxLPBSRequestBytes, MaxCostMicros: ceiling,
			}},
			Authenticate: func(r *http.Request, _, _ string) (aidoor.BatchActor, error) {
				if r.Header.Get("Authorization") != "Bearer fixture-user" {
					return aidoor.BatchActor{}, aidoor.ErrBatchUnauthenticated
				}
				return aidoor.BatchActor{Account: "account", Actor: "actor", Tier: "free"}, nil
			},
			Sign: func(expect consumeridentity.CreditAssertionExpectation) (string, error) {
				token, _, err := signer.SignCreditAssertion(expect, 30*time.Second)
				return token, err
			},
			WorkTimeout: 2 * time.Second, DeliveryWindow: time.Minute,
		}
		server := httptest.NewServer(door)
		t.Cleanup(server.Close)
		return server
	}
	request := func(server *httptest.Server, operation, path string, payload any, want int) []byte {
		t.Helper()
		status, response, err := requestBatchFixture(server.URL, http.MethodPost, path, "fixture-user", operation, payload)
		require.NoError(t, err)
		require.Equal(t, want, status, string(response))
		return response
	}
	verifyPersistedCap := func(operation string) {
		t.Helper()
		var ceiling int64
		require.NoError(t, fixture.db.QueryRowContext(t.Context(),
			`SELECT max_cost_micros FROM ai_batch_deliveries WHERE operation_id=$1`, operation).Scan(&ceiling))
		require.Equal(t, admittedCap, ceiling)
	}

	before := startDoor(admittedCap)
	input := pcmBatch(0, 16000)
	for _, operation := range []string{atCap, overCap} {
		response := request(before, operation, batchFeaturePath, input, http.StatusServiceUnavailable)
		require.Contains(t, string(response), "batch dispatch fence unavailable")
		assertBatchRecoveryState(t, fixture.db, operation, "queued", "pending", 0)
		verifyPersistedCap(operation)
	}
	require.Zero(t, calls.Load())
	before.Close()

	_, err = fixture.db.ExecContext(t.Context(), `DROP TRIGGER fixture_interrupt_batch_start ON ai_batch_deliveries`)
	require.NoError(t, err)
	after := startDoor(newPolicyCap)
	raw := request(after, atCap, batchFeaturePath, input, http.StatusOK)
	var receipt aidoor.BatchResult
	require.NoError(t, json.Unmarshal(raw, &receipt))
	require.Equal(t, admittedCap, receipt.CostMicros)
	request(after, atCap, batchFeaturePath+"/ack", map[string]string{"receipt_id": receipt.ReceiptID}, http.StatusNoContent)
	assertBatchRecoveryState(t, fixture.db, atCap, "delivered", "finalized", 1)
	verifyPersistedCap(atCap)

	request(after, overCap, batchFeaturePath, input, http.StatusBadGateway)
	assertBatchRecoveryState(t, fixture.db, overCap, "released", "released", 0)
	assertBatchReleased(t, fixture, overCap)
	verifyPersistedCap(overCap)
	assertBatchLedger(t, fixture, 1, 2)
	require.EqualValues(t, 2, calls.Load())
}
