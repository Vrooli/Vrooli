//go:build lpbs_qualification

package journeytest

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/commerce"
)

func TestHostedBatchRecoveryDrainsPastLockedDelivery(t *testing.T) {
	db := newSpineDB(t).db
	_, err := db.Exec(aidoor.BatchSchema())
	require.NoError(t, err)
	_, err = db.Exec(`
		WITH holds AS (
			INSERT INTO business_account_credit_reservations
				(id,business_account_id,actor_identity,billing_period,limit_key,reserved_amount,status,expires_at,app_bundle_key,livemode)
			SELECT gen_random_uuid(),'account','actor',to_char(NOW(),'YYYY-MM'),'ai_credits',1,'pending',
			       NOW()+INTERVAL '5 minutes','audio-tools',FALSE FROM generate_series(1,103)
			RETURNING id
		)
		INSERT INTO ai_batch_deliveries
			(operation_id,account_id,actor_id,app_key,feature_id,input_sha256,meter_version,units_per_credit,units,reserved_credits,max_cost_micros,phase,result_json,expires_at)
		SELECT id::text,'account','actor','audio-tools','audio-tools.stt','fixture','fixture',1,1,1,1,
		       'ready','{"text":"test fixture"}',NOW()-INTERVAL '1 minute' FROM holds`)
	require.NoError(t, err)

	lock, err := db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer lock.Rollback()
	var lockedID string
	require.NoError(t, lock.QueryRow(`SELECT operation_id FROM ai_batch_deliveries ORDER BY operation_id LIMIT 1 FOR UPDATE`).Scan(&lockedID))

	live := false
	worker := &aidoor.BatchDoor{
		Door:  &aidoor.Door{Wallet: commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{DB: db, LiveMode: &live})},
		Store: aidoor.BatchStore{DB: db},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	require.NoError(t, worker.RecoverPending(ctx))

	var released, untouched, debits int
	require.NoError(t, db.QueryRow(`SELECT COUNT(*) FILTER (WHERE phase='released' AND result_json='' AND r.status='released'),
		COUNT(*) FILTER (WHERE operation_id=$1 AND phase='ready' AND result_json<>'' AND recovery_attempted_at IS NULL AND r.status='pending'),
		(SELECT COUNT(*) FROM business_account_usage_events)
		FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id`, lockedID).
		Scan(&released, &untouched, &debits))
	require.Equal(t, 102, released)
	require.Equal(t, 1, untouched)
	require.Zero(t, debits)
	require.NoError(t, lock.Rollback())

	_, err = db.Exec(`UPDATE ai_batch_deliveries SET
		recovery_claim_until=statement_timestamp()+INTERVAL '20 seconds',
		recovery_attempted_at=statement_timestamp() WHERE operation_id=$1`, lockedID)
	require.NoError(t, err)
	require.NoError(t, worker.RecoverPending(ctx))
	assertBatchRecoveryState(t, db, lockedID, "ready", "pending", 0)

	_, err = db.Exec(`UPDATE ai_batch_deliveries SET
		recovery_claim_until=statement_timestamp()-INTERVAL '1 microsecond' WHERE operation_id=$1`, lockedID)
	require.NoError(t, err)
	require.NoError(t, worker.RecoverPending(ctx))
	assertBatchRecoveryState(t, db, lockedID, "released", "released", 0)
	var claim sql.NullTime
	require.NoError(t, db.QueryRow(`SELECT recovery_claim_until FROM ai_batch_deliveries WHERE operation_id=$1`, lockedID).Scan(&claim))
	require.False(t, claim.Valid, "completed recovery must clear its claim")
}

