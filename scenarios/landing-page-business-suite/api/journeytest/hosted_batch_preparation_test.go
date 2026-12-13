//go:build lpbs_qualification

package journeytest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"landing-page-business-suite-api/internal/aidoor"
)

type batchGatewayResponseGate struct {
	http.RoundTripper
	received chan struct{}
	proceed  chan struct{}
	first    atomic.Bool
}

func (gate *batchGatewayResponseGate) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := gate.RoundTripper.RoundTrip(r)
	if err != nil || response.StatusCode != http.StatusOK || !gate.first.CompareAndSwap(false, true) {
		return response, err
	}
	// Read the actual terminal supplier response before holding its delivery to
	// the LPBS process. The owner still runs its normal signed dispatch path.
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return nil, err
	}
	close(gate.received)
	select {
	case <-gate.proceed:
	case <-r.Context().Done():
		return nil, r.Context().Err()
	}
	response.Body = io.NopCloser(bytes.NewReader(body))
	return response, nil
}

func testBatchPreparationExpiresWhileBlocked(t *testing.T, spine *spine, door *aidoor.BatchDoor, token, gateway, keyPath, issuer string) {
	t.Helper()
	const operation = "00000000-0000-4000-8000-000000005019"
	_, err := spine.db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture';
		UPDATE subscription_tier_limits SET limit_value=40 WHERE tier_id='free' AND limit_key='ai_credits'`)
	require.NoError(t, err)
	gate := &batchGatewayResponseGate{RoundTripper: http.DefaultTransport, received: make(chan struct{}), proceed: make(chan struct{})}
	letPrepare := sync.OnceFunc(func() { close(gate.proceed) })
	defer letPrepare()
	privateDoor := *door.Door
	privateDoor.Client = &http.Client{Transport: gate}
	batchDoor := *door
	batchDoor.Door = &privateDoor
	batchDoor.WorkTimeout = 15 * time.Second
	type observedResponse struct{ status, audioBytes int }
	responses := make(chan observedResponse, 1)
	var first atomic.Bool
	var acks atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == presetFeaturePath+"/ack" {
			acks.Add(1)
		}
		if r.URL.Path != presetFeaturePath || r.Method != http.MethodPost || !first.CompareAndSwap(false, true) {
			batchDoor.ServeHTTP(w, r)
			return
		}
		recorder := httptest.NewRecorder()
		batchDoor.ServeHTTP(recorder, r)
		var batch aidoor.BatchResult
		_ = json.Unmarshal(recorder.Body.Bytes(), &batch)
		responses <- observedResponse{status: recorder.Code, audioBytes: len(batch.Audio)}
		for name, values := range recorder.Header() {
			w.Header()[name] = values
		}
		w.WriteHeader(recorder.Code)
		_, _ = io.Copy(w, recorder.Body)
	}))
	t.Cleanup(server.Close)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	client := exec.CommandContext(ctx, "go", "test", "./handlers/tts", "-run", "^TestHostedPresetTTSJourneyClient$", "-count=1", "-v")
	client.Dir = "../../../audio-tools/api"
	client.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_PRESET_TTS_DOOR="+server.URL, "VROOLI_JOURNEY_PRESET_TTS_CASE=expired-preparation",
		"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_PRESET_TTS_OPERATION="+operation,
		"VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer)
	var output bytes.Buffer
	client.Stdout, client.Stderr = &output, &output
	before := batchDispatchStats(t, gateway)["synthesis_dispatch_count"]
	require.NoError(t, client.Start())
	done := make(chan error, 1)
	go func() { done <- client.Wait() }()
	select {
	case <-gate.received:
	case err := <-done:
		t.Fatalf("Audio Tools stopped before the supplier response: %v\n%s", err, output.String())
	case <-time.After(30 * time.Second):
		t.Fatal("LPBS did not receive a terminal supplier response")
	}
	assertBatchRecoveryState(t, spine.db, operation, "running", "pending", 0)
	_, err = spine.db.Exec(`UPDATE ai_batch_deliveries SET expires_at=clock_timestamp()+INTERVAL '2 seconds' WHERE operation_id=$1`, operation)
	require.NoError(t, err)
	lock, err := spine.db.BeginTx(t.Context(), nil)
	require.NoError(t, err)
	defer lock.Rollback()
	var pid int
	require.NoError(t, lock.QueryRow(`SELECT pg_backend_pid() FROM ai_batch_deliveries WHERE operation_id=$1 FOR UPDATE`, operation).Scan(&pid))
	letPrepare()
	require.Eventually(t, func() bool {
		var blocked bool
		err := spine.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))`, pid).Scan(&blocked)
		return err == nil && blocked
	}, time.Second, 20*time.Millisecond, "the terminal result must be waiting on the locked delivery before expiry")
	require.Eventually(t, func() bool {
		var expired bool
		err := spine.db.QueryRow(`SELECT expires_at<=clock_timestamp() FROM ai_batch_deliveries WHERE operation_id=$1`, operation).Scan(&expired)
		return err == nil && expired
	}, 3*time.Second, 20*time.Millisecond)
	require.NoError(t, lock.Commit())
	clientErr := <-done
	response := <-responses
	require.Equal(t, observedResponse{status: http.StatusBadGateway}, response, "expired media reached LPBS's prepared response, Audio Tools output:\n%s", output.String())
	require.NoError(t, clientErr, output.String())
	require.Zero(t, acks.Load(), "Audio Tools must not receive a delivery receipt to acknowledge")
	assertBatchRecoveryState(t, spine.db, operation, "released", "released", 0)
	assertBatchReleased(t, spine, operation)
	var units, allocations int
	require.NoError(t, spine.db.QueryRow(`SELECT processed_units,(SELECT COUNT(*) FROM credit_lot_allocations WHERE operation_id=$1)
		FROM ai_batch_deliveries WHERE operation_id=$1`, operation).Scan(&units, &allocations))
	require.Zero(t, units)
	require.Zero(t, allocations)
	require.Equal(t, before+1, batchDispatchStats(t, gateway)["synthesis_dispatch_count"])
	t.Log("terminal WAV received before the deadline, blocked past expiry, never emitted or retained, one dispatch and zero debits")
}
