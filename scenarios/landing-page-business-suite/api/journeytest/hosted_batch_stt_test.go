//go:build lpbs_qualification

package journeytest

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/businessaccount"
	"landing-page-business-suite-api/internal/commerce"
)

const batchFeaturePath = "/api/v1/features/audio-tools.stt/batch"
const presetFeaturePath = "/api/v1/features/audio-tools.tts.preset/batch"
const batchActorEmail = "actor@example.invalid"
const batchOperation = "00000000-0000-4000-8000-000000005001"

func TestJoinedHostedBatchSTT(t *testing.T) {
	spine := newSpineDB(t)
	db := spine.db
	_, err := db.Exec(aidoor.BatchSchema())
	require.NoError(t, err)
	_, err = db.Exec(`UPDATE subscription_tier_limits SET limit_value=8 WHERE tier_id='free' AND limit_key='ai_credits'`)
	require.NoError(t, err)
	_, err = db.Exec(`INSERT INTO subscriptions(subscription_id,customer_id,customer_email,business_account_id,status,plan_tier,price_id,bundle_key)
		VALUES('batch-fixture','actor','actor@example.invalid','account','active','free','price_batch_audio','business_suite')`)
	require.NoError(t, err)

	plansPath := filepath.Join(t.TempDir(), "plans.json")
	require.NoError(t, os.WriteFile(plansPath, []byte(`{"bundle":{"bundle_key":"business_suite","name":"Journey","stripe_product_id":"prod_batch_fixture","credits_per_usd":1000000,"display_credits_multiplier":0.001,"display_credits_label":"credits","environment":"test"},"plans":[{"stripe_price_id":"price_batch_audio","plan_name":"Batch Fixture","plan_tier":"free","billing_interval":"month","amount_cents":0,"currency":"usd","kind":"subscription","metadata":{"app_entitlements":{"audio-tools":{"features":["audio-tools.stt","audio-tools.tts.preset"],"limits":{"ai_credits":8}}}}}]}`), 0o600))
	plans := commerce.NewPlanStoreWithOptions(commerce.PlanStoreOptions{PlansPath: plansPath, BundleKey: "business_suite", DisplayEnv: "test"})
	require.NoError(t, plans.LoadAll())
	planService := commerce.NewPlanServiceWithOptions(commerce.PlanServiceOptions{PlanStore: plans, DefaultBundle: "business_suite", DisplayEnv: "test"})
	entitlements := commerce.NewService(db, planService, commerce.Runtime{})
	entitlements.SetCacheTTL(0)
	accounts := businessaccount.NewSQLRepository(db)

	signer, err := consumeridentity.GenerateSigner("batch-journey", "batch-journey.invalid", 5*time.Minute)
	require.NoError(t, err)
	keys := consumeridentity.NewKeySet(consumeridentity.PublicKey{ID: signer.KeyID, Key: &signer.Private.PublicKey})
	jwks, err := keys.JWKS()
	require.NoError(t, err)
	keyPath := filepath.Join(t.TempDir(), "jwks.json")
	require.NoError(t, os.WriteFile(keyPath, jwks, 0o600))
	token, _, err := signer.Sign(consumeridentity.Claims{Subject: "actor", UserID: "actor", Email: batchActorEmail})
	require.NoError(t, err)
	verifier := consumeridentity.NewVerifier(keys, signer.Issuer, 0)
	expiredSigner := *signer
	expiredSigner.Now = func() time.Time { return time.Now().Add(-time.Hour) }
	expiredToken, _, err := expiredSigner.Sign(consumeridentity.Claims{Subject: "actor", UserID: "actor", Email: batchActorEmail})
	require.NoError(t, err)

	gateway := startBatchGateway(t, keyPath, signer.Issuer)
	testMode := false
	insufficient := errors.New("batch fixture balance exhausted")
	wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
		DB: db, Limits: commerce.NewLimitsService(db, "postgres", nil), Dialect: "postgres", LiveMode: &testMode, Insufficient: insufficient,
	})
	var entitlementUnavailable atomic.Bool
	door := &aidoor.BatchDoor{
		Door:  &aidoor.Door{Wallet: wallet, GatewayURL: gateway},
		Store: aidoor.BatchStore{DB: db},
		Features: map[string]aidoor.BatchFeature{
			"audio-tools.stt": {
				AppKey: "audio-tools", MeterVersion: "fixture-sample-v1", UnitsPerCredit: 8000,
				MaxInputBytes: 1301000, MaxCostMicros: 30, InputUnits: fixturePCMUnits,
			},
			"audio-tools.tts.preset": {
				AppKey: "audio-tools", MeterVersion: "fixture-tts-scalar-v1", UnitsPerCredit: 5,
				MaxInputBytes: 34000, MaxCostMicros: 50, InputUnits: fixturePresetUnits,
				FullDelivery: true, ValidateOutput: validateFixturePresetOutput,
			},
		},
		Authenticate: func(r *http.Request, app, feature string) (aidoor.BatchActor, error) {
			claims, err := verifier.Verify(consumeridentity.RequestAccessToken(r))
			if err != nil || claims.Credit != nil {
				return aidoor.BatchActor{}, aidoor.ErrBatchUnauthenticated
			}
			if entitlementUnavailable.Load() {
				return aidoor.BatchActor{}, errors.New("fixture entitlement database unavailable")
			}
			account, err := accounts.ResolveForUser(r.Context(), claims.Subject, claims.Email, "account")
			if err != nil {
				return aidoor.BatchActor{}, err
			}
			entitlement, err := entitlements.GetEntitlementsForBusinessAccountContext(r.Context(), claims.Email, account.ID)
			if err != nil {
				return aidoor.BatchActor{}, err
			}
			for _, grant := range entitlement.AppEntitlements {
				if grant.AppKey == app && grant.Status == "active" && slices.Contains(grant.Features, feature) {
					return aidoor.BatchActor{Account: account.ID, Actor: claims.Subject, Tier: entitlement.PlanTier}, nil
				}
			}
			return aidoor.BatchActor{}, aidoor.ErrBatchEntitlement
		},
		Sign: func(expect consumeridentity.CreditAssertionExpectation) (string, error) {
			assertion, _, err := signer.SignCreditAssertion(expect, 30*time.Second)
			return assertion, err
		},
		InsufficientFunds: insufficient,
		WorkTimeout:       3 * time.Second,
		DeliveryWindow:    time.Minute,
	}
	server := httptest.NewServer(door)
	t.Cleanup(server.Close)
	request := func(method, path, actor, id string, input any) (int, []byte, error) {
		return requestBatchFixture(server.URL, method, path, actor, id, input)
	}
	check := func(method, path, actor, id string, input any, want int) []byte {
		t.Helper()
		status, body, err := request(method, path, actor, id, input)
		require.NoError(t, err)
		require.Equal(t, want, status, string(body))
		return body
	}
	check("POST", batchFeaturePath, "revoked-session", batchOperation, pcmBatch(0, 16000), 401)
	check("POST", batchFeaturePath, expiredToken, batchOperation, pcmBatch(0, 16000), 401)
	entitlementUnavailable.Store(true)
	check("POST", batchFeaturePath, token, batchOperation, pcmBatch(0, 16000), 503)
	entitlementUnavailable.Store(false)
	_, err = db.Exec(`UPDATE subscriptions SET status='canceled' WHERE subscription_id='batch-fixture'`)
	require.NoError(t, err)
	check("POST", batchFeaturePath, token, batchOperation, pcmBatch(0, 16000), 403)
	require.EqualValues(t, 0, batchDispatchCount(t, gateway))
	assertBatchLedger(t, spine, 0, 0)
	_, err = db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture'`)
	require.NoError(t, err)

	// A mounted Audio Tools handler loses the prepared response, then the
	// acknowledgement response. An unchanged third attempt recovers the result.
	client := exec.CommandContext(t.Context(), "go", "test", "./handlers/stt", "-run", "^TestHostedBatchSTTJourneyClient$", "-count=1", "-v")
	client.Dir = "../../../audio-tools/api"
	client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_BATCH_STT_DOOR="+server.URL,
		"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_BATCH_STT_OPERATION="+batchOperation,
		"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+signer.Issuer)
	out, err := client.CombinedOutput()
	require.NoError(t, err, string(out))
	require.EqualValues(t, 1, batchDispatchCount(t, gateway))
	assertBatchLedger(t, spine, 1, 2)
	var reserved, actual, cost int64
	var phase, meter string
	require.NoError(t, db.QueryRow(`SELECT d.phase,d.meter_version,r.reserved_amount,r.actual_amount,r.cost_micros
		FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id WHERE d.operation_id=$1`, batchOperation).
		Scan(&phase, &meter, &reserved, &actual, &cost))
	require.Equal(t, "delivered", phase)
	require.Equal(t, "fixture-sample-v1", meter)
	require.EqualValues(t, 4, reserved)
	require.EqualValues(t, 2, actual)
	require.EqualValues(t, 1, cost)

	// A second request cannot spend the same remaining credit while a prior
	// one owns a hold. Explicit cancel fences late results and releases it.
	const pending = "00000000-0000-4000-8000-000000005002"
	const competing = "00000000-0000-4000-8000-000000005003"
	pendingClient := exec.CommandContext(t.Context(), "go", "test", "./handlers/stt", "-run", "^TestHostedBatchSTTJourneyClient$", "-count=1", "-v")
	pendingClient.Dir = client.Dir
	pendingClient.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_BATCH_STT_DOOR="+server.URL,
		"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_BATCH_STT_OPERATION="+pending,
		"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+signer.Issuer, "VROOLI_JOURNEY_BATCH_STT_CASE=cancel")
	var pendingOutput bytes.Buffer
	pendingClient.Stdout, pendingClient.Stderr = &pendingOutput, &pendingOutput
	require.NoError(t, pendingClient.Start())
	clientDone := make(chan error, 1)
	go func() { clientDone <- pendingClient.Wait() }()
	require.Eventually(t, func() bool { return batchDispatchCount(t, gateway) == 2 }, 15*time.Second, 20*time.Millisecond)
	check("POST", batchFeaturePath, token, pending, pcmBatch(3, 48000), 503)
	check("POST", batchFeaturePath, token, competing, pcmBatch(0, 16000), 402)
	// Cancellation may arrive at a different LPBS process. The shared store
	// is the only state both doors may use to stop a live supplier call.
	cancelDoor := *door
	cancelServer := httptest.NewServer(&cancelDoor)
	t.Cleanup(cancelServer.Close)
	for range 2 {
		status, _, err := requestBatchFixture(cancelServer.URL, "DELETE", batchFeaturePath, token, pending, nil)
		require.NoError(t, err)
		require.Equal(t, 204, status)
	}
	require.Eventually(t, func() bool {
		return batchDispatchStats(t, gateway)["speech_context_cancellations"] == 1
	}, time.Second, 20*time.Millisecond, "explicit cancellation must stop the supplier before the unrelated work deadline")
	require.NoError(t, <-clientDone, pendingOutput.String())
	require.EqualValues(t, 2, batchDispatchCount(t, gateway))
	assertBatchLedger(t, spine, 1, 2)
	assertBatchReleased(t, spine, pending)

	const timeout = "00000000-0000-4000-8000-000000005004"
	check("POST", batchFeaturePath, token, timeout, pcmBatch(3, 16000), 502)
	check("POST", batchFeaturePath, token, timeout, pcmBatch(3, 16000), 410)
	assertBatchReleased(t, spine, timeout)

	const prepared = "00000000-0000-4000-8000-000000005005"
	body := check("POST", batchFeaturePath, token, prepared, pcmBatch(0, 16000), 200)
	var result aidoor.BatchResult
	require.NoError(t, json.Unmarshal(body, &result))
	assertBatchLedger(t, spine, 1, 2)
	check("POST", batchFeaturePath+"/ack", token, prepared, map[string]string{"receipt_id": "wrong"}, 409)
	check("DELETE", batchFeaturePath, token, prepared, nil, 204)
	check("POST", batchFeaturePath+"/ack", token, prepared, map[string]string{"receipt_id": result.ReceiptID}, 409)
	assertBatchReleased(t, spine, prepared)

	const unacknowledged = "00000000-0000-4000-8000-000000005006"
	body = check("POST", batchFeaturePath, token, unacknowledged, pcmBatch(0, 16000), 200)
	require.NoError(t, json.Unmarshal(body, &result))
	_, err = db.Exec(`UPDATE subscriptions SET status='canceled' WHERE subscription_id='batch-fixture'`)
	require.NoError(t, err)
	check("POST", batchFeaturePath+"/ack", token, unacknowledged, map[string]string{"receipt_id": result.ReceiptID}, 403)
	_, err = db.Exec(`UPDATE ai_batch_deliveries SET expires_at=NOW()-INTERVAL '1 second' WHERE operation_id IN ($1,$2)`, unacknowledged, batchOperation)
	require.NoError(t, err)
	require.NoError(t, door.RecoverPending(t.Context()))
	assertBatchReleased(t, spine, unacknowledged)
	var retained, processed int
	var acknowledged bool
	var providerReceipt string
	require.NoError(t, db.QueryRow(`SELECT LENGTH(result_json),processed_units,acknowledged_at IS NOT NULL,provider_receipt_id
		FROM ai_batch_deliveries WHERE operation_id=$1`, batchOperation).Scan(&retained, &processed, &acknowledged, &providerReceipt))
	require.Zero(t, retained)
	require.Equal(t, 16000, processed)
	require.True(t, acknowledged)
	require.NotEmpty(t, providerReceipt)
	require.EqualValues(t, 5, batchDispatchCount(t, gateway))
	assertBatchLedger(t, spine, 1, 2)
	t.Log("joined fixture: one acknowledged 16,000-sample delivery, two credits, one measured cost micro-unit, zero late or duplicate charges")

	t.Run("preset-synthesis", func(t *testing.T) {
		check := func(method, path, actor, id string, input any, want int) []byte {
			t.Helper()
			status, body, err := request(method, path, actor, id, input)
			require.NoError(t, err)
			require.Equal(t, want, status, string(body))
			return body
		}
		const preset = "00000000-0000-4000-8000-000000005007"
		const partial = "00000000-0000-4000-8000-000000005008"
		const abandoned = "00000000-0000-4000-8000-000000005009"
		check("POST", presetFeaturePath, token, preset, presetBatch("Café prêt", "af_heart"), 403)
		_, err := db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture'`)
		require.NoError(t, err)
		check("POST", presetFeaturePath, token, batchOperation, presetBatch("Café prêt", "af_heart"), 409)
		check("POST", presetFeaturePath, token, preset, presetBatch("Café prêt", "undeclared-voice"), 400)
		client := exec.CommandContext(t.Context(), "go", "test", "./handlers/tts", "-run", "^TestHostedPresetTTSJourneyClient$", "-count=1", "-v")
		client.Dir = "../../../audio-tools/api"
		client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_PRESET_TTS_DOOR="+server.URL,
			"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_PRESET_TTS_OPERATION="+preset,
			"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+signer.Issuer)
		out, err := client.CombinedOutput()
		require.NoError(t, err, string(out))
		require.EqualValues(t, 1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])

		var reserved, charged, measuredCost, count, units int
		var meter, phase string
		require.NoError(t, db.QueryRow(`SELECT d.phase,d.meter_version,d.processed_units,r.reserved_amount,r.actual_amount,r.cost_micros
			FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id WHERE d.operation_id=$1`, preset).
			Scan(&phase, &meter, &units, &reserved, &charged, &measuredCost))
		require.Equal(t, "delivered", phase)
		require.Equal(t, "fixture-tts-scalar-v1", meter)
		require.Equal(t, 9, units)
		require.Equal(t, 2, reserved)
		require.Equal(t, 2, charged)
		require.Equal(t, 1, measuredCost)

		check("POST", presetFeaturePath, token, partial, presetBatch("partial clip", "af_heart"), 502)
		check("POST", presetFeaturePath, token, partial, presetBatch("partial clip", "af_heart"), 410)
		assertBatchReleased(t, spine, partial)
		body := check("POST", presetFeaturePath, token, abandoned, presetBatch("Café prêt", "af_heart"), 200)
		var prepared aidoor.BatchResult
		require.NoError(t, json.Unmarshal(body, &prepared))
		require.Greater(t, len(prepared.Audio), 44)
		check("DELETE", presetFeaturePath, token, abandoned, nil, 204)
		check("POST", presetFeaturePath+"/ack", token, abandoned, map[string]string{"receipt_id": prepared.ReceiptID}, 409)
		assertBatchReleased(t, spine, abandoned)
		require.EqualValues(t, 3, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
		require.EqualValues(t, 5, batchDispatchCount(t, gateway))
		require.NoError(t, db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(credits),0) FROM business_account_usage_events WHERE feature_id='audio-tools.tts.preset'`).Scan(&count, &charged))
		require.Equal(t, 1, count)
		require.Equal(t, 2, charged)
		t.Log("joined preset fixture: 9 Unicode scalars, one complete WAV acknowledgement, two credits, one cost micro-unit, no partial or duplicate debit")
	})
	t.Run("acknowledgement-expires-while-blocked", func(t *testing.T) {
		testBatchAcknowledgementExpiresWhileBlocked(t, spine, door, token, gateway, keyPath, signer.Issuer)
	})
	t.Run("reconciliation-restart", func(t *testing.T) {
		testBatchRecoveryRestart(t, spine, server, wallet, token, gateway)
	})
	t.Run("tcp-disconnect", func(t *testing.T) {
		testBatchTCPDisconnect(t, spine, door, token, gateway, keyPath, signer.Issuer)
	})
	t.Run("preparation-expires-while-blocked", func(t *testing.T) {
		testBatchPreparationExpiresWhileBlocked(t, spine, door, token, gateway, keyPath, signer.Issuer)
	})
	t.Run("funding-mode-ownership", func(t *testing.T) {
		testBatchFundingModeOwnership(t, spine, door, token, gateway, keyPath, signer.Issuer)
	})
	t.Run("maximum-preset-receipt", func(t *testing.T) {
		// Use a fresh door after the restart fixture closes its client listener.
		server := httptest.NewServer(door)
		t.Cleanup(server.Close)
		const operation, oversized = "00000000-0000-4000-8000-000000005017", "00000000-0000-4000-8000-000000005018"
		_, err := db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture';
			UPDATE subscription_tier_limits SET limit_value=40 WHERE tier_id='free' AND limit_key='ai_credits'`)
		require.NoError(t, err)
		before := batchDispatchStats(t, gateway)["synthesis_dispatch_count"]
		client := exec.CommandContext(t.Context(), "go", "test", "./handlers/tts", "-run", "^TestHostedPresetTTSJourneyClient$", "-count=1", "-v")
		client.Dir = "../../../audio-tools/api"
		client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_PRESET_TTS_DOOR="+server.URL, "VROOLI_JOURNEY_PRESET_TTS_CASE=maximum-wav",
			"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_PRESET_TTS_OPERATION="+operation,
			"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+signer.Issuer)
		out, err := client.CombinedOutput()
		var phase string
		require.NoError(t, db.QueryRow(`SELECT phase FROM ai_batch_deliveries WHERE operation_id=$1`, operation).Scan(&phase))
		require.NoError(t, err, "selected WAV delivery phase: %s\n%s", phase, out)
		assertBatchRecoveryState(t, db, operation, "delivered", "finalized", 1)
		var units, reserved, credits, cost, allocations int
		require.NoError(t, db.QueryRow(`SELECT d.processed_units,r.reserved_amount,r.charged_amount,r.cost_micros,
			(SELECT COUNT(*) FROM credit_lot_allocations WHERE operation_id::text=d.operation_id)
			FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id WHERE d.operation_id=$1`, operation).
			Scan(&units, &reserved, &credits, &cost, &allocations))
		require.Equal(t, []int{19, 4, 4, 1, 1}, []int{units, reserved, credits, cost, allocations})
		require.Equal(t, before+1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
		for _, want := range []int{502, 410} {
			status, body, err := requestBatchFixture(server.URL, http.MethodPost, presetFeaturePath, token, oversized, presetBatch("oversize preset clip", "af_heart"))
			require.NoError(t, err)
			require.Equal(t, want, status, string(body))
		}
		assertBatchRecoveryState(t, db, oversized, "released", "released", 0)
		assertBatchReleased(t, spine, oversized)
		require.Equal(t, before+2, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
		t.Log("2 MiB WAV recovered byte-identically through Connect, one synthesis and four fixture credits, first over-limit clip released without debit")
	})
}

