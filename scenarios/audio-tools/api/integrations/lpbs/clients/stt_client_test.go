package clients

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"audio-tools/internal/ai/sttchain"
	"audio-tools/internal/byok/envelope"
	"github.com/vrooli/api-core/lpbsbatch"
)

func TestSTTClient_StubContract(t *testing.T) {
	c := NewSTTClient("http://lpbs.test")
	if c.BaseURL != "http://lpbs.test" {
		t.Fatalf("BaseURL not stored")
	}
	if c.Doer == nil {
		t.Fatalf("Doer missing default")
	}
	if c.IsAvailable(context.Background()) {
		t.Fatalf("expected IsAvailable=false until gateway lands")
	}
	if c.Model() == "" {
		t.Fatalf("Model() must not be empty")
	}
	_, err := c.Transcribe(context.Background(), "tok", "user", sttchain.Request{})
	if err == nil || !strings.Contains(err.Error(), "not implemented") {
		t.Fatalf("expected not-implemented error, got %v", err)
	}
}

func TestSTTBatchRejectsInvalidPCMBeforeLPBS(t *testing.T) {
	var requests atomic.Int32
	door := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer door.Close()
	client := NewSTTBatchClient(door.URL)
	for _, n := range []int{3, lpbsbatch.MaxTranscriptionPCMBytes + 2} {
		_, err := client.Transcribe(t.Context(), "fixture", "actor", sttchain.Request{
			HostedBatch: true, OperationID: "fixture", Audio: make([]byte, n), Format: lpbsbatch.PCM16Format,
		})
		if !errors.Is(err, envelope.ErrHostedBatchInvalid) {
			t.Fatalf("%d PCM bytes returned %v", n, err)
		}
	}
	if requests.Load() != 0 {
		t.Fatal("invalid PCM reached the LPBS door")
	}
}
