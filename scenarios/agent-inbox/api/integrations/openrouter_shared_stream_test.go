package integrations

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOpenRouterClientUsesSharedStreamingTransportAndPreservesRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		for name, want := range map[string]string{
			"Authorization": "Bearer test-key",
			"HTTP-Referer":  "https://vrooli.com",
			"X-Title":       "Agent Inbox",
			"Accept":        "text/event-stream",
		} {
			if got := r.Header.Get(name); got != want {
				t.Errorf("%s = %q, want %q", name, got, want)
			}
		}
		var request struct {
			Model      string              `json:"model"`
			Stream     bool                `json:"stream"`
			Messages   []OpenRouterMessage `json:"messages"`
			Tools      []map[string]any    `json:"tools"`
			ToolChoice string              `json:"tool_choice"`
			Plugins    []OpenRouterPlugin  `json:"plugins"`
			Modalities []string            `json:"modalities"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		if request.Model != "vendor/model" || !request.Stream || len(request.Messages) != 1 || len(request.Tools) != 1 || request.ToolChoice != "auto" || len(request.Plugins) != 1 || len(request.Modalities) != 2 {
			t.Errorf("request body lost provider fields: %+v", request)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"id\":\"gen-1\",\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	client := &OpenRouterClient{apiKey: "test-key", baseURL: server.URL + "/v1", httpClient: &http.Client{Timeout: 2 * time.Second}}
	response, err := client.CreateCompletion(context.Background(), &OpenRouterRequest{
		Model:      "vendor/model",
		Messages:   []OpenRouterMessage{{Role: "user", Content: "hello"}},
		Stream:     true,
		Tools:      []map[string]any{{"type": "function"}},
		ToolChoice: "auto",
		Plugins:    []OpenRouterPlugin{{ID: "web", MaxResults: 5}},
		Modalities: []string{"text", "image"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("response metadata = %d %v", response.StatusCode, response.Header)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "data: {\"id\":\"gen-1\",\"choices\":[{\"delta\":{\"content\":\"hello\"}}]}\n\ndata: [DONE]\n\n" {
		t.Fatalf("stream body = %q", body)
	}
}

func TestOpenRouterClientPreservesLargeStreamBound(t *testing.T) {
	largeText := strings.Repeat("x", 2*1024*1024)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: {\"choices\":[{\"delta\":{\"content\":\""+largeText+"\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()

	client := &OpenRouterClient{apiKey: "key", baseURL: server.URL, httpClient: &http.Client{Timeout: 5 * time.Second}}
	response, err := client.CreateCompletion(context.Background(), &OpenRouterRequest{Model: "m", Stream: true})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), largeText) || !strings.HasSuffix(string(body), "data: [DONE]\n\n") {
		t.Fatalf("large stream body length=%d, missing payload or completion marker", len(body))
	}
}

func TestOpenRouterClientMapsStreamErrorsAndKeepsTimeout(t *testing.T) {
	t.Run("provider status", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"invalid key"}}`)
		}))
		defer server.Close()

		client := &OpenRouterClient{apiKey: "bad", baseURL: server.URL, httpClient: &http.Client{Timeout: time.Second}}
		_, err := client.CreateCompletion(context.Background(), &OpenRouterRequest{Model: "m", Stream: true})
		if err == nil || err.Error() != "OpenRouter error (401): invalid key" {
			t.Fatalf("error = %v", err)
		}
	})

	t.Run("client timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
			_, _ = io.WriteString(w, "data: [DONE]\n\n")
		}))
		defer server.Close()

		client := &OpenRouterClient{apiKey: "key", baseURL: server.URL, httpClient: &http.Client{Timeout: 40 * time.Millisecond}}
		start := time.Now()
		_, err := client.CreateCompletion(context.Background(), &OpenRouterRequest{Model: "m", Stream: true})
		if err == nil || !strings.HasPrefix(err.Error(), "request failed:") {
			t.Fatalf("error = %v, want request failure", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Fatalf("configured timeout took %s", elapsed)
		}
	})
}

func TestOpenRouterClientUsesSharedRawNonStreamingTransport(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key" || r.Header.Get("HTTP-Referer") != "https://vrooli.com" || r.Header.Get("X-Title") != "Agent Inbox" {
			t.Errorf("request headers = %v", r.Header)
		}
		_, _ = io.WriteString(w, `{"choices":[]}`)
	}))
	defer server.Close()

	client := &OpenRouterClient{apiKey: "key", baseURL: server.URL, httpClient: &http.Client{Timeout: time.Second}}
	response, err := client.CreateCompletion(context.Background(), &OpenRouterRequest{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || string(body) != `{"choices":[]}` {
		t.Fatalf("body = %q, err=%v", body, err)
	}
}