func testBatchAcknowledgementExpiresWhileBlocked(t *testing.T, spine *spine, door *aidoor.BatchDoor, token, gateway, keyPath, issuer string) {
	t.Helper()
	const operation = "00000000-0000-4000-8000-000000005013"
	_, err := spine.db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture'`)
	require.NoError(t, err)
	ackArrived := make(chan struct{}, 1)
	allowAck := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == batchFeaturePath+"/ack" && r.Header.Get("Idempotency-Key") == operation {
			select {
			case ackArrived <- struct{}{}:
			default:
			}
			select {
			case <-allowAck:
			case <-r.Context().Done():
				return
			}
		}
		door.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	client := exec.CommandContext(ctx, "go", "test", "./handlers/stt", "-run", "^TestHostedBatchSTTJourneyClient$", "-count=1", "-v")
	client.Dir = "../../../audio-tools/api"
	client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_BATCH_STT_DOOR="+server.URL,
		"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_BATCH_STT_OPERATION="+operation,
		"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer, "VROOLI_JOURNEY_BATCH_STT_CASE=expired-ack")
	var output bytes.Buffer
	client.Stdout, client.Stderr = &output, &output
	before := batchDispatchCount(t, gateway)
	require.NoError(t, client.Start())
	done := make(chan error, 1)
	go func() { done <- client.Wait() }()
	select {
	case <-ackArrived:
	case err := <-done:
		t.Fatalf("Audio Tools stopped before acknowledgement: %v\n%s", err, output.String())
	case <-time.After(30 * time.Second):
		t.Fatal("Audio Tools did not receive the prepared result")
	}
	assertBatchRecoveryState(t, spine.db, operation, "ready", "pending", 0)
	_, err = spine.db.Exec(`UPDATE ai_batch_deliveries SET expires_at=clock_timestamp()+INTERVAL '2 seconds' WHERE operation_id=$1`, operation)
	require.NoError(t, err)
	lock, err := spine.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer lock.Rollback()
	var pid int
	require.NoError(t, lock.QueryRow(`SELECT pg_backend_pid() FROM ai_batch_deliveries WHERE operation_id=$1 FOR UPDATE`, operation).Scan(&pid))
	close(allowAck)
	require.Eventually(t, func() bool {
		var blocked bool
		err := spine.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked)
		return err == nil && blocked
	}, time.Second, 20*time.Millisecond, "acknowledgement must have attempted to acquire the locked delivery before expiry")
	require.Eventually(t, func() bool {
		var expired bool
		err := spine.db.QueryRow(`SELECT expires_at<=clock_timestamp() FROM ai_batch_deliveries WHERE operation_id=$1`, operation).Scan(&expired)
		return err == nil && expired
	}, 3*time.Second, 20*time.Millisecond)
	require.NoError(t, lock.Commit())
	clientErr := <-done
	var allocated int
	require.NoError(t, spine.db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credit_lot_allocations WHERE operation_id=$1`, operation).Scan(&allocated))
	require.NoError(t, clientErr, "credits allocated after the acknowledgement crossed the deadline: %d\n%s", allocated, output.String())
	require.Zero(t, allocated)
	require.NoError(t, door.RecoverPending(t.Context()))
	assertBatchRecoveryState(t, spine.db, operation, "released", "released", 0)
	assertBatchReleased(t, spine, operation)
	require.Equal(t, before+1, batchDispatchCount(t, gateway))
	t.Log("the public Connect acknowledgement and exact retry crossed the delivery deadline with one supplier dispatch and zero debits")
}

func requestBatchFixture(base, method, path, actor, id string, value any) (int, []byte, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(method, base+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+actor)
	req.Header.Set("Idempotency-Key", id)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, data, err
}

type fixturePCMInput struct {
	Audio      []byte `json:"audio"`
	Format     string `json:"format"`
	SampleRate int    `json:"sample_rate_hz"`
	Language   string `json:"language"`
	Prompt     string `json:"initial_prompt"`
}

func pcmBatch(sample byte, samples int) fixturePCMInput {
	pcm := make([]byte, samples*2)
	pcm[0] = sample
	return fixturePCMInput{Audio: pcm, Format: "pcm_s16le", SampleRate: 16000, Language: "en"}
}

func fixturePCMUnits(raw json.RawMessage) (int64, error) {
	var input fixturePCMInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Format != "pcm_s16le" || input.SampleRate != 16000 ||
		len(input.Audio) == 0 || len(input.Audio)%2 != 0 || len(input.Audio) > 30*32000 || len(input.Language) > 32 || len(input.Prompt) > 512 {
		return 0, errors.New("invalid bounded PCM")
	}
	return int64(len(input.Audio) / 2), nil
}

func assertBatchLedger(t *testing.T, s *spine, wantEvents, wantCredits int) {
	t.Helper()
	var events, credits, allocated int
	require.NoError(t, s.db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(credits),0) FROM business_account_usage_events WHERE feature_id='audio-tools.stt'`).Scan(&events, &credits))
	require.NoError(t, s.db.QueryRow(`SELECT COALESCE(SUM(credits),0) FROM credit_lot_allocations`).Scan(&allocated))
	require.Equal(t, wantEvents, events)
	require.Equal(t, wantCredits, credits)
	require.Equal(t, wantCredits, allocated)
}

