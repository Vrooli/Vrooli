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

	speech := &batchSpeechFixture{}
	synthesis := &batchSynthesisFixture{}
	router := mux.NewRouter()
	router.HandleFunc(privateBatchSpeechPath, privateBatchSpeechHandler(batchSpeechFixtureRoute(speech), batchSynthesisFixtureRoute(synthesis), batchSpeechFixtureVerifier(issuer, keys))).Methods(http.MethodPost)
	router.HandleFunc("/__journey/dispatch-count", func(w http.ResponseWriter, _ *http.Request) {
		writePrivateJSON(w, http.StatusOK, map[string]int64{
			"dispatch_count": speech.dispatchCount.Load(), "synthesis_dispatch_count": synthesis.dispatchCount.Load(),
		})
	}).Methods(http.MethodGet)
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
	dispatchCount atomic.Int64
}

func (fixture *batchSpeechFixture) TranscribeBatch(ctx context.Context, operationID string, input internalrouting.PrivateBatchSpeechInput) (internalrouting.PrivateBatchSpeechResult, error) {
	fixture.dispatchCount.Add(1)
	samples := len(input.Audio) / 2
	switch binary.LittleEndian.Uint16(input.Audio) {
	case 1:
		// A partial provider result acknowledges a contiguous prefix.
		samples = max(1, samples/2)
	case 2:
		return internalrouting.PrivateBatchSpeechResult{}, errors.New("synthetic provider response lost")
	case 3:
		<-ctx.Done()
		return internalrouting.PrivateBatchSpeechResult{}, ctx.Err()
	case 4:
		// Bound the provider's reported sample count as well as client ingress.
		samples++
	}
	language := input.Language
	if language == "" {
		language = "en"
	}
	receipt := sha256.Sum256([]byte(operationID))
	return internalrouting.PrivateBatchSpeechResult{
		Text: batchSpeechFixtureText, Language: language, ReceiptID: fmt.Sprintf("fixture-stt-%x", receipt[:16]),
		ProcessedSamples: samples, CostMicros: int64((samples + internalrouting.PrivateBatchSpeechRate - 1) / internalrouting.PrivateBatchSpeechRate),
	}, nil
}
