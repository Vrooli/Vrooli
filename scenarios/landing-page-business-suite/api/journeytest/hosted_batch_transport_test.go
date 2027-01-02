//go:build lpbs_qualification

package journeytest

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect"
	"github.com/stretchr/testify/require"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/common"
	sttv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt"
	sttconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/stt/stt_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
	"landing-page-business-suite-api/internal/aidoor"
)

type batchTransportWitness struct {
	firstRequest atomic.Bool
	peerGone     chan struct{}
	beforeWrite  chan struct{}
}

// batchReceiptGate stops the first prepared response before any HTTP bytes
// are written. The only release is the real request context cancellation.
type batchReceiptGate struct {
	http.ResponseWriter
	ctx         context.Context
	beforeWrite chan struct{}
}

func (w batchReceiptGate) Write(body []byte) (int, error) {
	close(w.beforeWrite)
	<-w.ctx.Done()
	return w.ResponseWriter.Write(body)
}

func testBatchTCPDisconnect(t *testing.T, spine *spine, door *aidoor.BatchDoor, token, gateway, keyPath, issuer string) {
	t.Helper()
	_, err := spine.db.Exec(`UPDATE subscriptions SET status='active' WHERE subscription_id='batch-fixture';
		UPDATE subscription_tier_limits SET limit_value=40 WHERE tier_id='free' AND limit_key='ai_credits'`)
	require.NoError(t, err)
	const beforePrepare = "00000000-0000-4000-8000-000000005014"
	const afterPrepare = "00000000-0000-4000-8000-000000005015"
	const canceled = "00000000-0000-4000-8000-000000005016"
	witnesses := map[string]*batchTransportWitness{
		beforePrepare: {peerGone: make(chan struct{})},
		afterPrepare:  {peerGone: make(chan struct{}), beforeWrite: make(chan struct{})},
		canceled:      {peerGone: make(chan struct{})},
	}
	transportDoor := *door
	transportDoor.WorkTimeout = 20 * time.Second
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		witness := witnesses[r.Header.Get("Idempotency-Key")]
		if r.URL.Path == batchFeaturePath && r.Method == http.MethodPost && witness != nil && witness.firstRequest.CompareAndSwap(false, true) {
			context.AfterFunc(r.Context(), func() { close(witness.peerGone) })
			if witness.beforeWrite != nil {
				w = batchReceiptGate{ResponseWriter: w, ctx: r.Context(), beforeWrite: witness.beforeWrite}
			}
		}
		transportDoor.ServeHTTP(w, r)
	}))
	t.Cleanup(server.Close)
	audio := startBatchAudioTools(t, server.URL, token, keyPath, issuer)
	client := sttconnect.NewSTTServiceClient(&http.Client{Timeout: 5 * time.Second}, audio)
	send := func(t *testing.T, operation string) (*connect.Response[sttv1.TranscribeResponse], error) {
		t.Helper()
		request := connect.NewRequest(batchTransportInput())
		setBatchTransportHeaders(request.Header(), token, operation)
		return client.Transcribe(t.Context(), request)
	}

	for _, row := range []struct {
		name, operation string
		preparedFirst   bool
		cancel          bool
	}{
		{name: "before-preparation", operation: beforePrepare},
		{name: "after-preparation-before-receipt", operation: afterPrepare, preparedFirst: true},
		{name: "explicit-cancellation", operation: canceled, cancel: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			witness := witnesses[row.operation]
			stats := batchDispatchStats(t, gateway)
			conn := openBatchTransportRPC(t, audio, token, row.operation)
			require.Eventually(t, func() bool {
				return batchDispatchStats(t, gateway)["speech_terminal_waits"] == stats["speech_terminal_waits"]+1
			}, 5*time.Second, 20*time.Millisecond)
			assertBatchRecoveryState(t, spine.db, row.operation, "running", "pending", 0)
			if row.preparedFirst {
				releaseBatchTerminalResponse(t, gateway)
				awaitTransportSignal(t, witness.beforeWrite, "LPBS reached the first prepared response write")
				assertBatchRecoveryState(t, spine.db, row.operation, "ready", "pending", 0)
			}
			require.NoError(t, conn.SetLinger(0))
			require.NoError(t, conn.Close())
			awaitTransportSignal(t, witness.peerGone, "LPBS observed the disconnected Audio Tools request")
			if !row.preparedFirst {
				response, err := send(t, row.operation)
				require.Nil(t, response)
				require.Equal(t, connect.CodeUnavailable, connect.CodeOf(err))
				assertBatchRecoveryState(t, spine.db, row.operation, "running", "pending", 0)
			}
			if row.cancel {
				status, body, err := requestBatchFixture(server.URL, http.MethodDelete, batchFeaturePath, token, row.operation, nil)
				require.NoError(t, err)
				require.Equal(t, 204, status, string(body))
				require.Eventually(t, func() bool {
					return batchDispatchStats(t, gateway)["speech_context_cancellations"] == stats["speech_context_cancellations"]+1
				}, 2*time.Second, 20*time.Millisecond)
				response, err := send(t, row.operation)
				require.Nil(t, response)
				require.Equal(t, connect.CodeFailedPrecondition, connect.CodeOf(err))
				assertBatchRecoveryState(t, spine.db, row.operation, "released", "released", 0)
				assertBatchReleased(t, spine, row.operation)
				require.Equal(t, stats["speech_terminal_responses"], batchDispatchStats(t, gateway)["speech_terminal_responses"])
			} else {
				if !row.preparedFirst {
					releaseBatchTerminalResponse(t, gateway)
					require.Eventually(t, func() bool {
						var phase string
						err := spine.db.QueryRow(`SELECT phase FROM ai_batch_deliveries WHERE operation_id=$1`, row.operation).Scan(&phase)
						return err == nil && phase == "ready"
					}, 5*time.Second, 20*time.Millisecond)
				}
				assertBatchRecoveryState(t, spine.db, row.operation, "ready", "pending", 0)
				for range 2 {
					response, err := send(t, row.operation)
					require.NoError(t, err)
					require.Equal(t, "Deterministic hosted transcription.", response.Msg.GetText())
					require.Equal(t, "fixture-stt", response.Msg.GetProviderId())
					require.Equal(t, "fixture-batch-stt-v1", response.Msg.GetModelId())
					require.EqualValues(t, 1, response.Msg.GetDurationSeconds())
					require.Empty(t, response.Header().Get("x-audio-tools-fallback"))
				}
				assertBatchRecoveryState(t, spine.db, row.operation, "delivered", "finalized", 1)
				var processed, reserved, charged, cost int
				require.NoError(t, spine.db.QueryRow(`SELECT d.processed_units,r.reserved_amount,r.charged_amount,r.cost_micros
					FROM ai_batch_deliveries d JOIN business_account_credit_reservations r ON r.id::text=d.operation_id WHERE d.operation_id=$1`, row.operation).
					Scan(&processed, &reserved, &charged, &cost))
				require.Equal(t, []int{16000, 4, 2, 1}, []int{processed, reserved, charged, cost})
				require.Equal(t, stats["speech_terminal_responses"]+1, batchDispatchStats(t, gateway)["speech_terminal_responses"])
				require.Equal(t, stats["speech_context_cancellations"], batchDispatchStats(t, gateway)["speech_context_cancellations"])
			}
			var allocations, credits int
			require.NoError(t, spine.db.QueryRow(`SELECT COUNT(*),COALESCE(SUM(credits),0) FROM credit_lot_allocations WHERE operation_id=$1`, row.operation).Scan(&allocations, &credits))
			if row.cancel {
				require.Zero(t, allocations)
				require.Zero(t, credits)
			} else {
				require.Equal(t, 1, allocations)
				require.Equal(t, 2, credits)
			}
			require.Equal(t, stats["dispatch_count"]+1, batchDispatchCount(t, gateway))
			t.Logf("one loopback TCP reset, one supplier dispatch, %d funding allocations, %d fixture credits", allocations, credits)
		})
	}
}