func assertBatchReleased(t *testing.T, s *spine, id string) {
	t.Helper()
	var status string
	var held int
	require.NoError(t, s.db.QueryRow(`SELECT status FROM business_account_credit_reservations WHERE id=$1`, id).Scan(&status))
	require.NoError(t, s.db.QueryRow(`SELECT LENGTH(result_json) FROM ai_batch_deliveries WHERE operation_id=$1`, id).Scan(&held))
	require.Equal(t, "released", status)
	require.Zero(t, held)
}

func batchDispatchCount(t *testing.T, base string) int64 {
	t.Helper()
	return batchDispatchStats(t, base)["dispatch_count"]
}

func batchDispatchStats(t *testing.T, base string) map[string]int64 {
	t.Helper()
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get(base + "/__journey/dispatch-count")
	require.NoError(t, err)
	defer resp.Body.Close()
	var count map[string]int64
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&count))
	return count
}

type presetBatchInput struct {
	Text     string  `json:"text"`
	Voice    string  `json:"voice"`
	Language string  `json:"language"`
	Speed    float64 `json:"speed"`
	Format   string  `json:"format"`
}

func presetBatch(text, voice string) presetBatchInput {
	return presetBatchInput{Text: text, Voice: voice, Speed: 1, Format: "wav"}
}

