package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/lpbsbatch"
	credentialauthority "github.com/vrooli/vrooli/packages/credential-authority-go"
	"landing-page-business-suite-api/internal/administration"
)

func TestJoinedHostedSpeechComposers(t *testing.T) {
	if os.Getenv("VROOLI_JOURNEY_HOSTED_COMPOSERS") != "1" {
		t.Skip("explicit disposable hosted speech composition journey")
	}
	apiDir, err := os.Getwd()
	require.NoError(t, err)
	scenarios := filepath.Dir(filepath.Dir(apiDir))
	stage := t.TempDir()
	mount := filepath.Join(stage, "scenario")
	require.NoError(t, os.MkdirAll(filepath.Join(mount, "api"), 0o700))
	require.NoError(t, os.MkdirAll(filepath.Join(mount, "config", "variants"), 0o700))
	for _, name := range []string{"branding.json", "variants/control.json"} {
		data, err := os.ReadFile(filepath.Join(apiDir, "..", "config", name))
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(mount, "config", name), data, 0o600))
	}
	t.Chdir(filepath.Join(mount, "api"))

	t.Setenv("VROOLI_ROOT", filepath.Dir(scenarios))
	t.Setenv("LPBS_TEST_CREDENTIAL_FALLBACK", "0")
	t.Setenv("VROOLI_ENVIRONMENT", "development")
	t.Setenv("BUNDLE_KEY", "business_suite")
	t.Setenv("BUNDLE_ENVIRONMENT", "test")
	t.Setenv("PUBLIC_BASE_URL", "http://localhost:39001")
	const issuer = "hosted-composers.fixture.invalid"
	t.Setenv("JWT_ISSUER", issuer)
	t.Setenv("CONSUMER_AUTH_KEY_ID", "hosted-composers-fixture")

	runtimeHome := filepath.Join(stage, "runtime")
	t.Setenv("VROOLI_HOME", runtimeHome)
	authority, err := credentialauthority.NewAuthority(&providerCredentialTestStore{})
	require.NoError(t, err)
	administration.SetCredentialAuthorityProvider(func() (*credentialauthority.Authority, error) { return authority, nil })
	t.Cleanup(func() {
		administration.SetCredentialWitness(nil)
		administration.SetCredentialAuthorityProvider(nil)
	})

	dsn := startTestContainerDB(t)
	checkLoopback(t, dsn)
	t.Setenv("POSTGRES_URL", dsn)
	plans := filepath.Join(stage, "plans.json")
	require.NoError(t, os.WriteFile(plans, []byte(`{
	  "bundle":{"bundle_key":"business_suite","name":"Hosted fixture","stripe_product_id":"prod_joined_hosted_fixture",
	    "credits_per_usd":1000000,"display_credits_multiplier":0.001,"display_credits_label":"credits","environment":"test"},
	  "plans":[
	    {"stripe_price_id":"price_joined_hosted_both","plan_name":"Hosted fixture","plan_tier":"free","billing_interval":"month",
	      "amount_cents":0,"currency":"usd","kind":"subscription","metadata":{"app_entitlements":{
	        "audio-tools":{"features":["audio-tools.stt","audio-tools.tts.preset"],"limits":{"ai_credits":50}}}}},
	    {"stripe_price_id":"price_joined_hosted_stt","plan_name":"Hosted fixture STT","plan_tier":"free","billing_interval":"year",
	      "amount_cents":0,"currency":"usd","kind":"subscription","metadata":{"app_entitlements":{
	        "audio-tools":{"features":["audio-tools.stt"],"limits":{"ai_credits":50}}}}}
	  ]
	}`), 0o600))
	t.Setenv("STRIPE_PLANS_PATH", plans)

	policy := filepath.Join(stage, "hosted-speech-policy.json")
	policyJSON := joinedHostedFixturePolicy
	const sttOperation = "00000000-0000-4000-8000-000000047501"
	const ttsOperation = "00000000-0000-4000-8000-000000047502"
	sttMayComplete, ttsMayComplete := make(chan struct{}), make(chan struct{})
	var dispatchCountsOrigin string
	testPendingReplay := os.Getenv("VROOLI_JOURNEY_HOSTED_RUNTIME_RECEIPT") == "1"
	if testPendingReplay {
		dispatchCountsOrigin = startJoinedHostedReceiptService(t, sttMayComplete, ttsMayComplete)
		checkLoopback(t, dispatchCountsOrigin)
		policyJSON = strings.ReplaceAll(policyJSON, "http://127.0.0.1:9", dispatchCountsOrigin)
		t.Setenv("AI_GATEWAY_HOSTED_STT_RECEIPT_TOKEN", "fixture-stt-receipt-token")
		t.Setenv("AI_GATEWAY_HOSTED_TTS_RECEIPT_TOKEN", "fixture-tts-receipt-token")
	}
	require.NoError(t, os.WriteFile(policy, []byte(policyJSON), 0o600))
	t.Setenv(lpbsbatch.HostedSpeechPolicyPathEnv, policy)
	server, err := newServerFromRuntimePolicy()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Cleanup()) })
	router := server.Router()
	const cancelOperation = "00000000-0000-4000-8000-000000047505"
	var cancelDeletes, acceptedCancelDeletes, canceledPostRetries atomic.Int64
	var sttPendingReplies, ttsPendingReplies atomic.Int64
	lp := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		observed := &joinedSpeechStatus{ResponseWriter: w, status: http.StatusOK}
		router.ServeHTTP(observed, r)
		if r.URL.Path == hostedSTTBatchPath && r.Header.Get("Idempotency-Key") == cancelOperation {
			if r.Method == http.MethodDelete {
				cancelDeletes.Add(1)
				if observed.status == http.StatusNoContent {
					acceptedCancelDeletes.Add(1)
				}
			}
			if r.Method == http.MethodPost && observed.status == http.StatusGone {
				canceledPostRetries.Add(1)
			}
		}
		if testPendingReplay && observed.status == http.StatusServiceUnavailable && observed.Header().Get(lpbsbatch.StateHeader) == lpbsbatch.StatePending {
			switch r.Header.Get("Idempotency-Key") {
			case sttOperation:
				if sttPendingReplies.Add(1) == 1 {
					close(sttMayComplete)
				}
			case ttsOperation:
				if ttsPendingReplies.Add(1) == 1 {
					close(ttsMayComplete)
				}
			}
		}
		if observed.status >= 400 {
			t.Logf("LPBS method=%s path=%s status=%d: %s", r.Method, r.URL.Path, observed.status, observed.failure)
		}
	}))
	t.Cleanup(lp.Close)

	ctx := t.Context()
	user, err := server.userAuthService.GetOrCreateUser(ctx, "joined-hosted-speech@example.invalid")
	require.NoError(t, err)
	session, err := server.userAuthService.CreateSession(ctx, user, "127.0.0.1", "joined-hosted-composers")
	require.NoError(t, err)
	account, err := server.businessAccounts.ResolveForUser(ctx, user.ID, user.Email, "")
	require.NoError(t, err)
	db := server.primaryDB()
	_, err = db.ExecContext(ctx, `INSERT INTO subscriptions(subscription_id,customer_id,customer_email,business_account_id,status,plan_tier,price_id,bundle_key)
		VALUES('joined-hosted-fixture',$1,$2,$3,'active','free','price_joined_hosted_both','business_suite')`, user.ID, user.Email, account.ID)
	require.NoError(t, err)
	// The account wallet requires an explicit global meter alongside the app grant.
	_, err = db.ExecContext(ctx, `INSERT INTO subscription_tier_limits(tier_id,limit_type,limit_key,limit_value)
		VALUES('free','cost_based','ai_credits',50)`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO credit_funding_lots(business_account_id,source_kind,provider,provider_ref,livemode,settlement_state,granted,remaining,status)
		 VALUES($1,'paid','stripe','joined-hosted-synthetic-lot',FALSE,'settled',50,50,'open')`, account.ID)
	require.NoError(t, err)

	keys, err := server.userAuthService.PublicKeySet()
	require.NoError(t, err)
	jwks := filepath.Join(stage, "public-jwks.json")
	require.NoError(t, os.WriteFile(jwks, keys, 0o600))
	gateway := startJoinedGateway(t, filepath.Join(scenarios, "ai-gateway", "api"), jwks, issuer)
	if dispatchCountsOrigin == "" {
		dispatchCountsOrigin = gateway
	}
	gatewayPort, err := strconv.Atoi(checkLoopback(t, gateway).Port())
	require.NoError(t, err)
	peers := filepath.Join(runtimeHome, "peers")
	require.NoError(t, os.MkdirAll(peers, 0o700))
	record, err := json.Marshal(map[string]any{"schema_version": 1, "scenario": "ai-gateway", "owner_pid": os.Getpid(),
		"provides": []string{"api"}, "ports": map[string]int{"api": gatewayPort}})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(peers, "ai-gateway.json"), record, 0o600))
	resolvedGateway, err := discovery.ResolveScenarioURLDefault(ctx, "ai-gateway")
	require.NoError(t, err)
	require.Equal(t, gatewayPort, mustJoinedPort(t, resolvedGateway))

	const earlyCancelOperation = "00000000-0000-4000-8000-000000047506"
	commands := exec.CommandContext(ctx, "go", "test", "-race", "./internal/bootstrap", "-run", "^TestJourneyAudioToolsHostedBootstrap$", "-count=1", "-v", "-timeout", "2m")
	commands.Dir = filepath.Join(scenarios, "audio-tools", "api")
	commands.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off",
		"VROOLI_JOURNEY_BATCH_STT_DOOR="+lp.URL, "VROOLI_JOURNEY_BATCH_STT_TOKEN="+session.AccessToken,
		"VROOLI_JOURNEY_BATCH_STT_JWKS="+jwks, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer,
		"VROOLI_JOURNEY_BATCH_STT_OPERATION="+sttOperation, "VROOLI_JOURNEY_BATCH_TTS_OPERATION="+ttsOperation,
		"VROOLI_JOURNEY_BATCH_EARLY_CANCEL_OPERATION="+earlyCancelOperation,
		"VROOLI_JOURNEY_BATCH_CANCEL_OPERATION="+cancelOperation, "VROOLI_JOURNEY_BATCH_GATEWAY_URL="+dispatchCountsOrigin)
	if testPendingReplay {
		commands.Env = append(commands.Env, "VROOLI_JOURNEY_BATCH_PENDING_REPLAY=1")
	}
	output, err := commands.CombinedOutput()
	if err != nil {
		t.Logf("Gateway dispatch counts at failure: %v", joinedGatewayCounts(t, dispatchCountsOrigin))
	}
	// The child prints only synthetic output evidence, never its fixture session.
	require.NoError(t, err, "%s", output)
	var audioReceipt json.RawMessage
	for _, line := range strings.Split(string(output), "\n") {
		if payload, ok := strings.CutPrefix(line, "HOSTED_BOOTSTRAP_RECEIPT="); ok {
			require.True(t, json.Valid([]byte(payload)))
			audioReceipt = json.RawMessage(payload)
		}
	}
	require.NotEmpty(t, audioReceipt, "%s", output)
	var child struct {
		EarlyCanceledSTT string `json:"early_canceled_stt_operation"`
		ConcurrentReplay bool   `json:"concurrent_pending_replay"`
	}
	require.NoError(t, json.Unmarshal(audioReceipt, &child))
	require.Equal(t, earlyCancelOperation, child.EarlyCanceledSTT)
	if testPendingReplay {
		require.True(t, child.ConcurrentReplay)
		require.Positive(t, sttPendingReplies.Load())
		require.Positive(t, ttsPendingReplies.Load())
	}

	stats := joinedGatewayCounts(t, dispatchCountsOrigin)
	require.EqualValues(t, 2, stats["dispatch_count"])
	require.EqualValues(t, 1, stats["synthesis_dispatch_count"])
	require.EqualValues(t, 1, stats["speech_context_cancellations"])
	require.EqualValues(t, 2, cancelDeletes.Load())
	require.EqualValues(t, 2, acceptedCancelDeletes.Load())
	require.EqualValues(t, 1, canceledPostRetries.Load())

	type ledgerRow struct {
		Feature    string `json:"feature"`
		Operation  string `json:"operation"`
		Meter      string `json:"meter"`
		Units      int64  `json:"units"`
		Credits    int64  `json:"credits"`
		CostMicros int64  `json:"costMicros"`
	}
	var ledger []ledgerRow
	for _, expected := range []ledgerRow{
		{lpbsbatch.TranscriptionFeature, sttOperation, "joined-sample-v1", 16000, 2, 1},
		{lpbsbatch.PresetSynthesisFeature, ttsOperation, "joined-scalar-v1", 9, 2, 1},
	} {
		var actual ledgerRow
		require.NoError(t, db.QueryRowContext(ctx, `SELECT d.feature_id,d.operation_id,d.meter_version,d.processed_units,e.credits,e.cost_micros
		 FROM ai_batch_deliveries d JOIN business_account_usage_events e ON e.operation_id=d.operation_id
		 WHERE d.operation_id=$1 AND d.phase='delivered' AND e.business_account_id=$2 AND e.actor_identity=$3 AND e.app_bundle_key=$4`,
			expected.Operation, account.ID, user.ID, lpbsbatch.SpeechApp).
			Scan(&actual.Feature, &actual.Operation, &actual.Meter, &actual.Units, &actual.Credits, &actual.CostMicros))
		require.Equal(t, expected, actual)
		ledger = append(ledger, actual)
	}
	var deliveries, events, reservations, pending, allocations int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM ai_batch_deliveries),
	 (SELECT COUNT(*) FROM business_account_usage_events),
	 (SELECT COUNT(*) FROM business_account_credit_reservations),
	 (SELECT COUNT(*) FROM business_account_credit_reservations WHERE status='pending'),
	 (SELECT COUNT(*) FROM credit_lot_allocations)`).Scan(&deliveries, &events, &reservations, &pending, &allocations))
	require.Equal(t, []int{3, 2, 3, 0, 2}, []int{deliveries, events, reservations, pending, allocations})

	var cancelPhase, cancelHold, cancelResult string
	var cancelCredits, cancelCost, cancelUsageRows, cancelAllocations int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT d.phase,r.status,d.result_json,r.charged_amount,r.cost_micros,
		(SELECT COUNT(*) FROM business_account_usage_events WHERE operation_id=d.operation_id),
		(SELECT COUNT(*) FROM credit_lot_allocations WHERE operation_id=d.operation_id)
		FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id
		WHERE d.operation_id=$1 AND d.account_id=$2 AND d.actor_id=$3 AND d.feature_id=$4
		AND r.business_account_id=d.account_id AND r.actor_identity=d.actor_id AND NOT r.livemode`,
		cancelOperation, account.ID, user.ID, lpbsbatch.TranscriptionFeature).
		Scan(&cancelPhase, &cancelHold, &cancelResult, &cancelCredits, &cancelCost, &cancelUsageRows, &cancelAllocations))
	require.Equal(t, "released", cancelPhase)
	require.Equal(t, "released", cancelHold)
	require.Empty(t, cancelResult)
	require.Equal(t, []int{0, 0, 0, 0}, []int{cancelCredits, cancelCost, cancelUsageRows, cancelAllocations})

	postPreset := func(operation string) (int, string) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, lp.URL+hostedPresetBatchPath,
			strings.NewReader(`{"text":"fixture","voice":"af_heart","language":"","speed":1,"format":"wav"}`))
		require.NoError(t, err)
		req.Header.Set("Authorization", "Bearer "+session.AccessToken)
		req.Header.Set("Idempotency-Key", operation)
		req.Header.Set("Content-Type", "application/json")
		response, err := lp.Client().Do(req)
		require.NoError(t, err)
		defer response.Body.Close()
		body, err := io.ReadAll(io.LimitReader(response.Body, 1024))
		require.NoError(t, err)
		return response.StatusCode, string(body)
	}

	quoteEvidence := map[string]any{}
	if os.Getenv("VROOLI_JOURNEY_HOSTED_RUNTIME_RECEIPT") == "1" {
		status, body := postPreset(joinedHostedQuoteRefusalOperation)
		require.Equal(t, http.StatusBadGateway, status, "%s", body)
		retryStatus, retryBody := postPreset(joinedHostedQuoteRefusalOperation)
		require.Equal(t, http.StatusGone, retryStatus, "%s", retryBody)
		stats["spend_limit_refusals"] = 1
		require.Equal(t, stats, joinedGatewayCounts(t, dispatchCountsOrigin))
		var phase, reservation, prepared string
		var ceiling, charge, cost, usage, allocations int
		require.NoError(t, db.QueryRowContext(ctx, `SELECT d.phase,r.status,d.result_json,d.max_cost_micros,
			r.charged_amount,r.cost_micros,
			(SELECT COUNT(*) FROM business_account_usage_events WHERE operation_id=d.operation_id),
			(SELECT COUNT(*) FROM credit_lot_allocations WHERE operation_id=d.operation_id)
			FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id
			WHERE d.operation_id=$1`, joinedHostedQuoteRefusalOperation).
			Scan(&phase, &reservation, &prepared, &ceiling, &charge, &cost, &usage, &allocations))
		require.Equal(t, "released", phase)
		require.Equal(t, "released", reservation)
		require.Empty(t, prepared)
		require.Equal(t, []int{50, 0, 0, 0, 0}, []int{ceiling, charge, cost, usage, allocations})
		quoteEvidence = map[string]any{"ceilingMicros": ceiling, "quotedMicros": 51, "supplierPrebillRefusals": 1,
			"originalStatus": status, "exactRetryStatus": retryStatus, "charge": charge, "usageEvents": usage, "phase": phase}
	}

	// Two successful operations have spent four credits. The new two-credit
	// request only exceeds the young-account cap, with the wallet funded and
	// the entitlement and global meter otherwise unchanged.
	_, err = db.ExecContext(ctx, `INSERT INTO funding_source_policies
		(id,provider,source_kind,young_account_seconds,young_hold_seconds,young_cap_credits,mature_cap_credits)
		VALUES('joined-age-cap','stripe','paid',86400,0,5,50)`)
	require.NoError(t, err)
	lot, err := db.ExecContext(ctx, `UPDATE credit_funding_lots SET policy_id='joined-age-cap'
		WHERE business_account_id=$1 AND provider_ref='joined-hosted-synthetic-lot' AND remaining=46 AND NOT livemode`, account.ID)
	require.NoError(t, err)
	matched, err := lot.RowsAffected()
	require.NoError(t, err)
	require.EqualValues(t, 1, matched)

	const capOperation = "00000000-0000-4000-8000-000000047504"
	capStatus, capBody := postPreset(capOperation)
	var capReservations, capDeliveries, committedEvents, lotAllocations, availableCredits, chargedCredits, chargedMicros int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM business_account_credit_reservations WHERE id=$1),
		(SELECT COUNT(*) FROM ai_batch_deliveries WHERE operation_id=$1::text),
		(SELECT COUNT(*) FROM business_account_usage_events),
		(SELECT COUNT(*) FROM credit_lot_allocations),
		(SELECT remaining FROM credit_funding_lots WHERE business_account_id=$2 AND provider_ref='joined-hosted-synthetic-lot'),
		(SELECT SUM(credits) FROM business_account_usage_events),
		(SELECT SUM(cost_micros) FROM business_account_usage_events)`, capOperation, account.ID).
		Scan(&capReservations, &capDeliveries, &committedEvents, &lotAllocations, &availableCredits, &chargedCredits, &chargedMicros))
	require.Equal(t, []int{0, 0, 2, 2, 46, 4, 2}, []int{
		capReservations, capDeliveries, committedEvents, lotAllocations, availableCredits, chargedCredits, chargedMicros})
	require.Equal(t, stats, joinedGatewayCounts(t, dispatchCountsOrigin))
	require.Equal(t, http.StatusPaymentRequired, capStatus, "%s", capBody)
	require.JSONEq(t, `{"error":{"message":"insufficient credits"}}`, capBody)

	// Revoking only the feature grant leaves the human session valid.
	_, err = db.ExecContext(ctx, `UPDATE subscriptions SET price_id='price_joined_hosted_stt' WHERE subscription_id='joined-hosted-fixture'`)
	require.NoError(t, err)
	denied, deniedBody := postPreset("00000000-0000-4000-8000-000000047503")
	require.Equal(t, http.StatusForbidden, denied, "%s", deniedBody)
	require.Equal(t, stats, joinedGatewayCounts(t, dispatchCountsOrigin))
	var rejectedHolds int
	require.NoError(t, db.QueryRowContext(ctx, "SELECT COUNT(*) FROM business_account_credit_reservations WHERE id=$1",
		"00000000-0000-4000-8000-000000047503").Scan(&rejectedHolds))
	require.Zero(t, rejectedHolds)

	receipt, err := json.Marshal(map[string]any{"audioTools": audioReceipt, "ledger": ledger, "gatewayCounts": stats,
		"rejectedTTSStatus": denied, "rejectedCreditHolds": rejectedHolds, "pendingCreditHolds": pending,
		"fundingAgeCap": map[string]int{"status": capStatus, "holds": capReservations, "deliveries": capDeliveries,
			"settlements": committedEvents, "allocations": lotAllocations, "remainingCredits": availableCredits,
			"chargedCredits": chargedCredits, "chargedMicros": chargedMicros},
		"explicitCancel": map[string]any{"operation": cancelOperation, "phase": cancelPhase, "wallet": cancelHold,
			"credits": cancelCredits, "costMicros": cancelCost, "usageEvents": cancelUsageRows, "fundingAllocations": cancelAllocations,
			"acceptedDeletes": acceptedCancelDeletes.Load(), "gonePostRetries": canceledPostRetries.Load()},
		"fundingAllocations": allocations, "supplierQuoteRefusal": quoteEvidence,
		"pendingReplay": map[string]int64{"sttPendingReplies": sttPendingReplies.Load(), "ttsPendingReplies": ttsPendingReplies.Load()}})
	require.NoError(t, err)
	fmt.Printf("HOSTED_JOINED_RECEIPT=%s\n", receipt)
}