func batchTransportInput() *sttv1.TranscribeRequest {
	return &sttv1.TranscribeRequest{
		Audio: pcmBatch(5, 32000).Audio, Format: commonv1.AudioFormat_AUDIO_FORMAT_PCM_S16LE,
		Language: "en", SkipSpeakerVerification: true,
	}
}

func setBatchTransportHeaders(header http.Header, token, operation string) {
	header.Set("Authorization", "Bearer "+token)
	header.Set("X-Audio-Operation-ID", operation)
	header.Set("X-Audio-Processing-Destination", "vrooli")
}

func openBatchTransportRPC(t *testing.T, base, token, operation string) *net.TCPConn {
	t.Helper()
	body, err := protojson.Marshal(batchTransportInput())
	require.NoError(t, err)
	request, err := http.NewRequest(http.MethodPost, base+sttconnect.STTServiceTranscribeProcedure, bytes.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Connect-Protocol-Version", "1")
	setBatchTransportHeaders(request.Header, token, operation)
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	raw, err := dialer.DialContext(t.Context(), "tcp", request.URL.Host)
	require.NoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	require.NoError(t, raw.SetWriteDeadline(time.Now().Add(5*time.Second)))
	require.NoError(t, request.Write(raw))
	return raw.(*net.TCPConn)
}

func awaitTransportSignal(t *testing.T, signal <-chan struct{}, note string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting until %s", note)
	}
}

