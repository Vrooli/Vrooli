package routing

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"ai-gateway/internal/identity"
	internalrouting "ai-gateway/internal/routing"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
)

const (
	batchSpeechFixtureProvider = "fixture-stt"
	batchSpeechFixtureModel    = "fixture-batch-stt-v1"
	batchSpeechFixtureText     = "Deterministic hosted transcription."
)

// TestJourneyGatewayBatchSTTServer is invoked by the LPBS hosted voice journey.
// Only an explicitly supplied fixture issuer and JWKS file are consulted.
func TestJourneyGatewayBatchSTTServer(t *testing.T) {
	keysPath := os.Getenv("VROOLI_JOURNEY_BATCH_STT_JWKS")
	if keysPath == "" {
		t.Skip("helper invoked by LPBS hosted voice journey")
	}
	issuer := os.Getenv("VROOLI_JOURNEY_BATCH_STT_ISSUER")
	if issuer == "" {
		t.Fatal("fixture issuer required")
	}
	keys, err := os.ReadFile(keysPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := consumeridentity.ParseJWKS(keys); err != nil {
		t.Fatal(err)
	}

	speech := &batchSpeechFixture{terminalRelease: make(chan struct{}, 1)}
	synthesis := &batchSynthesisFixture{}
	speechRoute := batchSpeechFixtureRoute(speech)
	synthesisRoute := batchSynthesisFixtureRoute(synthesis)
	if os.Getenv("VROOLI_JOURNEY_HOSTED_RUNTIME_RECEIPT") == "1" {
		speechRoute, synthesisRoute, err = internalrouting.LoadHostedSpeechRoutes(t.Context(), os.Getenv(lpbsbatch.HostedSpeechPolicyPathEnv),
			func(_ context.Context, id, field string) (string, error) {
				if id != internalrouting.HostedReceiptCredentialIdentity {
					return "", errors.New("invalid fixture credential identity")
				}
				switch field {
				case internalrouting.HostedSTTReceiptTokenField:
					return os.Getenv("AI_GATEWAY_HOSTED_STT_RECEIPT_TOKEN"), nil
				case internalrouting.HostedTTSReceiptTokenField:
					return os.Getenv("AI_GATEWAY_HOSTED_TTS_RECEIPT_TOKEN"), nil
				default:
					return "", errors.New("invalid fixture credential field")
				}
			})
		if err != nil {
			t.Fatal(err)
		}
		if !speechRoute.Configured() || !synthesisRoute.Configured() {
			t.Fatal("hosted runtime fixture requires both receipt routes")
		}
	}
	router := mux.NewRouter()
	Module(Deps{
		PrivateBatchSpeech:    speechRoute,
		PrivateBatchSynthesis: synthesisRoute,
		CreditAssertions:      batchSpeechFixtureVerifier(issuer, keys),
	}).Mount(router)
	router.HandleFunc("/__journey/dispatch-count", func(w http.ResponseWriter, _ *http.Request) {
		writePrivateJSON(w, http.StatusOK, map[string]int64{
			"dispatch_count": speech.dispatchCount.Load(), "synthesis_dispatch_count": synthesis.dispatchCount.Load(),
			"speech_context_cancellations": speech.contextCancellations.Load(),
			"speech_terminal_waits":        speech.terminalWaits.Load(),
			"speech_terminal_responses":    speech.terminalResponses.Load(),
		})
	}).Methods(http.MethodGet)
	router.HandleFunc("/__journey/release-speech", func(w http.ResponseWriter, _ *http.Request) {
		select {
		case speech.terminalRelease <- struct{}{}:
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusConflict)
		}
	}).Methods(http.MethodPost)
	done := make(chan struct{}, 1)
	router.HandleFunc("/__journey/stop", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
		select {
		case done <- struct{}{}:
		default:
		}
	}).Methods(http.MethodPost)
	server := httptest.NewUnstartedServer(router)
	server.Config.ReadHeaderTimeout = 5 * time.Second
	server.Config.ReadTimeout = 10 * time.Second
	server.Config.WriteTimeout = 40 * time.Second
	server.Start()
	defer server.Close()
	fmt.Println("GATEWAY_URL=" + server.URL)
	<-done
}

func batchSpeechFixtureVerifier(issuer string, keys []byte) CreditAssertionVerifier {
	cache := consumeridentity.NewCache(issuer, consumeridentity.DefaultLeeway, consumeridentity.DefaultCacheTTL, func(*http.Request) ([]byte, error) {
		return keys, nil
	})
	return identity.NewLPBSConsumerProviderWithCache(issuer, cache)
}

func batchSpeechFixtureRoute(provider *batchSpeechFixture) internalrouting.PrivateBatchSpeechRoute {
	return internalrouting.PrivateBatchSpeechRoute{
		Provider: batchSpeechFixtureProvider, Model: batchSpeechFixtureModel, MaxCostMicros: 30, Transcriber: provider,
	}
}

type batchSpeechFixture struct {
	dispatchCount        atomic.Int64
	contextCancellations atomic.Int64
	terminalWaits        atomic.Int64
	terminalResponses    atomic.Int64
	terminalRelease      chan struct{}
}

func (fixture *batchSpeechFixture) TranscribeBatch(ctx context.Context, operationID string, _ int64, input internalrouting.PrivateBatchSpeechInput) (internalrouting.PrivateBatchSpeechResult, error) {
	fixture.dispatchCount.Add(1)
	samples := len(input.Audio) / 2
	marker := binary.LittleEndian.Uint16(input.Audio)
	switch marker {
	case 1:
		// A partial provider result acknowledges a contiguous prefix.
		samples = max(1, samples/2)
	case 2:
		return internalrouting.PrivateBatchSpeechResult{}, errors.New("synthetic provider response lost")
	case 3:
		<-ctx.Done()
		fixture.contextCancellations.Add(1)
		return internalrouting.PrivateBatchSpeechResult{}, ctx.Err()
	case 4:
		// Bound the provider's reported sample count as well as client ingress.
		samples++
	case 5:
		samples = max(1, samples/2)
	}
	language := input.Language
	if language == "" {
		language = "en"
	}
	receipt := sha256.Sum256([]byte(operationID))
	result := internalrouting.PrivateBatchSpeechResult{
		Text: batchSpeechFixtureText, Language: language, ReceiptID: fmt.Sprintf("fixture-stt-%x", receipt[:16]),
		ProcessedSamples: samples, CostMicros: int64((samples + internalrouting.PrivateBatchSpeechRate - 1) / internalrouting.PrivateBatchSpeechRate),
	}
	if marker == 5 {
		fixture.terminalWaits.Add(1)
		select {
		case <-fixture.terminalRelease:
			fixture.terminalResponses.Add(1)
		case <-ctx.Done():
			fixture.contextCancellations.Add(1)
			return internalrouting.PrivateBatchSpeechResult{}, ctx.Err()
		}
	}
	return result, nil
}