func testBatchRecoveryRestart(t *testing.T, fixture *spine, server *httptest.Server, wallet *commerce.BusinessAccountUsageService, token, gateway string) {
	db := fixture.db
	_, err := db.Exec(`UPDATE subscription_tier_limits SET limit_value=40 WHERE tier_id='free' AND limit_key='ai_credits'`)
	require.NoError(t, err)
	const (
		beforeWallet = "00000000-0000-4000-8000-000000005010"
		afterWallet  = "00000000-0000-4000-8000-000000005011"
		abandoned    = "00000000-0000-4000-8000-000000005012"
	)
	request := func(method, path, id string, value any, status int) []byte {
		t.Helper()
		got, body, err := requestBatchFixture(server.URL, method, path, token, id, value)
		require.NoError(t, err)
		require.Equal(t, status, got, string(body))
		return body
	}
	var transcript, wav aidoor.BatchResult
	require.NoError(t, json.Unmarshal(request("POST", batchFeaturePath, beforeWallet, pcmBatch(0, 16000), 200), &transcript))
	require.NoError(t, json.Unmarshal(request("POST", presetFeaturePath, afterWallet, presetBatch("Café prêt", "af_heart"), 200), &wav))
	request("POST", presetFeaturePath, abandoned, presetBatch("Café prêt", "af_heart"), 200)
	dispatches := batchDispatchStats(t, gateway)

	var originalExpiry time.Time
	require.NoError(t, db.QueryRow(`UPDATE business_account_credit_reservations SET expires_at=NOW()+INTERVAL '3 seconds'
		WHERE id=$1 RETURNING expires_at`, beforeWallet).Scan(&originalExpiry))
	// Crash points bracket the wallet commit. These triggers are installed
	// only in the journey's disposable Postgres database.
	_, err = db.Exec(`
		CREATE FUNCTION fail_batch_wallet() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.id='00000000-0000-4000-8000-000000005010' AND NEW.status='finalized' THEN
				RAISE EXCEPTION 'fixture interruption before wallet commit';
			END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER fail_batch_wallet BEFORE UPDATE ON business_account_credit_reservations
			FOR EACH ROW EXECUTE FUNCTION fail_batch_wallet();
		CREATE FUNCTION fail_batch_completion() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.operation_id='00000000-0000-4000-8000-000000005011' AND NEW.phase='delivered' THEN
				RAISE EXCEPTION 'fixture interruption after wallet commit';
			END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER fail_batch_completion BEFORE UPDATE ON ai_batch_deliveries
			FOR EACH ROW EXECUTE FUNCTION fail_batch_completion();`)
	require.NoError(t, err)
	request("POST", batchFeaturePath+"/ack", beforeWallet, map[string]string{"receipt_id": transcript.ReceiptID}, 503)
	request("POST", presetFeaturePath+"/ack", afterWallet, map[string]string{"receipt_id": wav.ReceiptID}, 503)
	request("DELETE", batchFeaturePath, beforeWallet, nil, 409)
	assertBatchRecoveryState(t, db, beforeWallet, "acking", "pending", 0)
	assertBatchRecoveryState(t, db, afterWallet, "acking", "finalized", 1)
	server.Close()

	// The expired transcript must be deleted even while settlement fails.
	_, err = db.Exec(`UPDATE ai_batch_deliveries SET expires_at=NOW()-INTERVAL '1 second' WHERE operation_id=$1`, beforeWallet)
	require.NoError(t, err)
	_, err = db.Exec(`DROP TRIGGER fail_batch_completion ON ai_batch_deliveries`)
	require.NoError(t, err)
	startBatchRecoveryWorker(t, fixture.dbURL)
	require.Eventually(t, func() bool {
		var transcriptLength int
		var presetPhase string
		err := db.QueryRow(`SELECT LENGTH(result_json) FROM ai_batch_deliveries WHERE operation_id=$1`, beforeWallet).Scan(&transcriptLength)
		readErr := db.QueryRow(`SELECT phase FROM ai_batch_deliveries WHERE operation_id=$1`, afterWallet).Scan(&presetPhase)
		return err == nil && readErr == nil && transcriptLength == 0 && presetPhase == "delivered"
	}, 8*time.Second, 30*time.Millisecond)
	assertBatchRecoveryState(t, db, abandoned, "ready", "pending", 0)
	require.Eventually(t, func() bool { return time.Now().After(originalExpiry) }, 5*time.Second, 30*time.Millisecond)
	_, err = wallet.CleanupExpiredReservations(t.Context())
	require.NoError(t, err)
	assertBatchRecoveryState(t, db, beforeWallet, "acking", "pending", 0)
	assertBatchRecoveryState(t, db, afterWallet, "delivered", "finalized", 1)
	var retained bool
	require.NoError(t, db.QueryRow(`SELECT expires_at>NOW()+INTERVAL '1 year' FROM business_account_credit_reservations WHERE id=$1`, beforeWallet).Scan(&retained))
	require.True(t, retained, "a committed acknowledgement must survive the original wallet expiry")

	_, err = db.Exec(`UPDATE ai_batch_deliveries SET expires_at=NOW()-INTERVAL '1 second' WHERE operation_id=$1`, abandoned)
	require.NoError(t, err)
	require.Eventually(t, func() bool {
		var phase string
		err := db.QueryRow(`SELECT phase FROM ai_batch_deliveries WHERE operation_id=$1`, abandoned).Scan(&phase)
		return err == nil && phase == "released"
	}, 5*time.Second, 30*time.Millisecond)
	_, err = db.Exec(`DROP TRIGGER fail_batch_wallet ON business_account_credit_reservations`)
	require.NoError(t, err)
	// The restarted owner and another worker may both observe the unsettled
	// acknowledgement. Both use the same exact wallet operation identity.
	another := &aidoor.BatchDoor{Door: &aidoor.Door{Wallet: wallet}, Store: aidoor.BatchStore{DB: db}}
	require.NoError(t, another.RecoverPending(t.Context()))
	require.Eventually(t, func() bool {
		var complete int
		err := db.QueryRow(`SELECT COUNT(*) FROM ai_batch_deliveries WHERE (operation_id=$1 AND phase='delivered')
			OR (operation_id=$2 AND phase='released')`, beforeWallet, abandoned).Scan(&complete)
		return err == nil && complete == 2
	}, 5*time.Second, 30*time.Millisecond)
	assertBatchRecoveryState(t, db, beforeWallet, "delivered", "finalized", 1)
	assertBatchRecoveryState(t, db, afterWallet, "delivered", "finalized", 1)
	assertBatchRecoveryState(t, db, abandoned, "released", "released", 0)
	var billed, allocated, remaining int
	require.NoError(t, db.QueryRow(`SELECT
		(SELECT COALESCE(SUM(credits),0) FROM business_account_usage_events WHERE business_account_id='account'),
		(SELECT COALESCE(SUM(credits),0) FROM credit_lot_allocations),
		(SELECT COALESCE(SUM(remaining),0) FROM credit_funding_lots WHERE business_account_id='account')`).Scan(&billed, &allocated, &remaining))
	require.Equal(t, 8, billed, "only the four complete fixtures should settle")
	require.Equal(t, billed, allocated)
	require.Equal(t, 10000-billed, remaining)
	require.Equal(t, dispatches, batchDispatchStats(t, gateway), "recovery must never dispatch a provider")
	t.Log("batch recovery restarted from Postgres: retained acknowledgement, no premature wallet expiry, two exact settlements, one unused hold released")
}