func releaseBatchTerminalResponse(t *testing.T, gateway string) {
	t.Helper()
	client := &http.Client{Timeout: 5 * time.Second}
	response, err := client.Post(gateway+"/__journey/release-speech", "application/json", nil)
	require.NoError(t, err)
	defer response.Body.Close()
	require.Equal(t, 204, response.StatusCode)
}

func startBatchAudioTools(t *testing.T, door, token, keyPath, issuer string) string {
	t.Helper()
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(stop)
	binary := filepath.Join(t.TempDir(), "batch-audio-tools.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", binary, "./handlers/stt")
	build.Dir = "../../../audio-tools/api"
	build.Env = append(os.Environ(), "GOWORK=off")
	buildOutput, err := build.CombinedOutput()
	require.NoError(t, err, string(buildOutput))
	cmd := exec.CommandContext(ctx, binary, "-test.run=^TestHostedBatchSTTJourneyClient$", "-test.timeout=2m", "-test.v")
	cmd.Env = append(os.Environ(), "GOWORK=off", "VROOLI_JOURNEY_BATCH_STT_CASE=transport-server", "VROOLI_JOURNEY_BATCH_STT_DOOR="+door,
		"VROOLI_JOURNEY_BATCH_STT_TOKEN="+token, "VROOLI_JOURNEY_BATCH_STT_JWKS="+keyPath, "VROOLI_JOURNEY_BATCH_STT_ISSUER="+issuer)
	input, err := cmd.StdinPipe()
	require.NoError(t, err)
	output, err := cmd.StdoutPipe()
	require.NoError(t, err)
	cmd.Stderr = cmd.Stdout
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		_ = input.Close()
		if err := cmd.Wait(); err != nil {
			t.Errorf("Audio Tools batch fixture: %v", err)
		}
	})
	scanner := bufio.NewScanner(output)
	var startup []string
	for scanner.Scan() {
		line := scanner.Text()
		if base, ok := strings.CutPrefix(line, "AUDIO_TOOLS_URL="); ok {
			go io.Copy(io.Discard, output)
			return base
		}
		startup = append(startup, line)
	}
	t.Fatalf("Audio Tools batch fixture failed to start: %s", strings.Join(startup, "\n"))
	return ""
}