func fixturePresetUnits(raw json.RawMessage) (int64, error) {
	var input presetBatchInput
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Voice != "af_heart" ||
		input.Format != "wav" || input.Speed < 0.5 || input.Speed > 4 || len(input.Language) > 64 ||
		strings.TrimSpace(input.Text) == "" || !utf8.ValidString(input.Text) {
		return 0, errors.New("invalid bounded preset input")
	}
	units := utf8.RuneCountInString(input.Text)
	if units > 5000 {
		return 0, errors.New("preset input is too long")
	}
	return int64(units), nil
}

func validateFixturePresetOutput(raw json.RawMessage, result aidoor.BatchResult) error {
	var input presetBatchInput
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	wav := result.Audio
	if result.Format != "wav" || result.Voice != input.Voice || result.ProcessedSamples != 0 || result.ProcessedUnits <= 0 ||
		len(wav) <= 44 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" ||
		uint64(binary.LittleEndian.Uint32(wav[4:8]))+8 != uint64(len(wav)) {
		return errors.New("invalid complete fixture WAV")
	}
	return nil
}

func startBatchGateway(t *testing.T, keys, issuer string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	cmd := exec.CommandContext(ctx, "go", "test", "./handlers/routing", "-run", "^TestJourneyGatewayBatchSTTServer$", "-v", "-count=1", "-timeout", "3m")
	cmd.Dir = "../../../ai-gateway/api"
	cmd.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_BATCH_STT_JWKS="+keys, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer)
	output, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = cmd.Stdout
	require.NoError(t, cmd.Start())
	var base string
	t.Cleanup(func() {
		defer cancel()
		if base == "" {
			cancel()
		} else {
			client := &http.Client{Timeout: time.Second}
			resp, err := client.Post(base+"/__journey/stop", "application/json", nil)
			if err == nil {
				_ = resp.Body.Close()
			}
		}
		if err := cmd.Wait(); err != nil {
			t.Errorf("Gateway batch fixture: %v", err)
		}
	})
	scanner := bufio.NewScanner(output)
	var startup []string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "GATEWAY_URL=") {
			base = strings.TrimPrefix(line, "GATEWAY_URL=")
			go io.Copy(io.Discard, output)
			return base
		}
		startup = append(startup, line)
	}
	t.Fatalf("Gateway batch fixture failed to start: %s", strings.Join(startup, "\n"))
	return ""
}