type joinedSpeechStatus struct {
	http.ResponseWriter
	status  int
	failure string
}

func (w *joinedSpeechStatus) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *joinedSpeechStatus) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *joinedSpeechStatus) Write(body []byte) (int, error) {
	if w.status >= 400 && len(body) <= 1024 {
		w.failure = string(body)
	}
	return w.ResponseWriter.Write(body)
}

const joinedHostedFixturePolicy = `{
  "version": 1,
  "transcription": {
    "provider": "fixture-stt", "model": "fixture-batch-stt-v1",
    "receipt_origin": "http://127.0.0.1:9",
    "meter_version": "joined-sample-v1", "units_per_credit": 8000, "max_cost_micros": 30,
    "work_timeout_seconds": 10, "delivery_window_seconds": 60
  },
  "preset_synthesis": {
    "provider": "fixture-tts", "model": "fixture-preset-tts-v1",
    "receipt_origin": "http://127.0.0.1:9",
    "meter_version": "joined-scalar-v1", "units_per_credit": 5, "max_cost_micros": 50,
    "work_timeout_seconds": 10, "delivery_window_seconds": 60,
    "voices": {"voice.neutral.default": "af_heart"}
  }
}`

func checkLoopback(t *testing.T, address string) *url.URL {
	t.Helper()
	target, err := url.Parse(address)
	require.NoError(t, err)
	require.True(t, target.Hostname() == "localhost" || net.ParseIP(target.Hostname()).IsLoopback(), "fixture endpoint must use loopback")
	return target
}

