package aidoor

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/vrooli/api-core/consumeridentity"
	"github.com/vrooli/api-core/lpbsbatch"
)

func TestPreparedBatchDispatchRefusesGatewayRedirect(t *testing.T) {
	for _, test := range []struct {
		name   string
		status int
		custom bool
	}{
		{name: "temporary redirect with default client", status: http.StatusTemporaryRedirect},
		{name: "permanent redirect with permissive client", status: http.StatusPermanentRedirect, custom: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			var originalRequests, redirectedRequests, redirectDecisions atomic.Int32
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				redirectedRequests.Add(1)
				_ = json.NewEncoder(w).Encode(BatchResult{
					Provider: "fixture-stt", Model: "fixture-model", ReceiptID: "fixture-receipt", ProcessedSamples: 1,
				})
			}))
			t.Cleanup(target.Close)

			const assertion = "fixture-credit-assertion"
			gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				originalRequests.Add(1)
				if r.Method != http.MethodPost || r.URL.Path != batchProviderPath {
					t.Errorf("unexpected dispatch %s %s", r.Method, r.URL.Path)
				}
				if r.Header.Get("Authorization") != "Bearer "+assertion {
					t.Error("configured Gateway did not receive the fixture assertion")
				}
				http.Redirect(w, r, target.URL, test.status)
			}))
			t.Cleanup(gateway.Close)

			transport := &Door{GatewayURL: gateway.URL}
			if test.custom {
				transport.Client = &http.Client{
					Timeout: time.Second,
					CheckRedirect: func(*http.Request, []*http.Request) error {
						redirectDecisions.Add(1)
						return nil
					},
				}
			}
			batch := &BatchDoor{
				Door: transport,
				Sign: func(consumeridentity.CreditAssertionExpectation) (string, error) { return assertion, nil },
			}
			binding := batchBinding{
				BatchScope: BatchScope{Account: "fixture-account", Actor: "fixture-actor", App: lpbsbatch.SpeechApp, Feature: lpbsbatch.TranscriptionFeature},
				ID:         "fixture-operation", Units: 1, Credits: 1, MaxCostMicros: 1,
			}
			payload, err := json.Marshal(lpbsbatch.TranscriptionInput{
				Audio: []byte{0, 0}, Format: lpbsbatch.PCM16Format, SampleRateHz: lpbsbatch.TranscriptionRate,
			})
			require.NoError(t, err)

			result, err := batch.dispatch(t.Context(), binding, payload, BatchFeature{})
			require.ErrorContains(t, err, "invalid batch provider receipt")
			require.Empty(t, result)
			require.EqualValues(t, 1, originalRequests.Load())
			require.Zero(t, redirectedRequests.Load())
			require.Zero(t, redirectDecisions.Load())
		})
	}
}
