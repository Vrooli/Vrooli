//go:build lpbs_qualification

package journeytest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/commerce"
)

func testBatchFundingModeOwnership(t *testing.T, spine *spine, owner *aidoor.BatchDoor, token, gateway, keyPath, issuer string) {
	t.Helper()
	db := spine.db
	_, err := db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture';
		UPDATE subscription_tier_limits SET limit_value=40 WHERE tier_id='free' AND limit_key='ai_credits'`)
	require.NoError(t, err)
	const (
		queued               = "00000000-0000-4000-8000-000000005020"
		delivered            = "00000000-0000-4000-8000-000000005021"
		expired              = "00000000-0000-4000-8000-000000005022"
		queueWithExpiredHold = "00000000-0000-4000-8000-000000005023"
	)
	// Only synthetic test funding is present. The opposite-mode service uses
	// the same verified account, database and fake provider to expose any
	// authority accidentally derived from the operation ID alone.
	opposite := *owner
	privateDoor := *owner.Door
	live := true
	privateDoor.Wallet = commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
		DB: db, Limits: commerce.NewLimitsService(db, "postgres", nil), Dialect: "postgres", LiveMode: &live,
	})
	opposite.Door = &privateDoor
	ownerServer := httptest.NewServer(owner)
	t.Cleanup(ownerServer.Close)
	oppositeServer := httptest.NewServer(&opposite)
	t.Cleanup(oppositeServer.Close)
	input := presetBatch("Café prêt", "af_heart")
	request := func(t *testing.T, base, method, path, id string, body any, want int) aidoor.BatchResult {
		t.Helper()
		got, raw, err := requestBatchFixture(base, method, path, token, id, body)
		require.NoError(t, err)
		var receipt aidoor.BatchResult
		_ = json.Unmarshal(raw, &receipt)
		require.Equal(t, want, got, "response contains %d WAV bytes", len(receipt.Audio))
		if got != 200 {
			require.Empty(t, receipt.Audio)
			require.Empty(t, receipt.ReceiptID)
		}
		return receipt
	}
	assertSyntheticSettlement := func(t *testing.T, id string) {
		t.Helper()
		assertBatchRecoveryState(t, db, id, "delivered", "finalized", 1)
		var allocations, credits, cost int
		var sourceMode bool
		require.NoError(t, db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(a.credits),0),COALESCE(SUM(a.cost_micros),0),bool_or(l.livemode)
			FROM credit_lot_allocations a JOIN credit_funding_lots l ON l.id=a.lot_id WHERE a.operation_id=$1`, id).
			Scan(&allocations, &credits, &cost, &sourceMode))
		require.Equal(t, []int{1, 2, 1}, []int{allocations, credits, cost})
		require.False(t, sourceMode)
	}
	ack := func(t *testing.T, base, id string, result aidoor.BatchResult, want int) {
		t.Helper()
		request(t, base, http.MethodPost, presetFeaturePath+"/ack", id, map[string]string{"receipt_id": result.ReceiptID}, want)
	}
	t.Run("queued-owner-restart", func(t *testing.T) {
		before := batchDispatchStats(t, gateway)["synthesis_dispatch_count"]
		// Crash the dispatch transition after the original wallet admitted the
		// exact operation. The ordinary request leaves a real durable queue.
		_, err := db.Exec(`CREATE FUNCTION mode_fixture_interrupt_start() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF NEW.operation_id IN ('00000000-0000-4000-8000-000000005020','00000000-0000-4000-8000-000000005023') AND NEW.phase='running' THEN
			RAISE EXCEPTION 'fixture interruption before supplier dispatch'; END IF; RETURN NEW; END $$;
		CREATE TRIGGER mode_fixture_interrupt_start BEFORE UPDATE ON ai_batch_deliveries
		FOR EACH ROW EXECUTE FUNCTION mode_fixture_interrupt_start()`)
		require.NoError(t, err)
		t.Cleanup(func() { _, _ = db.Exec(`DROP FUNCTION IF EXISTS mode_fixture_interrupt_start() CASCADE`) })
		request(t, ownerServer.URL, http.MethodPost, presetFeaturePath, queued, input, 503)
		assertBatchRecoveryState(t, db, queued, "queued", "pending", 0)
		request(t, ownerServer.URL, http.MethodPost, presetFeaturePath, queueWithExpiredHold, input, 503)
		assertBatchRecoveryState(t, db, queueWithExpiredHold, "queued", "pending", 0)
		require.Equal(t, before, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
		_, err = db.Exec(`DROP TRIGGER mode_fixture_interrupt_start ON ai_batch_deliveries`)
		require.NoError(t, err)
		request(t, oppositeServer.URL, http.MethodPost, presetFeaturePath, queued, input, 409)
		assertBatchRecoveryState(t, db, queued, "queued", "pending", 0)
		require.Equal(t, before, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
		result := request(t, ownerServer.URL, http.MethodPost, presetFeaturePath, queued, input, 200)
		ack(t, ownerServer.URL, queued, result, 204)
		assertSyntheticSettlement(t, queued)
		require.Equal(t, before+1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
		_, err = db.Exec(`UPDATE business_account_credit_reservations SET expires_at=NOW()-INTERVAL '1 second' WHERE id=$1`, queueWithExpiredHold)
		require.NoError(t, err)
		_, err = owner.Door.Wallet.CleanupExpiredReservations(t.Context())
		require.NoError(t, err)
		request(t, ownerServer.URL, http.MethodPost, presetFeaturePath, queueWithExpiredHold, input, 503)
		assertBatchRecoveryState(t, db, queueWithExpiredHold, "queued", "expired", 0)
		require.Equal(t, before+1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"], "an expired wallet hold cannot authorize a supplier call even in the owning mode")
		_, err = db.Exec(`UPDATE ai_batch_deliveries SET expires_at=NOW()-INTERVAL '1 second' WHERE operation_id=$1`, queueWithExpiredHold)
		require.NoError(t, err)
		require.NoError(t, owner.RecoverPending(t.Context()))
		assertBatchRecoveryState(t, db, queueWithExpiredHold, "released", "expired", 0)
	})
	t.Run("delivered-clip-and-receipt", func(t *testing.T) {
		before := batchDispatchStats(t, gateway)["synthesis_dispatch_count"]
		result := request(t, ownerServer.URL, http.MethodPost, presetFeaturePath, delivered, input, 200)
		ack(t, ownerServer.URL, delivered, result, 204)
		client := exec.CommandContext(t.Context(), "go", "test", "./handlers/tts", "-run", "^TestHostedPresetTTSJourneyClient$", "-count=1", "-v")
		client.Dir = "../../../audio-tools/api"
		client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_PRESET_TTS_DOOR="+oppositeServer.URL, "VROOLI_JOURNEY_PRESET_TTS_CASE=different-funding-mode",
			"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_PRESET_TTS_OPERATION="+delivered,
			"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer)
		out, err := client.CombinedOutput()
		require.NoError(t, err, string(out))
		ack(t, oppositeServer.URL, delivered, result, 409)
		ack(t, ownerServer.URL, delivered, result, 204)
		assertSyntheticSettlement(t, delivered)
		require.Equal(t, before+1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
	})
	t.Run("recovery-owner-restart", func(t *testing.T) {
		before := batchDispatchStats(t, gateway)["synthesis_dispatch_count"]
		request(t, ownerServer.URL, http.MethodPost, presetFeaturePath, expired, input, 200)
		_, err := db.Exec(`UPDATE ai_batch_deliveries SET expires_at=clock_timestamp()-INTERVAL '1 second' WHERE operation_id=$1`, expired)
		require.NoError(t, err)
		require.NoError(t, opposite.RecoverPending(t.Context()))
		assertBatchRecoveryState(t, db, expired, "ready", "pending", 0)
		var untouched bool
		require.NoError(t, db.QueryRow(`SELECT recovery_attempted_at IS NULL AND LENGTH(result_json)>0 FROM ai_batch_deliveries WHERE operation_id=$1`, expired).Scan(&untouched))
		require.True(t, untouched, "an opposite-mode worker must not alter the foreign delivery")
		request(t, oppositeServer.URL, http.MethodDelete, presetFeaturePath, expired, nil, 409)
		assertBatchRecoveryState(t, db, expired, "ready", "pending", 0)
		require.NoError(t, owner.RecoverPending(t.Context()))
		assertBatchRecoveryState(t, db, expired, "released", "released", 0)
		assertBatchReleased(t, spine, expired)
		var allocations int
		require.NoError(t, db.QueryRow(`SELECT COUNT(*) FROM credit_lot_allocations WHERE operation_id=$1`, expired).Scan(&allocations))
		require.Zero(t, allocations)
		require.Equal(t, before+1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
	})
}