func assertBatchRecoveryState(t *testing.T, db *sql.DB, id, batchPhase, walletStatus string, wantEvents int) {
	t.Helper()
	var phase, status string
	var count int
	require.NoError(t, db.QueryRow(`SELECT d.phase,r.status,(SELECT COUNT(*) FROM business_account_usage_events e WHERE e.operation_id::text=d.operation_id)
		FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id WHERE d.operation_id=$1`, id).
		Scan(&phase, &status, &count))
	require.Equal(t, batchPhase, phase)
	require.Equal(t, walletStatus, status)
	require.Equal(t, wantEvents, count)
}

func startBatchRecoveryWorker(t *testing.T, dsn string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	binary := filepath.Join(t.TempDir(), "batch-recovery.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", binary, "./journeytest")
	build.Dir = ".."
	build.Env = append(os.Environ(), "GOWORK=off")
	buildOutput, err := build.CombinedOutput()
	require.NoError(t, err, string(buildOutput))
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHostedBatchRecoveryWorkerProcess$", "-test.v", "-test.timeout=2m")
	cmd.Env = append(os.Environ(), "VROOLI_JOURNEY_BATCH_RECOVERY_DSN="+dsn)
	input, err := cmd.StdinPipe()
	require.NoError(t, err)
	output, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = cmd.Stdout
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		defer cancel()
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("batch recovery worker: %v", err)
		}
	})
	scanner := bufio.NewScanner(output)
	var startup []string
	for scanner.Scan() {
		if scanner.Text() == "batch recovery worker started" {
			go func() { _, _ = io.Copy(io.Discard, output) }()
			return
		}
		startup = append(startup, scanner.Text())
	}
	t.Fatalf("batch recovery worker did not start: %s", strings.Join(startup, "\n"))
}

func TestHostedBatchRecoveryWorkerProcess(t *testing.T) {
	dsn := os.Getenv("VROOLI_JOURNEY_BATCH_RECOVERY_DSN")
	if dsn == "" {
		t.Skip("helper invoked by the isolated LPBS restart journey")
	}
	endpoint, err := url.Parse(dsn)
	require.NoError(t, err)
	require.Equal(t, "postgres", endpoint.Scheme)
	require.Regexp(t, `^/journey_[1-9][0-9]*$`, endpoint.Path)
	require.True(t, endpoint.Hostname() == "localhost" || net.ParseIP(endpoint.Hostname()).IsLoopback(),
		"fixture database must use loopback")
	require.True(t, strings.EqualFold(endpoint.User.Username(), "journey"), "fixture database user is required")
	db, err := sql.Open("postgres", dsn)
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, db.PingContext(t.Context()))
	testMode := false
	wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{DB: db, Dialect: "postgres", LiveMode: &testMode})
	worker := &aidoor.BatchDoor{Door: &aidoor.Door{Wallet: wallet}, Store: aidoor.BatchStore{DB: db}}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		worker.RunRecovery(ctx, 25*time.Millisecond, func(err error) { t.Log(err) })
	}()
	fmt.Println("batch recovery worker started")
	_, _ = io.Copy(io.Discard, os.Stdin)
	stop()
	<-done
}
