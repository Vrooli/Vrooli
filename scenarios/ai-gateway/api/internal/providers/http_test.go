package providers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ai-gateway/internal/catalog"
)

func TestOpenAICompatibleHTTPProviderSendsProseShape(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatalf("read request body: %v", err)
		}
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Fatalf("decode request body: %v", err)
		}
		_, _ = w.Write([]byte(`{"id":"chatcmpl-test","choices":[{"message":{"role":"assistant","content":"Hi Sam, does Thursday work?"}}]}`))
	}))
	defer server.Close()

	provider := &HTTPProvider{
		Declaration: catalog.Provider{
			ID:                 "prose",
			Family:             FamilyOpenAICompatible,
			Locality:           "remote",
			Endpoint:           server.URL,
			CredentialIdentity: "vrooli/prose",
			CredentialField:    "api-key",
			Policy:             json.RawMessage(`{"roles":{"write.human":{"model":"echo","required_capabilities":["chat"],"sampling_support":{"temperature":"honored"},"max_tokens":4096}}}`),
		},
		ResolveKey: func(context.Context, string, string) (string, error) { return "slsh_live_test", nil },
	}
	temperature := 1.0
	result, err := provider.Execute(context.Background(), ExecutionRequest{
		Role:            "write.human",
		InputText:       "Write a short note asking Sam whether Thursday works.",
		MaxOutputTokens: 128,
		Temperature:     &temperature,
		SchemaJSON:      `{"type":"string"}`,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if gotPath != "/chat/completions" {
		t.Fatalf("path = %q, want /chat/completions", gotPath)
	}
	if gotAuth != "Bearer slsh_live_test" {
		t.Fatalf("authorization = %q", gotAuth)
	}
	if gotBody["model"] != "echo" {
		t.Fatalf("model = %v, want echo", gotBody["model"])
	}
	if gotBody["max_tokens"] != float64(128) {
		t.Fatalf("max_tokens = %v", gotBody["max_tokens"])
	}
	if gotBody["temperature"] != float64(1) {
		t.Fatalf("temperature = %v", gotBody["temperature"])
	}
	if _, ok := gotBody["response_format"]; !ok {
		t.Fatal("structured request omitted response_format")
	}
	if !strings.Contains(result.OutputText, "Hi Sam, does Thursday work?") {
		t.Fatalf("output = %q", result.OutputText)
	}
}

func TestOpenAICompatibleHTTPProviderRefusesMissingCredential(t *testing.T) {
	provider := &HTTPProvider{
		Declaration: catalog.Provider{
			ID:                 "prose",
			Family:             FamilyOpenAICompatible,
			Locality:           "remote",
			Endpoint:           "https://api.slashy.com/v1",
			CredentialIdentity: "vrooli/prose",
			CredentialField:    "api-key",
			Policy:             json.RawMessage(`{"roles":{"write.human":{"model":"echo","required_capabilities":["chat"]}}}`),
		},
		ResolveKey: func(context.Context, string, string) (string, error) { return "", nil },
	}
	_, err := provider.Execute(context.Background(), ExecutionRequest{Role: "write.human", InputText: "Write."})
	if err == nil || !strings.Contains(err.Error(), "not configured") {
		t.Fatalf("Execute() error = %v, want a missing-credential refusal", err)
	}
}

func TestOpenAICompatibleHTTPProviderRejectsCredentialIdentityMismatchBeforeRead(t *testing.T) {
	reads := 0
	provider := &HTTPProvider{
		Declaration: catalog.Provider{ID: "prose", Family: FamilyOpenAICompatible, CredentialIdentity: "vrooli/openrouter", CredentialField: "api-key"},
		ResolveKey: func(context.Context, string, string) (string, error) {
			reads++
			return "fixture-key", nil
		},
	}
	_, _, err := provider.openAIRequestBody(WithProviderAccountRef(context.Background(), "provider-account:vrooli/orcarouter"), ExecutionRequest{}, "fixture-model", 32)
	if err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("credential mismatch error = %v", err)
	}
	if reads != 0 {
		t.Fatalf("resolved a provider secret %d times for a mismatched account", reads)
	}
}

func TestOpenAICompatibleHTTPProviderSurfacesProviderFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	provider := &HTTPProvider{
		Declaration: catalog.Provider{
			ID:                 "prose",
			Family:             FamilyOpenAICompatible,
			Locality:           "remote",
			Endpoint:           server.URL,
			CredentialIdentity: "vrooli/prose",
			CredentialField:    "api-key",
			Policy:             json.RawMessage(`{"roles":{"write.human":{"model":"echo","required_capabilities":["chat"]}}}`),
		},
		ResolveKey: func(context.Context, string, string) (string, error) { return "slsh_live_test", nil },
	}
	_, err := provider.Execute(context.Background(), ExecutionRequest{Role: "write.human", InputText: "Write."})
	if err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("Execute() error = %v, want the provider status", err)
	}
	if errors.Is(err, context.Canceled) {
		t.Fatal("provider status failure must not be classified as caller cancellation")
	}
}
