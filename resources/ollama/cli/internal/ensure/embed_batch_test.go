package ensure

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/vrooli/vrooli/resources/ollama/cli/internal/runtimeprofile"
)

func TestEmbedBatchTruncatesAndForwardsVariantOptions(t *testing.T) {
	variant, err := runtimeprofile.Current().VariantOptions(runtimeprofile.VariantCPUOnly)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/embed" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		var request BatchEmbedRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if request.Model != "nomic-embed-text:latest" || !request.Truncate || !reflect.DeepEqual(request.Input, []string{"a", "b"}) {
			t.Errorf("request body = %+v", request)
		}
		if len(request.Options) != len(variant) {
			t.Errorf("options = %#v, want only the cpu-only variant %#v", request.Options, variant)
		}
		_ = json.NewEncoder(w).Encode(EmbedResponse{Model: request.Model, Embeddings: [][]float64{{1, 2}, {3, 4}}, TotalDuration: 900, LoadDuration: 100, PromptEvalCount: 2, PromptEvalDuration: 250})
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, HTTP: server.Client()}
	response, err := client.EmbedBatch(context.Background(), "nomic-embed-text:latest", []string{"a", "b"}, variant)
	if err != nil {
		t.Fatalf("EmbedBatch: %v", err)
	}
	if len(response.Embeddings) != 2 || response.TotalDuration != 900 || response.LoadDuration != 100 || response.PromptEvalCount != 2 || response.PromptEvalDuration != 250 {
		t.Fatalf("response = %+v", response)
	}
}

func TestEmbedBatchRejectsWrongVectorCount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(EmbedResponse{Embeddings: [][]float64{{1, 2}}})
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, HTTP: server.Client()}
	if _, err := client.EmbedBatch(context.Background(), "model", []string{"a", "b"}, nil); err == nil {
		t.Fatal("accepted response vector count that differs from input count")
	}
}

func TestEmbedBatchRejectOverflowSendsExplicitFalse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Truncate *bool `json:"truncate"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Truncate == nil || *body.Truncate {
			t.Errorf("overflow rejection requires explicit truncate=false: %+v, %v", body, err)
		}
		http.Error(w, "input length exceeds maximum context length", http.StatusBadRequest)
	}))
	defer server.Close()
	client := &Client{BaseURL: server.URL, HTTP: server.Client()}
	result, err := client.EmbedBatchRejectOverflow(t.Context(), "model", []string{"oversized"}, nil, 0)
	if err == nil || !strings.Contains(err.Error(), "maximum context length") || len(result.Embeddings) != 0 {
		t.Fatalf("overflow result = %+v, %v", result, err)
	}
}

func TestEmbedBatchDimensionsRejectsRuntimeDefaultWidth(t *testing.T) {
	for _, returnedWidth := range []int{256, 768} {
		name := "requested-width"
		if returnedWidth != 256 {
			name = "runtime-default-width"
		}
		t.Run(name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var request BatchEmbedRequest
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode request: %v", err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				if request.Dimensions != 256 {
					t.Errorf("wire dimensions = %d, want 256", request.Dimensions)
				}
				_ = json.NewEncoder(w).Encode(EmbedResponse{Embeddings: [][]float64{make([]float64, returnedWidth)}})
			}))
			defer server.Close()

			client := &Client{BaseURL: server.URL, HTTP: server.Client()}
			response, err := client.EmbedBatchDimensions(t.Context(), "embeddinggemma:latest", []string{"a"}, nil, 256)
			if returnedWidth == 256 {
				if err != nil || len(response.Embeddings) != 1 || len(response.Embeddings[0]) != 256 {
					t.Fatalf("expected 256 dimensions, got %d vectors, error %v", len(response.Embeddings), err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "has 768 dimensions, want 256") || len(response.Embeddings) != 0 {
				t.Fatalf("expected wrong-width refusal with no vectors, got %d vectors, error %v", len(response.Embeddings), err)
			}
		})
	}
}