func mustJoinedPort(t *testing.T, address string) int {
	t.Helper()
	port, err := strconv.Atoi(checkLoopback(t, address).Port())
	require.NoError(t, err)
	return port
}

func startJoinedGateway(t *testing.T, directory, keys, issuer string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	command := exec.CommandContext(ctx, "go", "test", "-race", "./handlers/routing", "-run", "^TestJourneyGatewayBatchSTTServer$", "-v", "-count=1", "-timeout", "3m")
	command.Dir = directory
	command.Env = append(os.Environ(), "GOWORK=off", "GOPROXY=off",
		"VROOLI_JOURNEY_BATCH_STT_JWKS="+keys, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer)
	stdout, err := command.StdoutPipe()
	require.NoError(t, err)
	command.Stderr = command.Stdout
	require.NoError(t, command.Start())
	var base string
	t.Cleanup(func() {
		defer cancel()
		if base == "" {
			cancel()
		} else {
			client := &http.Client{Timeout: time.Second}
			response, err := client.Post(base+"/__journey/stop", "application/json", nil)
			if err != nil {
				cancel()
			} else {
				_ = response.Body.Close()
			}
		}
		if err := command.Wait(); err != nil {
			t.Errorf("Gateway composer fixture: %v", err)
		}
	})
	scanner := bufio.NewScanner(stdout)
	var startup []string
	for scanner.Scan() {
		line := scanner.Text()
		if endpoint, ok := strings.CutPrefix(line, "GATEWAY_URL="); ok {
			checkLoopback(t, endpoint)
			base = endpoint
			go func() { _, _ = io.Copy(io.Discard, stdout) }()
			return base
		}
		startup = append(startup, line)
	}
	t.Fatalf("Gateway composer fixture failed to start: %s", strings.Join(startup, "\n"))
	return ""
}

func joinedGatewayCounts(t *testing.T, gateway string) map[string]int64 {
	t.Helper()
	client := &http.Client{Timeout: time.Second}
	response, err := client.Get(gateway + "/__journey/dispatch-count")
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, http.StatusOK, response.StatusCode)
	var counts map[string]int64
	require.NoError(t, json.NewDecoder(response.Body).Decode(&counts))
	return counts
}
