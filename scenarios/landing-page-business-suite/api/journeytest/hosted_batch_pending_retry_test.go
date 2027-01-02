//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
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

func TestHostedBatchPendingHintRequiresExactReplayAcrossReplicas(t *testing.T) {
	fixture := newSpineDB(t)
	_, err := fixture.db.ExecContext(t.Context(), aidoor.BatchSchema())
	require.NoError(t, err)
	const operation = "00000000-0000-4000-8000-000000005095"
	const owner = "fixture-owner"
	var dispatches atomic.Int32
	entered, resume := make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if dispatches.Add(1) != 1 {
			t.Error("duplicate supplier dispatch")
			http.Error(w, "duplicate fixture dispatch", http.StatusConflict)
			return
		}
		close(entered)
		select {
		case <-resume:
		case <-r.Context().Done():
			return
		}
		_ = json.NewEncoder(w).Encode(aidoor.BatchResult{
			Text: "Synthetic speech.", Language: "en", Provider: "fixture-stt", Model: "fixture-model",
			ReceiptID: "fixture-provider-receipt", ProcessedSamples: 16000, CostMicros: 1,
		})
	}))
	t.Cleanup(gateway.Close)

	replica := func() *httptest.Server {
		t.Helper()
		pool, err := sql.Open("postgres", fixture.dbURL)
		require.NoError(t, err)
		pool.SetMaxOpenConns(4)
		t.Cleanup(func() { _ = pool.Close() })
		live := false
		wallet := commerce.NewBusinessAccountUsageService(commerce.BusinessAccountUsageOptions{
			DB: pool, Limits: commerce.NewLimitsService(pool, "postgres", nil), Dialect: "postgres", LiveMode: &live,
		})
		door := &aidoor.BatchDoor{
			Door:  &aidoor.Door{Wallet: wallet, GatewayURL: gateway.URL},
			Store: aidoor.BatchStore{DB: pool},
			Features: map[string]aidoor.BatchFeature{lpbsbatch.TranscriptionFeature: {
				AppKey: lpbsbatch.SpeechApp, MeterVersion: "fixture-samples-v1", UnitsPerCredit: 8000,
				InputUnits: fixturePCMUnits, MaxInputBytes: lpbsbatch.MaxLPBSRequestBytes, MaxCostMicros: 10,
			}},
			Authenticate: func(r *http.Request, _, _ string) (aidoor.BatchActor, error) {
				switch consumeridentity.RequestAccessToken(r) {
				case owner:
					return aidoor.BatchActor{Account: "account", Actor: "actor", Tier: "free"}, nil
				case "fixture-other-actor":
					return aidoor.BatchActor{Account: "account", Actor: "other-actor", Tier: "free"}, nil
				case "fixture-other-account":
					return aidoor.BatchActor{Account: "other-account", Actor: "actor", Tier: "free"}, nil
				case "fixture-outage":
					return aidoor.BatchActor{}, errors.New("fixture entitlement authority unavailable")
				default:
					return aidoor.BatchActor{}, aidoor.ErrBatchUnauthenticated
				}
			},
			Sign: func(consumeridentity.CreditAssertionExpectation) (string, error) {
				return "synthetic-fixture-assertion", nil
			},
			WorkTimeout: 15 * time.Second, DeliveryWindow: time.Minute,
		}
		server := httptest.NewServer(door)
		t.Cleanup(server.Close)
		return server
	}
	first, second := replica(), replica()
	defer release()
	client := &http.Client{Timeout: 18 * time.Second}
	type reply struct {
		status int
		header http.Header
		body   []byte
		err    error
	}
	send := func(replica *httptest.Server, method, suffix, bearer string, input any) reply {
		body, err := json.Marshal(input)
		if err != nil {
			return reply{err: err}
		}
		req, err := http.NewRequestWithContext(t.Context(), method, replica.URL+batchFeaturePath+suffix, bytes.NewReader(body))
		if err != nil {
			return reply{err: err}
		}
		req.Header.Set("Idempotency-Key", operation)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		result, err := client.Do(req)
		if err != nil {
			return reply{err: err}
		}
		defer result.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(result.Body, 1<<20))
		return reply{status: result.StatusCode, header: result.Header, body: raw, err: err}
	}
	check := func(result reply, status int, state string) []byte {
		t.Helper()
		require.NoError(t, result.err)
		require.Equal(t, status, result.status, string(result.body))
		if state == "" {
			require.Empty(t, result.header.Values(lpbsbatch.StateHeader), string(result.body))
		} else {
			require.Equal(t, []string{state}, result.header.Values(lpbsbatch.StateHeader), string(result.body))
		}
		require.Equal(t, "no-store", result.header.Get("Cache-Control"))
		require.Empty(t, result.header.Values("Retry-After"))
		return result.body
	}
	payload := pcmBatch(0, 16000)
	firstReply := make(chan reply, 1)
	go func() { firstReply <- send(first, http.MethodPost, "", owner, payload) }()
	awaitTransportSignal(t, entered, "first replica dispatch reached blocked synthetic supplier")
	assertBatchRecoveryState(t, fixture.db, operation, "running", "pending", 0)

	pending := check(send(second, http.MethodPost, "", owner, payload), http.StatusServiceUnavailable, lpbsbatch.StatePending)
	require.JSONEq(t, `{"error":{"message":"batch execution pending"}}`, string(pending))
	check(send(second, http.MethodPost, "", owner, pcmBatch(1, 16000)), http.StatusConflict, "")
	check(send(second, http.MethodPost, "", "fixture-other-actor", payload), http.StatusConflict, "")
	check(send(second, http.MethodPost, "", "fixture-other-account", payload), http.StatusConflict, "")
	check(send(second, http.MethodPost, "", "", payload), http.StatusUnauthorized, "")
	outage := check(send(second, http.MethodPost, "", "fixture-outage", payload), http.StatusServiceUnavailable, "")
	require.JSONEq(t, `{"error":{"message":"batch entitlement authority unavailable"}}`, string(outage))
	check(send(second, http.MethodPost, "/ack", owner, map[string]string{"receipt_id": "unknown"}), http.StatusConflict, "")
	require.EqualValues(t, 1, dispatches.Load())

	release()
	initial := check(<-firstReply, http.StatusOK, "")
	assertBatchRecoveryState(t, fixture.db, operation, "ready", "pending", 0)
	prepared := check(send(second, http.MethodPost, "", owner, payload), http.StatusOK, "")
	require.JSONEq(t, string(initial), string(prepared))
	var receipt aidoor.BatchResult
	require.NoError(t, json.Unmarshal(prepared, &receipt))
	require.NotEmpty(t, receipt.ReceiptID)
	ack := map[string]string{"receipt_id": receipt.ReceiptID}
	check(send(second, http.MethodPost, "/ack", owner, ack), http.StatusNoContent, "")
	check(send(first, http.MethodPost, "/ack", owner, ack), http.StatusNoContent, "")
	delivered := check(send(second, http.MethodPost, "", owner, payload), http.StatusOK, "")
	require.JSONEq(t, string(prepared), string(delivered))
	check(send(second, http.MethodDelete, "", owner, nil), http.StatusConflict, "")
	_, err = fixture.db.ExecContext(t.Context(), `UPDATE ai_batch_deliveries
		SET expires_at=statement_timestamp()-interval '1 second' WHERE operation_id=$1`, operation)
	require.NoError(t, err)
	check(send(second, http.MethodPost, "", owner, payload), http.StatusGone, "")
	assertBatchRecoveryState(t, fixture.db, operation, "delivered", "finalized", 1)
	assertBatchLedger(t, fixture, 1, 2)
	require.EqualValues(t, 1, dispatches.Load())
	t.Log("exact running replay preserved 503 and returned pending; unrelated errors and terminal replay had no hint; two acknowledgements settled one dispatch")
}
