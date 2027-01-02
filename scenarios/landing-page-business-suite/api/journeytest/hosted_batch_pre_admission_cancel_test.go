//go:build lpbs_qualification

package journeytest

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
	"landing-page-business-suite-api/internal/aidoor"
	"landing-page-business-suite-api/internal/commerce"
)

func TestHostedBatchCancellationBeforeAdmission(t *testing.T) {
	fixture := newSpineDB(t)
	_, err := fixture.db.ExecContext(t.Context(), aidoor.BatchSchema())
	require.NoError(t, err)
	openReplica := func(name string) *sql.DB {
		t.Helper()
		endpoint, err := url.Parse(fixture.dbURL)
		require.NoError(t, err)
		query := endpoint.Query()
		query.Set("application_name", name)
		endpoint.RawQuery = query.Encode()
		replica, err := sql.Open("postgres", endpoint.String())
		require.NoError(t, err)
		t.Cleanup(func() { _ = replica.Close() })
		return replica
	}
	replicaDB := openReplica("at5-replica-delete")

	var dispatches atomic.Int64
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		dispatches.Add(1)
		_ = json.NewEncoder(w).Encode(aidoor.BatchResult{
			Text: "Fixture speech.", Language: "en", Provider: "fixture-stt", Model: "fixture-model",
			ReceiptID: "fixture-provider-receipt", ProcessedSamples: 16000, CostMicros: 1,
		})
	}))
	t.Cleanup(gateway.Close)

	validate := func(raw json.RawMessage) (int64, error) {
		input, err := lpbsbatch.DecodeTranscriptionInput(raw)
		if err != nil {
			return 0, err
		}
		units, err := input.Units()
		return int64(units), err
	}
	const alternate = "fixture-stt-alternate"
	newDoor := func(db *sql.DB, live bool, app, account, actor string, input func(json.RawMessage) (int64, error)) *aidoor.BatchDoor {
		feature := aidoor.BatchFeature{
			AppKey: app, MeterVersion: "fixture-stt-meter", UnitsPerCredit: 8000,
			MaxInputBytes: lpbsbatch.MaxLPBSRequestBytes, MaxCostMicros: 10, InputUnits: input,
		}
		wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
			DB: db, Limits: commerce.NewLimitsService(db, "postgres", nil), Dialect: "postgres", LiveMode: &live,
		})
		return &aidoor.BatchDoor{
			Door:     &aidoor.Door{Wallet: wallet, GatewayURL: gateway.URL},
			Store:    aidoor.BatchStore{DB: db},
			Features: map[string]aidoor.BatchFeature{lpbsbatch.TranscriptionFeature: feature, alternate: feature},
			Authenticate: func(r *http.Request, _, _ string) (aidoor.BatchActor, error) {
				if r.Header.Get("Authorization") != "Bearer fixture-authority" {
					return aidoor.BatchActor{}, aidoor.ErrBatchUnauthenticated
				}
				return aidoor.BatchActor{Account: account, Actor: actor, Tier: "free"}, nil
			},
			Sign: func(consumeridentity.CreditAssertionExpectation) (string, error) {
				return "fixture-gateway-assertion", nil
			},
			DeliveryWindow: time.Minute, WorkTimeout: 2 * time.Second,
		}
	}
	serve := func(door *aidoor.BatchDoor) string {
		server := httptest.NewServer(door)
		t.Cleanup(server.Close)
		return server.URL
	}
	type reply struct {
		code int
		body []byte
		err  error
	}
	request := func(base, method, path, operation string, payload any) reply {
		code, body, err := requestBatchFixture(base, method, path, "fixture-authority", operation, payload)
		return reply{code, body, err}
	}
	canceled := "00000000-0000-4000-8000-000000005071"
	gateEntered, gateContinue := make(chan struct{}), make(chan struct{})
	var openGate sync.Once
	releaseGate := func() { openGate.Do(func() { close(gateContinue) }) }
	defer releaseGate()
	first := serve(newDoor(fixture.db, false, lpbsbatch.SpeechApp, "account", "actor", func(raw json.RawMessage) (int64, error) {
		close(gateEntered)
		<-gateContinue
		return validate(raw)
	}))
	secondDoor := newDoor(replicaDB, false, lpbsbatch.SpeechApp, "account", "actor", validate)
	second := serve(secondDoor)
	payload := lpbsbatch.TranscriptionInput{
		Audio: make([]byte, 2*lpbsbatch.TranscriptionRate), Format: lpbsbatch.PCM16Format, SampleRateHz: lpbsbatch.TranscriptionRate,
	}
	started := make(chan reply, 1)
	go func() { started <- request(first, http.MethodPost, batchFeaturePath, canceled, payload) }()
	select {
	case <-gateEntered:
	case <-time.After(3 * time.Second):
		t.Fatal("the first replica did not reach validation")
	}
	before := request(second, http.MethodDelete, batchFeaturePath, canceled, nil)
	require.NoError(t, before.err)
	releaseGate()
	result := <-started
	require.NoError(t, result.err)
	t.Logf("cancellation before first reservation returned DELETE %d, POST %d, provider dispatches %d", before.code, result.code, dispatches.Load())
	require.Equal(t, http.StatusNoContent, before.code, string(before.body))
	require.Equal(t, http.StatusGone, result.code, string(result.body))
	require.Zero(t, dispatches.Load())
	assertNoAdmission := func(id string) {
		t.Helper()
		var holds, deliveries, events int
		require.NoError(t, fixture.db.QueryRowContext(t.Context(), `
			SELECT (SELECT COUNT(*) FROM business_account_credit_reservations WHERE id=$1::text::uuid),
				(SELECT COUNT(*) FROM ai_batch_deliveries WHERE operation_id=$1),
				(SELECT COUNT(*) FROM business_account_usage_events WHERE operation_id=$1)`, id).Scan(&holds, &deliveries, &events))
		require.Equal(t, []int{0, 0, 0}, []int{holds, deliveries, events})
	}
	assertNoAdmission(canceled)
	expiry := func() time.Time {
		t.Helper()
		var at time.Time
		require.NoError(t, fixture.db.QueryRowContext(t.Context(),
			`SELECT expires_at FROM ai_batch_pre_admission_cancellations WHERE operation_id=$1`, canceled).Scan(&at))
		return at
	}
	originalExpiry := expiry()
	require.Greater(t, time.Until(originalExpiry), 9*time.Minute)
	require.LessOrEqual(t, time.Until(originalExpiry), 10*time.Minute)
	expect := func(response reply, status int) {
		t.Helper()
		require.NoError(t, response.err)
		require.Equal(t, status, response.code, string(response.body))
	}
	expect(request(first, http.MethodDelete, batchFeaturePath, canceled, nil), http.StatusNoContent)
	require.Equal(t, originalExpiry, expiry(), "an active cancellation retry cannot extend retention")
	expect(request(second, http.MethodPost, batchFeaturePath, canceled, payload), http.StatusGone)
	assertNoAdmission(canceled)
	require.Zero(t, dispatches.Load())

	const unrelated = "00000000-0000-4000-8000-000000005072"
	oppositeMode := newDoor(replicaDB, true, lpbsbatch.SpeechApp, "account", "actor", validate)
	foreign := []struct {
		base string
		path string
	}{
		{serve(newDoor(replicaDB, false, lpbsbatch.SpeechApp, "account", "other-actor", validate)), batchFeaturePath},
		{serve(newDoor(replicaDB, false, lpbsbatch.SpeechApp, "other-account", "actor", validate)), batchFeaturePath},
		{serve(newDoor(replicaDB, false, "other-app", "account", "actor", validate)), batchFeaturePath},
		{second, "/api/v1/features/" + alternate + "/batch"},
		{serve(oppositeMode), batchFeaturePath},
	}
	for _, other := range foreign {
		expect(request(other.base, http.MethodDelete, other.path, unrelated, nil), http.StatusNoContent)
	}
	assertNoAdmission(unrelated)
	prepared := request(second, http.MethodPost, batchFeaturePath, unrelated, payload)
	expect(prepared, http.StatusOK)
	require.EqualValues(t, 1, dispatches.Load())
	assertBatchRecoveryState(t, fixture.db, unrelated, "ready", "pending", 0)
	for _, other := range foreign {
		expect(request(other.base, http.MethodDelete, other.path, unrelated, nil), http.StatusConflict)
		expect(request(other.base, http.MethodPost, other.path, unrelated, payload), http.StatusConflict)
	}
	var receipt aidoor.BatchResult
	require.NoError(t, json.Unmarshal(prepared.body, &receipt))
	expect(request(second, http.MethodPost, batchFeaturePath+"/ack", unrelated, map[string]string{"receipt_id": receipt.ReceiptID}), http.StatusNoContent)
	expect(request(second, http.MethodDelete, batchFeaturePath, unrelated, nil), http.StatusConflict)
	assertBatchRecoveryState(t, fixture.db, unrelated, "delivered", "finalized", 1)
	t.Log("foreign pre-admission cancellations left original owner dispatch available; the admitted and acknowledged operation retained wallet-based conflicts")

	// Stall the cancellation INSERT before it is visible. A second connection
	// must wait for that DELETE transaction before it can attempt admission.
	const contended = "00000000-0000-4000-8000-000000005074"
	_, err = fixture.db.ExecContext(t.Context(), `
		CREATE FUNCTION wait_in_pre_cancel_fixture() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF NEW.operation_id='00000000-0000-4000-8000-000000005074' THEN
				PERFORM pg_advisory_xact_lock(571074);
			END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER wait_in_pre_cancel_fixture BEFORE INSERT ON ai_batch_pre_admission_cancellations
		FOR EACH ROW EXECUTE FUNCTION wait_in_pre_cancel_fixture()`)
	require.NoError(t, err)
	control, err := fixture.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer control.Rollback()
	_, err = control.ExecContext(t.Context(), `SELECT pg_advisory_xact_lock(571074)`)
	require.NoError(t, err)
	waitForSQL := func(instance, query string) {
		t.Helper()
		require.Eventually(t, func() bool {
			var waiting bool
			err := fixture.db.QueryRowContext(t.Context(), `
				SELECT EXISTS(SELECT 1 FROM pg_stat_activity
				WHERE application_name=$1 AND wait_event_type='Lock' AND query LIKE $2)`, instance, query).Scan(&waiting)
			return err == nil && waiting
		}, 2*time.Second, 15*time.Millisecond)
	}
	pendingDelete := make(chan reply, 1)
	go func() { pendingDelete <- request(second, http.MethodDelete, batchFeaturePath, contended, nil) }()
	waitForSQL("at5-replica-delete", "%INSERT INTO ai_batch_pre_admission_cancellations%")
	concurrent := serve(newDoor(openReplica("at5-replica-post"), false, lpbsbatch.SpeechApp, "account", "actor", validate))
	pendingPost := make(chan reply, 1)
	go func() { pendingPost <- request(concurrent, http.MethodPost, batchFeaturePath, contended, payload) }()
	waitForSQL("at5-replica-post", "%pg_advisory_xact_lock%ai-batch-operation/%")
	require.NoError(t, control.Rollback())
	expect(<-pendingDelete, http.StatusNoContent)
	expect(<-pendingPost, http.StatusGone)
	assertNoAdmission(contended)
	require.EqualValues(t, 1, dispatches.Load())
	t.Log("PostgreSQL observed the second replica waiting for the first replica's uncommitted cancellation before admission")

	const unauthenticated = "00000000-0000-4000-8000-000000005073"
	status, _, err := requestBatchFixture(second, http.MethodDelete, batchFeaturePath, "wrong-authority", unauthenticated, nil)
	require.NoError(t, err)
	require.Equal(t, http.StatusUnauthorized, status)
	var cancellationCount int
	require.NoError(t, fixture.db.QueryRowContext(t.Context(), `
		SELECT COUNT(*) FROM ai_batch_pre_admission_cancellations WHERE operation_id=$1`, unauthenticated).Scan(&cancellationCount))
	require.Zero(t, cancellationCount)
	_, err = fixture.db.ExecContext(t.Context(), `UPDATE ai_batch_pre_admission_cancellations SET expires_at=NOW()-INTERVAL '1 second'`)
	require.NoError(t, err)
	require.NoError(t, secondDoor.RecoverPending(t.Context()))
	require.NoError(t, fixture.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM ai_batch_pre_admission_cancellations WHERE NOT livemode`).Scan(&cancellationCount))
	require.Zero(t, cancellationCount)
	require.NoError(t, fixture.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM ai_batch_pre_admission_cancellations WHERE livemode`).Scan(&cancellationCount))
	require.Equal(t, 1, cancellationCount)
	require.NoError(t, oppositeMode.RecoverPending(t.Context()))
	require.NoError(t, fixture.db.QueryRowContext(t.Context(), `SELECT COUNT(*) FROM ai_batch_pre_admission_cancellations`).Scan(&cancellationCount))
	require.Zero(t, cancellationCount)
	assertNoAdmission(canceled)
	require.EqualValues(t, 1, dispatches.Load())
	t.Log("cancel retries kept the original retention deadline; mode-scoped recovery erased expired fences")
}
