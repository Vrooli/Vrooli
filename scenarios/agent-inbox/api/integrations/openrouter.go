// Package integrations provides clients for external services.
// Each integration is isolated behind a clean interface to enable testing
// and potential swapping of implementations.
package integrations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"time"

	"agent-inbox/config"

	"github.com/vrooli/ai-provider-go/openai"
	"github.com/vrooli/ai-provider-go/providererror"
)

const MaxOpenRouterSSEBytes = 16 * 1024 * 1024

// OpenRouterClient provides access to the OpenRouter API for chat completions.
// OpenRouter is a unified API for accessing multiple AI models (Claude, GPT-4, etc.).
type OpenRouterClient struct {
	apiKey     string
	httpClient *http.Client
	baseURL    string
}

// NewOpenRouterClient creates a new OpenRouter client.
// Returns an error if the API key is not configured.
func NewOpenRouterClient() (*OpenRouterClient, error) {
	cfg := config.Default()
	return NewOpenRouterClientWithConfig(cfg.Integration.OpenRouterTimeout)
}

// NewOpenRouterClientWithConfig creates a new OpenRouter client with explicit timeout.
// This enables testing and custom configuration injection.
func NewOpenRouterClientWithConfig(timeout time.Duration) (*OpenRouterClient, error) {
	apiKey := os.Getenv("OPENROUTER_API_KEY")
	if apiKey == "" {
		return nil, fmt.Errorf("OPENROUTER_API_KEY not configured")
	}

	return &OpenRouterClient{
		apiKey: apiKey,
		httpClient: &http.Client{
			Timeout: timeout,
		},
		baseURL: "https://openrouter.ai/api/v1",
	}, nil
}

// CreateCompletion sends a chat completion request to OpenRouter.
// Returns the raw response body for streaming or parsing.
func (c *OpenRouterClient) CreateCompletion(ctx context.Context, req *OpenRouterRequest) (*http.Response, error) {
	reqBody, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal request: %w", err)
	}

	// Debug: log what we're sending
	log.Printf("[DEBUG] OpenRouter request: model=%s, messages=%d, plugins=%v, modalities=%v, tools=%d, stream=%v, tool_choice=%+v",
		req.Model, len(req.Messages), req.Plugins, req.Modalities, len(req.Tools), req.Stream, req.ToolChoice)
	chatRequest, err := sharedChatRequest(reqBody)
	if err != nil {
		return nil, fmt.Errorf("failed to parse request: %w", err)
	}
	if req.Stream {
		return c.createStreamingCompletion(ctx, chatRequest)
	}
	body, err := c.sharedClient().ChatRaw(ctx, chatRequest)
	if err != nil {
		return nil, openRouterRequestError(err)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(body)),
	}, nil
}

func sharedChatRequest(reqBody []byte) (openai.ChatRequest, error) {
	var rawRequest map[string]json.RawMessage
	if err := json.Unmarshal(reqBody, &rawRequest); err != nil {
		return openai.ChatRequest{}, err
	}
	extraBody := make(map[string]any, len(rawRequest))
	for name, value := range rawRequest {
		extraBody[name] = value
	}
	return openai.ChatRequest{ExtraBody: extraBody}, nil
}

func (c *OpenRouterClient) sharedClient() *openai.Client {
	return openai.New(openai.Config{
		ProviderName: "openrouter",
		BaseURL:      c.baseURL,
		APIKey:       c.apiKey,
		HTTPClient:   openRouterHTTPClient{client: c.httpClient},
	})
}

func (c *OpenRouterClient) createStreamingCompletion(ctx context.Context, request openai.ChatRequest) (*http.Response, error) {
	stream, err := c.sharedClient().StreamChatWithLimits(ctx, request, MaxOpenRouterSSEBytes, MaxOpenRouterSSEBytes)
	if err != nil {
		return nil, openRouterRequestError(err)
	}
	body := &openRouterStreamBody{stream: stream}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       body,
	}, nil
}

func openRouterRequestError(err error) error {
	if providerErr, ok := providererror.As(err); ok {
		if providerErr.HTTPStatus != 0 {
			log.Printf("[DEBUG] OpenRouter error response: %s", providerErr.Message)
			return fmt.Errorf("OpenRouter error (%d): %s", providerErr.HTTPStatus, providerErr.Message)
		}
		if providerErr.Err != nil {
			log.Printf("[DEBUG] OpenRouter request error: %v", providerErr.Err)
			return fmt.Errorf("request failed: %w", providerErr.Err)
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) && urlErr.Op == "parse" {
		return fmt.Errorf("failed to create request: %w", err)
	}
	log.Printf("[DEBUG] OpenRouter request error: %v", err)
	return fmt.Errorf("request failed: %w", err)
}

type openRouterHTTPClient struct {
	client *http.Client
}

func (c openRouterHTTPClient) Do(request *http.Request) (*http.Response, error) {
	request.Header.Set("HTTP-Referer", "https://vrooli.com")
	request.Header.Set("X-Title", "Agent Inbox")
	return c.client.Do(request)
}

type openRouterStreamBody struct {
	stream  *openai.ChatStream
	pending []byte
}

func (b *openRouterStreamBody) Read(dst []byte) (int, error) {
	if len(b.pending) == 0 {
		chunk, err := b.stream.Next()
		if err != nil {
			return 0, err
		}
		b.pending = append(b.pending, "data: "...)
		b.pending = append(b.pending, chunk.Raw...)
		b.pending = append(b.pending, '\n', '\n')
	}
	n := copy(dst, b.pending)
	b.pending = b.pending[n:]
	return n, nil
}

func (b *openRouterStreamBody) Close() error { return b.stream.Close() }

// ParseNonStreamingResponse parses a non-streaming completion response.
func (c *OpenRouterClient) ParseNonStreamingResponse(body io.Reader) (*OpenRouterResponse, error) {
	bodyBytes, err := io.ReadAll(body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}

	var resp OpenRouterResponse
	if err := json.Unmarshal(bodyBytes, &resp); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &resp, nil
}

// FetchGenerationStats retrieves usage and cost data for a completed generation.
// This should be called after a completion request using the response ID.
// See: https://openrouter.ai/docs/use-cases/usage-accounting
func (c *OpenRouterClient) FetchGenerationStats(ctx context.Context, generationID string) (*GenerationStats, error) {
	if generationID == "" {
		return nil, fmt.Errorf("generation ID is required")
	}

	url := fmt.Sprintf("%s/generation?id=%s", c.baseURL, generationID)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("generation stats error (%d): %s", resp.StatusCode, string(body))
	}

	var result generationResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to parse response: %w", err)
	}

	return &result.Data, nil
}
