package intelligence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/vrooli/vrooli/packages/monetization-go"
	landing_page_business_suite_v1 "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
	"landing-page-business-suite-api/internal/commerce"
)

// TestMeteredInferenceService_CalculateCost tests cost calculation.
func TestMeteredInferenceService_CalculateCost(t *testing.T) {
	svc := &MeteredInferenceService{
		modelPricing: defaultModelPricing(),
	}

	tests := []struct {
		name             string
		model            string
		promptTokens     int
		completionTokens int
		expectCost       int64
	}{
		{
			name:             "gpt-4o-mini standard request",
			model:            "openai/gpt-4o-mini",
			promptTokens:     1000,
			completionTokens: 500,
			// prompt: 1000 * 150000 / 1000 = 150000
			// completion: 500 * 600000 / 1000 = 300000
			// total: 450000
			expectCost: 450000,
		},
		{
			name:             "gpt-4o more expensive",
			model:            "openai/gpt-4o",
			promptTokens:     1000,
			completionTokens: 500,
			// prompt: 1000 * 2500000 / 1000 = 2500000
			// completion: 500 * 10000000 / 1000 = 5000000
			// total: 7500000
			expectCost: 7500000,
		},
		{
			name:             "unknown model uses default pricing",
			model:            "unknown/model",
			promptTokens:     1000,
			completionTokens: 500,
			// prompt: 1000 * 1000000 / 1000 = 1000000
			// completion: 500 * 2000000 / 1000 = 1000000
			// total: 2000000
			expectCost: 2000000,
		},
		{
			name:             "claude-3.5-sonnet pricing",
			model:            "anthropic/claude-3.5-sonnet",
			promptTokens:     1000,
			completionTokens: 500,
			// prompt: 1000 * 3000000 / 1000 = 3000000
			// completion: 500 * 15000000 / 1000 = 7500000
			// total: 10500000
			expectCost: 10500000,
		},
		{
			name:             "gemini-flash cheap model",
			model:            "google/gemini-flash-1.5",
			promptTokens:     1000,
			completionTokens: 500,
			// prompt: 1000 * 75000 / 1000 = 75000
			// completion: 500 * 300000 / 1000 = 150000
			// total: 225000
			expectCost: 225000,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cost := svc.calculateCost(tt.model, tt.promptTokens, tt.completionTokens)
			if cost != tt.expectCost {
				t.Errorf("expected cost %d, got %d", tt.expectCost, cost)
			}
		})
	}
}

// TestMeteredInferenceService_EstimateTokens tests token estimation.
// The estimation includes a 1.5x safety margin to reduce underestimation.
func TestMeteredInferenceService_EstimateTokens(t *testing.T) {
	svc := &MeteredInferenceService{}

	tests := []struct {
		name             string
		messages         []AIMessage
		maxTokens        int
		expectPromptMin  int
		expectPromptMax  int
		expectCompletion int
	}{
		{
			name: "simple message with safety margin",
			messages: []AIMessage{
				// ~11 chars + 4 role + 10 overhead = 25, /4 = ~6, *1.5 = ~9
				{Role: "user", Content: "Hello world"},
			},
			maxTokens:        0,
			expectPromptMin:  7,
			expectPromptMax:  15,
			expectCompletion: 1500, // Default 1000 * 1.5 safety margin
		},
		{
			name: "with max_tokens (no margin applied to user-specified max)",
			messages: []AIMessage{
				{Role: "user", Content: "Hello"},
			},
			maxTokens:        500,
			expectPromptMin:  4,
			expectPromptMax:  15,
			expectCompletion: 500, // User-specified, no safety margin
		},
		{
			name: "longer conversation",
			messages: []AIMessage{
				{Role: "system", Content: "You are a helpful assistant."},
				{Role: "user", Content: "What is the capital of France?"},
				{Role: "assistant", Content: "The capital of France is Paris."},
				{Role: "user", Content: "What about Germany?"},
			},
			maxTokens:        200,
			expectPromptMin:  45,
			expectPromptMax:  90,
			expectCompletion: 200, // User-specified, no safety margin
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			estimate := svc.estimateTokens(tt.messages, tt.maxTokens)

			if estimate.prompt < tt.expectPromptMin || estimate.prompt > tt.expectPromptMax {
				t.Errorf("expected prompt tokens between %d and %d, got %d",
					tt.expectPromptMin, tt.expectPromptMax, estimate.prompt)
			}

			if estimate.completion != tt.expectCompletion {
				t.Errorf("expected completion tokens %d, got %d", tt.expectCompletion, estimate.completion)
			}
		})
	}
}

// TestMeteredInferenceService_EstimateTokens_SafetyMargin tests that the safety margin is applied correctly.
func TestMeteredInferenceService_EstimateTokens_SafetyMargin(t *testing.T) {
	svc := &MeteredInferenceService{}

	// Test that without max_tokens, we get 1.5x the base estimate
	messages := []AIMessage{
		{Role: "user", Content: "Test message with known length"},
	}

	// Calculate raw estimate: "Test message with known length" = 30 chars
	// + "user" = 4 chars + 10 overhead = 44 chars / 4 = 11 tokens raw
	// With 1.5x margin: ~16 tokens
	estimate := svc.estimateTokens(messages, 0)

	// Verify prompt tokens have safety margin applied (should be ~1.5x raw)
	rawPromptTokens := (30 + 4 + 10) / 4 // = 11
	expectedMin := int(float64(rawPromptTokens) * 1.4)
	expectedMax := int(float64(rawPromptTokens) * 1.6)

	if estimate.prompt < expectedMin || estimate.prompt > expectedMax {
		t.Errorf("expected prompt tokens with safety margin between %d and %d, got %d",
			expectedMin, expectedMax, estimate.prompt)
	}

	// Verify completion tokens have safety margin (1000 * 1.5 = 1500)
	if estimate.completion != 1500 {
		t.Errorf("expected completion tokens with safety margin to be 1500, got %d", estimate.completion)
	}

	// Verify that when max_tokens is specified, no margin is applied to completion
	estimateWithMax := svc.estimateTokens(messages, 800)
	if estimateWithMax.completion != 800 {
		t.Errorf("expected user-specified max_tokens 800 to be used directly, got %d", estimateWithMax.completion)
	}
}

// TestMeteredInferenceService_GetAvailableModels tests model listing.
func TestMeteredInferenceService_GetAvailableModels(t *testing.T) {
	svc := &MeteredInferenceService{}
	models := svc.GetAvailableModels()

	if len(models) == 0 {
		t.Error("expected at least one model")
	}

	// Check that known models are in the list
	expectedModels := []string{
		"openai/gpt-4o",
		"openai/gpt-4o-mini",
		"anthropic/claude-3.5-sonnet",
		"anthropic/claude-3-haiku",
		"google/gemini-pro-1.5",
		"google/gemini-flash-1.5",
	}

	for _, expected := range expectedModels {
		found := false
		for _, model := range models {
			if model == expected {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected model %s not found in list", expected)
		}
	}

	// Should have exactly 6 models
	if len(models) != 6 {
		t.Errorf("expected 6 models, got %d", len(models))
	}
}

// TestMeteredInferenceService_HealthCheck tests health check with mocked client.
func TestMeteredInferenceService_HealthCheck(t *testing.T) {
	tests := []struct {
		name        string
		mockClient  *MockOpenRouterClient
		expectError bool
	}{
		{
			name: "healthy",
			mockClient: &MockOpenRouterClient{
				VerifyFn: func(ctx context.Context) error {
					return nil
				},
			},
			expectError: false,
		},
		{
			name: "unhealthy - verification fails",
			mockClient: &MockOpenRouterClient{
				VerifyFn: func(ctx context.Context) error {
					return errors.New("key verification failed")
				},
			},
			expectError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := &MeteredInferenceService{
				openRouterClient: tt.mockClient,
				log:              func(event string, fields map[string]interface{}) {},
			}

			err := svc.HealthCheck(context.Background())

			if tt.expectError && err == nil {
				t.Error("expected error, got nil")
			}
			if !tt.expectError && err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// TestMeteredInferenceService_ModelValidation tests that invalid models are rejected.
func TestMeteredInferenceService_ModelValidation(t *testing.T) {
	// Test the allowedModels map directly since ExecuteChat requires full service setup
	tests := []struct {
		name    string
		model   string
		allowed bool
	}{
		{"valid model openai/gpt-4o-mini", "openai/gpt-4o-mini", true},
		{"valid model openai/gpt-4o", "openai/gpt-4o", true},
		{"valid model anthropic/claude-3.5-sonnet", "anthropic/claude-3.5-sonnet", true},
		{"valid model anthropic/claude-3-haiku", "anthropic/claude-3-haiku", true},
		{"valid model google/gemini-pro-1.5", "google/gemini-pro-1.5", true},
		{"valid model google/gemini-flash-1.5", "google/gemini-flash-1.5", true},
		{"invalid model unknown/model", "unknown/model", false},
		{"empty model", "", false},
		{"similar but wrong model", "openai/gpt-4", false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if allowedModels[tt.model] != tt.allowed {
				t.Errorf("expected model %q allowed=%v, got %v", tt.model, tt.allowed, allowedModels[tt.model])
			}
		})
	}
}

// TestMockOpenRouterClient tests the mock client behavior.
func TestMockOpenRouterClient(t *testing.T) {
	t.Run("default chat response", func(t *testing.T) {
		mock := &MockOpenRouterClient{}
		resp, err := mock.Chat(context.Background(), OpenRouterChatRequest{
			Model: "test/model",
			Messages: []OpenRouterMessage{
				{Role: "user", Content: "Hello"},
			},
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Content != "Mock response" {
			t.Errorf("expected 'Mock response', got %q", resp.Content)
		}
	})

	t.Run("custom chat response", func(t *testing.T) {
		mock := &MockOpenRouterClient{
			ChatFn: func(ctx context.Context, req OpenRouterChatRequest) (*OpenRouterChatResponse, error) {
				return &OpenRouterChatResponse{
					ID:      "custom-id",
					Content: "Custom response for " + req.Model,
				}, nil
			},
		}

		resp, err := mock.Chat(context.Background(), OpenRouterChatRequest{
			Model: "my/model",
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if resp.Content != "Custom response for my/model" {
			t.Errorf("unexpected content: %s", resp.Content)
		}
	})

	t.Run("streaming sends chunks", func(t *testing.T) {
		mock := &MockOpenRouterClient{}
		var chunks []string

		usage, err := mock.ChatStream(context.Background(), OpenRouterChatRequest{}, func(content string) {
			chunks = append(chunks, content)
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(chunks) != 3 {
			t.Errorf("expected 3 chunks, got %d", len(chunks))
		}
		if usage.CompletionTokens != 3 {
			t.Errorf("expected 3 completion tokens, got %d", usage.CompletionTokens)
		}
	})
}

// TestOpenRouterChatRequest_JSON tests JSON serialization.
func TestOpenRouterChatRequest_JSON(t *testing.T) {
	req := OpenRouterChatRequest{
		Model: "openai/gpt-4o-mini",
		Messages: []OpenRouterMessage{
			{Role: "system", Content: "You are helpful."},
			{Role: "user", Content: "Hello!"},
		},
		Stream: true,
	}

	data, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("failed to marshal: %v", err)
	}

	var parsed OpenRouterChatRequest
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("failed to unmarshal: %v", err)
	}

	if parsed.Model != req.Model {
		t.Errorf("model mismatch: %s != %s", parsed.Model, req.Model)
	}
	if len(parsed.Messages) != 2 {
		t.Errorf("expected 2 messages, got %d", len(parsed.Messages))
	}
	if !parsed.Stream {
		t.Error("stream flag should be true")
	}
}

// TestAIStreamEvent_JSON tests SSE event JSON serialization.
func TestAIStreamEvent_JSON(t *testing.T) {
	t.Run("chunk event", func(t *testing.T) {
		event := AIStreamEvent{
			Type:    "chunk",
			Content: "Hello world",
		}

		data, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("failed to marshal: %v", err)
		}

		if !containsStr(string(data), `"type":"chunk"`) {
			t.Error("missing type field")
		}
		if !containsStr(string(data), `"content":"Hello world"`) {
			t.Error("missing content field")
		}
	})

	t.Run("done event", func(t *testing.T) {
		event := AIStreamEvent{
			Type: "done",
			Usage: &struct {
				PromptTokens     int          `json:"prompt_tokens"`
				CompletionTokens int          `json:"completion_tokens"`
				TotalTokens      int          `json:"total_tokens"`
				CreditsCharged   int64        `json:"credits_charged"`
				BrowserUsage     BrowserUsage `json:"browser_usage,omitempty"`
			}{
				PromptTokens:     10,
				CompletionTokens: 20,
				TotalTokens:      30,
				CreditsCharged:   1000,
			},
		}

		data, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("failed to marshal: %v", err)
		}

		if !containsStr(string(data), `"type":"done"`) {
			t.Error("missing type field")
		}
		if !containsStr(string(data), `"credits_charged":1000`) {
			t.Error("missing credits_charged field")
		}
	})

	t.Run("error event", func(t *testing.T) {
		event := AIStreamEvent{
			Type:  "error",
			Error: "Something went wrong",
		}

		data, err := json.Marshal(event)
		if err != nil {
			t.Fatalf("failed to marshal: %v", err)
		}

		if !containsStr(string(data), `"type":"error"`) {
			t.Error("missing type field")
		}
		if !containsStr(string(data), `"error":"Something went wrong"`) {
			t.Error("missing error field")
		}
	})
}

// Helper function for string contains
func containsStr(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || containsHelper(s, substr))
}

func containsHelper(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

type MockUsageService struct {
	ReserveAndChargeFn             func(ctx context.Context, userIdentity, tier, limitKey string, amount int64, metadata UsageReport) error
	ReserveCreditsFn               func(ctx context.Context, userIdentity, tier, limitKey string, amount int64) (string, error)
	FinalizeReservationFn          func(ctx context.Context, reservationID string, actualAmount int64) error
	ReleaseReservationFn           func(ctx context.Context, reservationID string) error
	RetainReservationFn            func(ctx context.Context, reservationID string) error
	ReserveBusinessAccountWithIDFn func(ctx context.Context, accountID, actor, tier, limitKey string, amount int64, operationID string) (string, bool, error)
	RetainBusinessAccountFn        func(ctx context.Context, accountID, actor, reservationID string) error
	ReleaseBusinessAccountFn       func(ctx context.Context, accountID, actor, reservationID string) error
	FinalizeBusinessAccountFn      func(ctx context.Context, accountID, actor, reservationID string, amount int64) error
	FinalizedDebit                 *int64
	AdjustUsageFn                  func(ctx context.Context, userIdentity, limitKey string, adjustment int64, reason string) error
	RecordUsageFn                  func(ctx context.Context, req UsageReport) error
	Calls                          map[string][]interface{}
}

func NewMockUsageService() *MockUsageService {
	return &MockUsageService{Calls: make(map[string][]interface{})}
}

func (m *MockUsageService) ReserveAndCharge(ctx context.Context, userIdentity, tier, limitKey string, amount int64, metadata UsageReport) error {
	m.Calls["ReserveAndCharge"] = append(m.Calls["ReserveAndCharge"], []interface{}{userIdentity, tier, limitKey, amount, metadata})
	if m.ReserveAndChargeFn != nil {
		return m.ReserveAndChargeFn(ctx, userIdentity, tier, limitKey, amount, metadata)
	}
	return nil
}

func (m *MockUsageService) ReserveCredits(ctx context.Context, userIdentity, tier, limitKey string, amount int64) (string, error) {
	m.Calls["ReserveCredits"] = append(m.Calls["ReserveCredits"], []interface{}{userIdentity, tier, limitKey, amount})
	if m.ReserveCreditsFn != nil {
		return m.ReserveCreditsFn(ctx, userIdentity, tier, limitKey, amount)
	}
	if m.ReserveAndChargeFn != nil {
		if err := m.ReserveAndChargeFn(ctx, userIdentity, tier, limitKey, amount, UsageReport{UserIdentity: userIdentity, LimitKey: limitKey, Amount: amount}); err != nil {
			return "", err
		}
	}
	return "test-reservation-id", nil
}

func (m *MockUsageService) ReserveBusinessAccountCredits(_ context.Context, accountID, actor, tier, limitKey string, amount int64) (string, error) {
	m.Calls["ReserveBusinessAccountCredits"] = append(m.Calls["ReserveBusinessAccountCredits"], []interface{}{accountID, actor, tier, limitKey, amount})
	return "account-test-reservation-id", nil
}

func (m *MockUsageService) ReserveBusinessAccountCreditsWithID(ctx context.Context, accountID, actor, tier, limitKey string, amount int64, operationID string) (string, bool, error) {
	m.Calls["ReserveBusinessAccountCreditsWithID"] = append(m.Calls["ReserveBusinessAccountCreditsWithID"], []interface{}{accountID, actor, tier, limitKey, amount, operationID})
	if m.ReserveBusinessAccountWithIDFn != nil {
		return m.ReserveBusinessAccountWithIDFn(ctx, accountID, actor, tier, limitKey, amount, operationID)
	}
	return "account-test-reservation-id", true, nil
}

func (m *MockUsageService) ReserveBusinessAccountUSDSpendCap(_ context.Context, accountID, actor, tier, app string, capMicros int64, operationID string) (string, int64, int64, error) {
	m.Calls["ReserveBusinessAccountUSDSpendCap"] = append(m.Calls["ReserveBusinessAccountUSDSpendCap"], []interface{}{accountID, actor, tier, app, capMicros, operationID})
	return "account-spend-cap-reservation", 1, 10000, nil
}

func (m *MockUsageService) ReserveBusinessAccountInferenceCreditsWithID(ctx context.Context, accountID, actor, tier, appBundleKey string, amount int64, operationID string) (string, bool, error) {
	m.Calls["ReserveBusinessAccountInferenceCreditsWithID"] = append(m.Calls["ReserveBusinessAccountInferenceCreditsWithID"], []interface{}{accountID, actor, tier, appBundleKey, amount, operationID})
	if m.ReserveBusinessAccountWithIDFn != nil {
		return m.ReserveBusinessAccountWithIDFn(ctx, accountID, actor, tier, "ai_credits", amount, operationID)
	}
	return "account-test-reservation-id", true, nil
}

func (m *MockUsageService) BindBusinessAccountBrowserEvidence(_ context.Context, accountID, actor, reservationID, runID, fingerprint string) error {
	m.Calls["BindBusinessAccountBrowserEvidence"] = append(m.Calls["BindBusinessAccountBrowserEvidence"], []interface{}{accountID, actor, reservationID, runID, fingerprint})
	return nil
}

func (m *MockUsageService) FinalizeReservation(ctx context.Context, reservationID string, actualAmount int64) error {
	m.Calls["FinalizeReservation"] = append(m.Calls["FinalizeReservation"], []interface{}{reservationID, actualAmount})
	if m.FinalizeReservationFn != nil {
		return m.FinalizeReservationFn(ctx, reservationID, actualAmount)
	}
	return nil
}

func (m *MockUsageService) ReleaseReservation(ctx context.Context, reservationID string) error {
	m.Calls["ReleaseReservation"] = append(m.Calls["ReleaseReservation"], []interface{}{reservationID})
	if m.ReleaseReservationFn != nil {
		return m.ReleaseReservationFn(ctx, reservationID)
	}
	return nil
}

func (m *MockUsageService) RetainUncertainReservation(ctx context.Context, reservationID string) error {
	m.Calls["RetainUncertainReservation"] = append(m.Calls["RetainUncertainReservation"], []interface{}{reservationID})
	if m.RetainReservationFn != nil {
		return m.RetainReservationFn(ctx, reservationID)
	}
	return nil
}

func (m *MockUsageService) FinalizeBusinessAccountReservationWithCost(ctx context.Context, accountID, actor, reservationID string, amount int64, appBundleKey, model string, costMicros int64, promptTokens, completionTokens int, provider string) error {
	m.Calls["FinalizeBusinessAccountReservationWithCost"] = append(m.Calls["FinalizeBusinessAccountReservationWithCost"], []interface{}{accountID, actor, reservationID, amount, appBundleKey, model, costMicros, promptTokens, completionTokens, provider, int64(0), int64(0), int64(0)})
	if m.FinalizeBusinessAccountFn != nil {
		return m.FinalizeBusinessAccountFn(ctx, accountID, actor, reservationID, amount)
	}
	return nil
}

func (m *MockUsageService) FinalizeBusinessAccountReservationWithDebit(ctx context.Context, accountID, actor, reservationID string, amount int64, appBundleKey, model string, costMicros int64, promptTokens, completionTokens int, provider string) (int64, error) {
	if err := m.FinalizeBusinessAccountReservationWithCost(ctx, accountID, actor, reservationID, amount, appBundleKey, model, costMicros, promptTokens, completionTokens, provider); err != nil {
		return 0, err
	}
	if m.FinalizedDebit != nil {
		return *m.FinalizedDebit, nil
	}
	return amount, nil
}

func (m *MockUsageService) FinalizeBusinessAccountReservationWithBrowserUsage(ctx context.Context, accountID, actor, reservationID string, amount int64, appBundleKey, model string, costMicros int64, promptTokens, completionTokens int, provider string, sessionMinutes, actions, bytes int64, runID, sessionID, evidenceFingerprint string) error {
	m.Calls["FinalizeBusinessAccountReservationWithCost"] = append(m.Calls["FinalizeBusinessAccountReservationWithCost"], []interface{}{accountID, actor, reservationID, amount, appBundleKey, model, costMicros, promptTokens, completionTokens, provider, sessionMinutes, actions, bytes, runID, sessionID, evidenceFingerprint})
	if m.FinalizeBusinessAccountFn != nil {
		return m.FinalizeBusinessAccountFn(ctx, accountID, actor, reservationID, amount)
	}
	return nil
}

func (m *MockUsageService) ReleaseBusinessAccountReservation(ctx context.Context, accountID, actor, reservationID string) error {
	m.Calls["ReleaseBusinessAccountReservation"] = append(m.Calls["ReleaseBusinessAccountReservation"], []interface{}{accountID, actor, reservationID})
	if m.ReleaseBusinessAccountFn != nil {
		return m.ReleaseBusinessAccountFn(ctx, accountID, actor, reservationID)
	}
	return nil
}

func (m *MockUsageService) RetainUncertainBusinessAccountReservation(ctx context.Context, accountID, actor, reservationID string) error {
	m.Calls["RetainUncertainBusinessAccountReservation"] = append(m.Calls["RetainUncertainBusinessAccountReservation"], []interface{}{accountID, actor, reservationID})
	if m.RetainBusinessAccountFn != nil {
		return m.RetainBusinessAccountFn(ctx, accountID, actor, reservationID)
	}
	return nil
}

func (m *MockUsageService) RecordBusinessAccountUsage(_ context.Context, accountID, actor, tier, limitKey string, amount int64, operationID, appBundleKey, model string, costMicros int64, promptTokens, completionTokens int, provider string) error {
	m.Calls["RecordBusinessAccountUsage"] = append(m.Calls["RecordBusinessAccountUsage"], []interface{}{accountID, actor, tier, limitKey, amount, operationID, appBundleKey, model, costMicros, promptTokens, completionTokens, provider})
	return nil
}

func (m *MockUsageService) AdjustBusinessAccountUsage(_ context.Context, accountID, limitKey string, adjustment int64) error {
	m.Calls["AdjustBusinessAccountUsage"] = append(m.Calls["AdjustBusinessAccountUsage"], []interface{}{accountID, limitKey, adjustment})
	return nil
}

func (m *MockUsageService) AdjustUsage(ctx context.Context, userIdentity, limitKey string, adjustment int64, reason string) error {
	m.Calls["AdjustUsage"] = append(m.Calls["AdjustUsage"], []interface{}{userIdentity, limitKey, adjustment, reason})
	if m.AdjustUsageFn != nil {
		return m.AdjustUsageFn(ctx, userIdentity, limitKey, adjustment, reason)
	}
	return nil
}

func (m *MockUsageService) RecordUsage(ctx context.Context, req UsageReport) error {
	m.Calls["RecordUsage"] = append(m.Calls["RecordUsage"], []interface{}{req})
	if m.RecordUsageFn != nil {
		return m.RecordUsageFn(ctx, req)
	}
	return nil
}

// Compile-time checks for the billing authority required by metered inference.
var _ BusinessAccountUsageServicer = (*MockUsageService)(nil)

// MockAccountService implements AccountServicer for testing tier lookup.
type MockAccountService struct {
	GetSubscriptionFn         func(userIdentity string) (*landing_page_business_suite_v1.SubscriptionStatus, error)
	GetBusinessSubscriptionFn func(userIdentity, businessAccountID string) (*landing_page_business_suite_v1.SubscriptionStatus, error)
}

func (m *MockAccountService) GetSubscriptionContext(_ context.Context, userIdentity string) (*landing_page_business_suite_v1.SubscriptionStatus, error) {
	if m.GetSubscriptionFn != nil {
		return m.GetSubscriptionFn(userIdentity)
	}
	tier := "pro"
	return &landing_page_business_suite_v1.SubscriptionStatus{PlanTier: &tier}, nil
}

func (m *MockAccountService) GetSubscriptionForBusinessAccountContext(_ context.Context, userIdentity, businessAccountID string) (*landing_page_business_suite_v1.SubscriptionStatus, error) {
	if m.GetBusinessSubscriptionFn != nil {
		return m.GetBusinessSubscriptionFn(userIdentity, businessAccountID)
	}
	return m.GetSubscriptionContext(context.Background(), userIdentity)
}

// Compile-time check
var _ AccountServicer = (*MockAccountService)(nil)

func TestBillingIdentityAndTierScopesSelectedBusinessAccount(t *testing.T) {
	accounts := map[string]string{"acct-one": "pro", "acct-two": "free"}
	accountService := &MockAccountService{GetBusinessSubscriptionFn: func(_ string, id string) (*landing_page_business_suite_v1.SubscriptionStatus, error) {
		tier := accounts[id]
		return &landing_page_business_suite_v1.SubscriptionStatus{PlanTier: &tier}, nil
	}}
	svc := NewMeteredInferenceService(MeteredInferenceServiceOptions{AccountService: accountService})

	firstIdentity, firstTier, err := svc.billingIdentityAndTier(context.Background(), "buyer@example.com", "acct-one")
	if err != nil {
		t.Fatal(err)
	}
	secondIdentity, secondTier, err := svc.billingIdentityAndTier(context.Background(), "buyer@example.com", "acct-two")
	if err != nil {
		t.Fatal(err)
	}
	if firstIdentity != "buyer@example.com" || secondIdentity != "buyer@example.com" {
		t.Fatalf("actor attribution was not preserved: %q, %q", firstIdentity, secondIdentity)
	}
	if firstTier != "pro" || secondTier != "free" {
		t.Fatalf("account-specific tiers not selected: %q, %q", firstTier, secondTier)
	}
}

// MockAPIKeyService implements APIKeyServicer for testing API key retrieval.
type MockAPIKeyService struct {
	GetFn func(ctx context.Context, provider string) (string, error)
}

func (m *MockAPIKeyService) Get(ctx context.Context, provider string) (string, error) {
	if m.GetFn != nil {
		return m.GetFn(ctx, provider)
	}
	return "test-api-key", nil
}

// Compile-time check
var _ APIKeyServicer = (*MockAPIKeyService)(nil)

// MockFlusherResponseWriter wraps httptest.ResponseRecorder with Flush capability.
type MockFlusherResponseWriter struct {
	*httptest.ResponseRecorder
	FlushCalled int
}

func NewMockFlusherResponseWriter() *MockFlusherResponseWriter {
	return &MockFlusherResponseWriter{
		ResponseRecorder: httptest.NewRecorder(),
	}
}

func (m *MockFlusherResponseWriter) Flush() {
	m.FlushCalled++
}

// TestExecuteChat_Success tests a successful non-streaming chat request.
func TestBrowserUsageRejectsNegativeCounters(t *testing.T) {
	for _, usage := range []BrowserUsage{{SessionMinutes: -1}, {Actions: -1}, {Bytes: -1}} {
		if err := usage.validate(); err == nil {
			t.Fatalf("negative browser usage accepted: %+v", usage)
		}
	}
	if err := (BrowserUsage{SessionMinutes: 3, Actions: 12, Bytes: 4096}).validate(); err != nil {
		t.Fatalf("valid browser usage rejected: %v", err)
	}
}

type fixedBrowserEvidenceAttester struct {
	got      BrowserEvidenceProof
	result   AttestedBrowserUsage
	err      error
	verified int
}

type browserSessionSettlementStub struct {
	*MockUsageService
	aggregate commerce.BrowserGatewayAggregate
	finalized []interface{}
}

func (s *browserSessionSettlementStub) BusinessAccountBrowserGatewayAggregate(context.Context, string, string, string) (commerce.BrowserGatewayAggregate, error) {
	return s.aggregate, nil
}

func (*browserSessionSettlementStub) ReserveBusinessAccountBrowserSession(context.Context, string, string, string, string, int64, string) (string, bool, error) {
	return "", false, errors.New("unexpected reservation during reconciliation")
}

func (*browserSessionSettlementStub) BindBusinessAccountBrowserSession(context.Context, string, string, string, string, string, string, string) error {
	return errors.New("unexpected bind during reconciliation")
}

func (*browserSessionSettlementStub) BeginBusinessAccountBrowserGatewayReceipt(context.Context, string, string, string, string, string, string, string, string, string, string, int64) (bool, error) {
	return false, errors.New("unexpected dispatch during reconciliation")
}

func (*browserSessionSettlementStub) RecordBusinessAccountBrowserGatewayReceipt(context.Context, string, string, string, commerce.BrowserGatewayReceipt) error {
	return errors.New("unexpected receipt write during reconciliation")
}

func (*browserSessionSettlementStub) MarkBusinessAccountBrowserGatewayUncertain(context.Context, string, string, string, string) error {
	return errors.New("unexpected uncertainty update during reconciliation")
}

func (s *browserSessionSettlementStub) FinalizeBusinessAccountBrowserSession(_ context.Context, account, actor, reservation, run, session, grantFingerprint, proofFingerprint, provider string, aggregate commerce.BrowserGatewayAggregate, minutes, actions, bytes int64) error {
	s.finalized = []interface{}{account, actor, reservation, run, session, grantFingerprint, proofFingerprint, provider, aggregate, minutes, actions, bytes}
	return nil
}

type unavailableBrowserEvidenceAttester struct{ readyCalls int }

func (a *unavailableBrowserEvidenceAttester) Ready(context.Context) error {
	a.readyCalls++
	return errors.New("operator-issued LPBS service credential is absent")
}

func (*unavailableBrowserEvidenceAttester) VerifyAndConsumeBrowserEvidence(context.Context, BrowserEvidenceProof) (AttestedBrowserUsage, error) {
	return AttestedBrowserUsage{}, errors.New("unreachable: attestation must be preflighted")
}

func TestBrowserEvidenceIdentityReadinessBlocksBeforeReservationAndInference(t *testing.T) {
	for _, streaming := range []bool{false, true} {
		t.Run(map[bool]string{false: "chat", true: "stream"}[streaming], func(t *testing.T) {
			usage := NewMockUsageService()
			attester := &unavailableBrowserEvidenceAttester{}
			service := &MeteredInferenceService{usageService: usage, browserEvidenceAttester: attester}
			request := AIRequest{Model: "openai/gpt-4o-mini", Messages: []AIMessage{{Role: "user", Content: "hello"}}, BusinessAccountID: "acct-test", Metadata: AIMetadata{BrowserEvidence: &BrowserEvidenceProof{RunID: "run-1", GrantReceipt: "grant", Reference: "proof"}}}
			var err error
			if streaming {
				err = service.ExecuteChatStream(context.Background(), "actor", request, httptest.NewRecorder())
			} else {
				_, err = service.ExecuteChat(context.Background(), "actor", request)
			}
			if err == nil || !strings.Contains(err.Error(), "verifier identity is unavailable") {
				t.Fatalf("unavailable attester error=%v", err)
			}
			if attester.readyCalls != 1 || len(usage.Calls["ReserveBusinessAccountCreditsWithID"]) != 0 || len(usage.Calls["ReserveCredits"]) != 0 {
				t.Fatalf("not ready attester reached billing/provider path: ready=%d calls=%#v", attester.readyCalls, usage.Calls)
			}
		})
	}
}

func (a *fixedBrowserEvidenceAttester) VerifyAndConsumeBrowserEvidence(_ context.Context, proof BrowserEvidenceProof) (AttestedBrowserUsage, error) {
	a.got = proof
	a.verified++
	return a.result, a.err
}

func TestClosedBrowserSessionReconcilesImmutableGatewayAggregate(t *testing.T) {
	const account, actor, reservation, run, session, grant, proofRef = "acct-7", "operator@example.test", "7e026a72-90ba-4e0b-9897-b2b09dc8a750", "87026a72-90ba-4e0b-9897-b2b09dc8a750", "bas-session-7", "grant-7", "opaque-proof-7"
	aggregate := commerce.BrowserGatewayAggregate{Credits: 15, CostMicros: 820, PromptTokens: 21, CompletionTokens: 9, Operations: 2}
	usage := &browserSessionSettlementStub{MockUsageService: NewMockUsageService(), aggregate: aggregate}
	attester := &fixedBrowserEvidenceAttester{result: AttestedBrowserUsage{RunID: run, ReservationID: reservation, SessionID: session, State: "closed", SessionMinutes: 4, Actions: 12, Bytes: 4096}}
	service := &MeteredInferenceService{usageService: usage, browserEvidenceAttester: attester}
	binding := BrowserSessionBinding{ReservationID: reservation, RunID: run, SessionID: session, GrantReceipt: grant}
	proof := BrowserEvidenceProof{RunID: run, GrantReceipt: grant, Reference: proofRef}
	if err := service.reconcileClosedBrowserSessionAuthorized(context.Background(), actor, account, binding, proof); err != nil {
		t.Fatal(err)
	}
	if attester.verified != 1 || attester.got.ReservationID != reservation || attester.got.Reference != proofRef {
		t.Fatalf("attester received wrong proof binding: %+v (calls=%d)", attester.got, attester.verified)
	}
	if len(usage.finalized) != 12 {
		t.Fatalf("finalization fields = %#v", usage.finalized)
	}
	if usage.finalized[0] != account || usage.finalized[1] != actor || usage.finalized[2] != reservation || usage.finalized[3] != run || usage.finalized[4] != session {
		t.Fatalf("finalization scope = %#v", usage.finalized[:5])
	}
	if usage.finalized[6] != browserEvidenceFingerprint(proofRef) || usage.finalized[7] != "" || usage.finalized[8] != aggregate {
		t.Fatalf("settlement did not bind proof and persisted Gateway aggregate: %#v", usage.finalized[6:9])
	}
	if usage.finalized[9] != int64(4) || usage.finalized[10] != int64(12) || usage.finalized[11] != int64(4096) {
		t.Fatalf("caller/browser counters replaced attested measurements: %#v", usage.finalized[9:])
	}
}

func TestClosedBrowserSessionPublicReconciliationKeepsBillingScopeFailClosed(t *testing.T) {
	attester := &fixedBrowserEvidenceAttester{result: AttestedBrowserUsage{RunID: "87026a72-90ba-4e0b-9897-b2b09dc8a750", ReservationID: "7e026a72-90ba-4e0b-9897-b2b09dc8a750", SessionID: "bas-session-7", State: "closed"}}
	usage := &browserSessionSettlementStub{MockUsageService: NewMockUsageService(), aggregate: commerce.BrowserGatewayAggregate{Operations: 1}}
	service := &MeteredInferenceService{usageService: usage, browserEvidenceAttester: attester}
	binding := BrowserSessionBinding{ReservationID: "7e026a72-90ba-4e0b-9897-b2b09dc8a750", RunID: "87026a72-90ba-4e0b-9897-b2b09dc8a750", SessionID: "bas-session-7", GrantReceipt: "grant-7"}
	err := service.ReconcileClosedBrowserSession(context.Background(), "operator@example.test", "acct-7", binding, BrowserEvidenceProof{RunID: binding.RunID, GrantReceipt: binding.GrantReceipt, Reference: "opaque-proof-7"})
	if !errors.Is(err, ErrBillingScopeUnavailable) {
		t.Fatalf("public reconciliation error = %v, want fail-closed billing scope", err)
	}
	if attester.verified != 0 || usage.finalized != nil {
		t.Fatalf("closed proof or settlement reached without billing scope: verified=%d finalized=%#v", attester.verified, usage.finalized)
	}
}

func TestClosedBrowserSessionWithoutGatewayChildrenDoesNotConsumeProof(t *testing.T) {
	attester := &fixedBrowserEvidenceAttester{}
	usage := &browserSessionSettlementStub{MockUsageService: NewMockUsageService()}
	service := &MeteredInferenceService{usageService: usage, browserEvidenceAttester: attester}
	binding := BrowserSessionBinding{ReservationID: "7e026a72-90ba-4e0b-9897-b2b09dc8a750", RunID: "87026a72-90ba-4e0b-9897-b2b09dc8a750", SessionID: "bas-session-7", GrantReceipt: "grant-7"}
	err := service.reconcileClosedBrowserSessionAuthorized(context.Background(), "operator@example.test", "acct-7", binding, BrowserEvidenceProof{RunID: binding.RunID, GrantReceipt: binding.GrantReceipt, Reference: "opaque-proof-7"})
	if err == nil || !strings.Contains(err.Error(), "no completed Gateway operation receipt") {
		t.Fatalf("empty session aggregate error = %v", err)
	}
	if attester.verified != 0 {
		t.Fatalf("proof was consumed for a session without model operations: %d", attester.verified)
	}
}

func TestCallerReportedBrowserUsageCannotReachSettlement(t *testing.T) {
	err := validateBrowserEvidenceInput(AIMetadata{BrowserUsage: BrowserUsage{SessionMinutes: 2, Actions: 9, Bytes: 1024}})
	if err == nil || !strings.Contains(err.Error(), "caller-reported browser usage") {
		t.Fatalf("caller supplied browser measurements were not rejected: %v", err)
	}
}

func TestBrowserInferenceRequiresRunGrantProofBoundToReservation(t *testing.T) {
	if err := validateInferenceBrowserEvidence("browser.plan", AIMetadata{}); err == nil || !strings.Contains(err.Error(), "BAS run, grant and session binding") {
		t.Fatalf("browser inference without evidence error=%v, want fail-closed run/grant requirement", err)
	}
	proof := &BrowserEvidenceProof{RunID: "run-1", GrantReceipt: "grant-1", Reference: "opaque-proof-1"}
	if err := validateInferenceBrowserEvidence("browser.plan", AIMetadata{BrowserEvidence: proof}); err == nil || !strings.Contains(err.Error(), "only after provider operations finish") {
		t.Fatalf("pre-close BAS proof must not authorize inference dispatch: %v", err)
	}
	binding := &BrowserSessionBinding{RunID: "87026a72-90ba-4e0b-9897-b2b09dc8a750", SessionID: "bas-session-1", GrantReceipt: "grant-1"}
	if err := validateInferenceBrowserEvidence("browser.plan", AIMetadata{BrowserSession: binding}); err != nil {
		t.Fatalf("valid BAS open-session binding rejected: %v", err)
	}
	if err := validateInferenceBrowserEvidence("classify.fast", AIMetadata{}); err != nil {
		t.Fatalf("non-browser inference unexpectedly requires browser evidence: %v", err)
	}
}

func TestBrowserInferenceRequiresBoundedGatewayRootOperation(t *testing.T) {
	if err := validateInferenceRootOperationID("browser.plan", ""); err == nil || !strings.Contains(err.Error(), "requires gateway_root_operation_id") {
		t.Fatalf("browser inference without recovery identity error=%v", err)
	}
	if err := validateInferenceRootOperationID("browser.plan", "short"); err == nil || !strings.Contains(err.Error(), "bounded") {
		t.Fatalf("malformed browser root operation accepted: %v", err)
	}
	root := strings.Repeat("d", 64)
	if err := validateInferenceRootOperationID("browser.plan", root); err != nil {
		t.Fatalf("valid browser root operation rejected: %v", err)
	}
	if err := validateInferenceRootOperationID("chat.default", ""); err != nil {
		t.Fatalf("legacy non-browser request unexpectedly requires a root: %v", err)
	}
}

func TestBASProofResolutionRejectsWrongRunOrUnclosedSession(t *testing.T) {
	proof := &BrowserEvidenceProof{RunID: "run-17", GrantReceipt: "grant-exact", Reference: "opaque-proof"}
	for _, observation := range []AttestedBrowserUsage{
		{RunID: "run-other", ReservationID: "reservation-1", SessionID: "session-9", State: "closed", Actions: 2},
		{RunID: "run-17", ReservationID: "reservation-1", SessionID: "session-9", State: "open", Actions: 2},
	} {
		service := &MeteredInferenceService{browserEvidenceAttester: &fixedBrowserEvidenceAttester{result: observation}}
		if _, err := service.resolveBrowserUsage(context.Background(), proof, "reservation-1"); err == nil {
			t.Fatalf("unbound BAS observation accepted: %+v", observation)
		}
	}
}

func TestBASProofUsesExistingIdempotentLPBSReserveAndRejectsReplayBeforeDispatch(t *testing.T) {
	usage := NewMockUsageService()
	service := &MeteredInferenceService{usageService: usage}
	proof := &BrowserEvidenceProof{RunID: "run-17", GrantReceipt: "grant-exact", Reference: "opaque-proof"}
	rootOperationID := strings.Repeat("a", 64)
	operationID := browserEvidenceOperationID(rootOperationID)
	if len(operationID) != 36 || operationID[14] != '5' || !strings.ContainsRune("89ab", rune(operationID[19])) {
		t.Fatalf("proof-derived operation id is not a PostgreSQL UUID: %q", operationID)
	}
	first, err := service.reserveCredits(context.Background(), "buyer@example.com", "acct-fixture", "pro", "fixture-app", 50, proof, rootOperationID)
	if err != nil || first != "account-test-reservation-id" {
		t.Fatalf("first browser reservation id=%q err=%v", first, err)
	}
	calls := usage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]
	if len(calls) != 1 || calls[0].([]interface{})[3] != "fixture-app" || calls[0].([]interface{})[5] != operationID {
		t.Fatalf("browser reservation did not use stable proof idempotency: %#v", calls)
	}
	usage.ReserveBusinessAccountWithIDFn = func(context.Context, string, string, string, string, int64, string) (string, bool, error) {
		return "existing-reservation", false, nil
	}
	if _, err := service.reserveCredits(context.Background(), "buyer@example.com", "acct-fixture", "pro", "fixture-app", 50, proof, rootOperationID); !errors.Is(err, ErrBrowserEvidenceReplay) {
		t.Fatalf("replayed browser proof reserve error=%v, want replay denial", err)
	}
}

func TestGatewayRootOperationReplayRefusedBeforeSecondInferenceDispatch(t *testing.T) {
	usage := NewMockUsageService()
	service := &MeteredInferenceService{usageService: usage}
	rootOperationID := strings.Repeat("b", 64)
	first, err := service.reserveCredits(context.Background(), "buyer@example.com", "acct-fixture", "pro", "fixture-app", 50, nil, rootOperationID)
	if err != nil || first != "account-test-reservation-id" {
		t.Fatalf("first root-bound reservation id=%q err=%v", first, err)
	}
	operationID := browserEvidenceOperationID(rootOperationID)
	calls := usage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]
	if len(calls) != 1 || calls[0].([]interface{})[3] != "fixture-app" || calls[0].([]interface{})[5] != operationID {
		t.Fatalf("Gateway root operation was not used as LPBS idempotency input: %#v", calls)
	}
	usage.ReserveBusinessAccountWithIDFn = func(context.Context, string, string, string, string, int64, string) (string, bool, error) {
		return "existing-reservation", false, nil
	}
	if _, err := service.reserveCredits(context.Background(), "buyer@example.com", "acct-fixture", "pro", "fixture-app", 50, nil, rootOperationID); !errors.Is(err, ErrInferenceOperationReplay) {
		t.Fatalf("replayed Gateway root operation error=%v, want dispatch refusal", err)
	}
}

func TestInferenceReservationRejectsMissingAccountWithoutPersonalFallback(t *testing.T) {
	usage := NewMockUsageService()
	usage.ReserveCreditsFn = func(context.Context, string, string, string, int64) (string, error) {
		t.Fatal("metered inference must never reserve against a personal wallet")
		return "", nil
	}
	service := &MeteredInferenceService{usageService: usage}

	if _, err := service.reserveCredits(context.Background(), "actor@example.test", "", "pro", "web-console", 1, nil, ""); !errors.Is(err, ErrBillingAccountRequired) {
		t.Fatalf("reservation without selected account error=%v, want ErrBillingAccountRequired", err)
	}
	if len(usage.Calls["ReserveCredits"]) != 0 || len(usage.Calls["ReserveBusinessAccountCredits"]) != 0 {
		t.Fatalf("missing-account rejection mutated a billing path: %#v", usage.Calls)
	}
}

func TestClosedBASProofBindsBrowserMeasurementsToTokenSettlement(t *testing.T) {
	usage := NewMockUsageService()
	attester := &fixedBrowserEvidenceAttester{
		result: AttestedBrowserUsage{RunID: "run-17", ReservationID: "reservation-1", SessionID: "session-9", State: "closed", SessionMinutes: 4, Actions: 13, Bytes: 8192},
	}
	service := &MeteredInferenceService{usageService: usage, browserEvidenceAttester: attester}
	proof := &BrowserEvidenceProof{RunID: "run-17", GrantReceipt: "grant-exact", Reference: "opaque-proof"}
	if err := validateBrowserEvidenceInput(AIMetadata{BrowserEvidence: proof}); err != nil {
		t.Fatal(err)
	}
	if err := service.bindBrowserEvidence(context.Background(), "buyer@example.com", "acct-fixture", "reservation-1", proof); err != nil {
		t.Fatal(err)
	}
	bindings := usage.Calls["BindBusinessAccountBrowserEvidence"]
	if len(bindings) != 1 || bindings[0].([]interface{})[2] != "reservation-1" || bindings[0].([]interface{})[3] != "run-17" {
		t.Fatalf("proof was not bound to the exact LPBS reservation and run: %#v", bindings)
	}
	browserUsage, err := service.resolveBrowserUsage(context.Background(), proof, "reservation-1")
	if err != nil {
		t.Fatal(err)
	}
	boundProof := *proof
	boundProof.ReservationID = "reservation-1"
	if attester.verified != 1 || attester.got != boundProof {
		t.Fatalf("attester request=%+v calls=%d", attester.got, attester.verified)
	}
	proofDigest := sha256.Sum256([]byte(proof.Reference))
	wantBrowserUsage := BrowserUsage{SessionMinutes: 4, Actions: 13, Bytes: 8192, RunID: "run-17", SessionID: "session-9", EvidenceFingerprint: hex.EncodeToString(proofDigest[:])}
	if browserUsage != wantBrowserUsage {
		t.Fatalf("attested usage=%+v", browserUsage)
	}
	if err := service.finalizeReservationWithCost(context.Background(), "buyer@example.com", "acct-fixture", "reservation-1", 123, "browser-automation-studio", "openai/gpt-4o-mini", 77, 21, 8, "openrouter", browserUsage); err != nil {
		t.Fatal(err)
	}
	settlements := usage.Calls["FinalizeBusinessAccountReservationWithCost"]
	if len(settlements) != 1 {
		t.Fatalf("settlements=%d, want 1", len(settlements))
	}
	settlement := settlements[0].([]interface{})
	if settlement[5] != "openai/gpt-4o-mini" || settlement[6] != int64(77) || settlement[7] != 21 || settlement[8] != 8 || settlement[9] != "openrouter" || settlement[10] != int64(4) || settlement[11] != int64(13) || settlement[12] != int64(8192) || settlement[13] != "run-17" || settlement[14] != "session-9" || settlement[15] != hex.EncodeToString(proofDigest[:]) {
		t.Fatalf("single LPBS receipt did not reconcile model/token/browser evidence: %#v", settlement)
	}
}

func TestFinalizeReservationWithBrowserUsageUsesAccountReceiptAdapter(t *testing.T) {
	usage := NewMockUsageService()
	service := &MeteredInferenceService{usageService: usage}
	err := service.finalizeReservationWithCost(context.Background(), "actor@example.com", "acct-1", "reservation-1", 23, "browser-automation-studio", "provider/model", 17, 5, 3, "provider", BrowserUsage{SessionMinutes: 7, Actions: 11, Bytes: 2048})
	if err != nil {
		t.Fatal(err)
	}
	calls := usage.Calls["FinalizeBusinessAccountReservationWithCost"]
	if len(calls) != 1 {
		t.Fatalf("account receipt adapter calls=%d, want 1", len(calls))
	}
	got := calls[0].([]interface{})
	if got[0] != "acct-1" || got[1] != "actor@example.com" || got[2] != "reservation-1" || got[10] != int64(7) || got[11] != int64(11) || got[12] != int64(2048) {
		t.Fatalf("account receipt adapter args=%#v", got)
	}
}

type ownedInferenceFixture struct {
	service          *MeteredInferenceService
	request          InferenceRequest
	usage            *MockUsageService
	accountCalls     int
	providerCalls    int
	providerResponse OpenRouterChatResponse
	providerError    error
	streamUsage      *OpenRouterUsage
	streamError      error
	streamChunk      string
}

func newOwnedInferenceFixture(t *testing.T) *ownedInferenceFixture {
	t.Helper()
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatalf("EmbeddedCreditFeatureRegistry: %v", err)
	}
	fixture := &ownedInferenceFixture{
		usage: NewMockUsageService(),
		providerResponse: OpenRouterChatResponse{
			ID: "inference-fixture", Content: "measured response",
			Usage: OpenRouterUsage{PromptTokens: 10, CompletionTokens: 20, TotalTokens: 30, CostMicros: 1234, UsageReported: true, CostReported: true},
		},
		streamUsage: &OpenRouterUsage{PromptTokens: 10, CompletionTokens: 3, TotalTokens: 13},
		request: InferenceRequest{
			Role: "author.generator", BusinessAccountID: "acct-test",
			Messages: []AIMessage{{Role: "user", Content: "Hello"}},
			Metadata: AIMetadata{GatewayRootOperationID: strings.Repeat("a", 32)},
		},
	}
	accounts := &MockAccountService{GetBusinessSubscriptionFn: func(_ string, accountID string) (*landing_page_business_suite_v1.SubscriptionStatus, error) {
		fixture.accountCalls++
		if accountID != "acct-test" {
			t.Fatalf("subscription account = %q, want acct-test", accountID)
		}
		tier := "business-pro"
		return &landing_page_business_suite_v1.SubscriptionStatus{PlanTier: &tier}, nil
	}}
	provider := &MockOpenRouterClient{
		ChatFn: func(_ context.Context, request OpenRouterChatRequest) (*OpenRouterChatResponse, error) {
			fixture.providerCalls++
			if fixture.providerError != nil {
				return nil, fixture.providerError
			}
			response := fixture.providerResponse
			response.Model = request.Model
			return &response, nil
		},
		ChatStreamFn: func(_ context.Context, _ OpenRouterChatRequest, onChunk func(string)) (*OpenRouterUsage, error) {
			fixture.providerCalls++
			if fixture.streamChunk != "" && onChunk != nil {
				onChunk(fixture.streamChunk)
			}
			return fixture.streamUsage, fixture.streamError
		},
	}
	fixture.service = &MeteredInferenceService{
		usageService: fixture.usage, accountService: accounts, openRouterClient: provider,
		modelPricing: defaultModelPricing(), rolePolicies: DefaultRolePolicies(), creditFeatureOwners: owners,
		log: func(string, map[string]interface{}) {},
	}
	return fixture
}

func TestExecuteChatRequiresVerifiedAccountScope(t *testing.T) {
	for _, tc := range []struct {
		name, accountID string
		wantErr         error
	}{
		{name: "missing account", wantErr: ErrBillingAccountRequired},
		{name: "caller supplied account without verified owner", accountID: "acct-test", wantErr: ErrBillingScopeUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newOwnedInferenceFixture(t)
			_, err := fixture.service.ExecuteChat(context.Background(), "actor@example.com", AIRequest{
				Model: "openai/gpt-4o-mini", BusinessAccountID: tc.accountID,
				Messages: []AIMessage{{Role: "user", Content: "Hello"}},
			})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("legacy ExecuteChat error = %v, want %v", err, tc.wantErr)
			}
			if fixture.accountCalls != 0 || fixture.providerCalls != 0 || len(fixture.usage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]) != 0 {
				t.Fatalf("refused scope crossed a side-effect boundary: account=%d provider=%d reserve=%#v", fixture.accountCalls, fixture.providerCalls, fixture.usage.Calls)
			}
		})
	}
}

func TestExecuteInferenceForCallerBillingLifecycle(t *testing.T) {
	cases := []struct {
		name                           string
		promptTokens, completionTokens int
		reservationErr, providerErr    error
		accountErr                     error
		retainErr, releaseErr          error
		wantErr                        error
		wantErrText                    string
		wantReserve, wantSettle        int
		wantProvider                   int
		wantRelease, wantRetain        int
		wantRetentionFailure           bool
		wantCleanupFailure             bool
		wantCost                       int64
		wantDebit                      int64
	}{
		{name: "settles default measured usage", promptTokens: 10, completionTokens: 20, wantReserve: 1, wantProvider: 1, wantSettle: 1, wantCost: 13_500},
		{name: "insufficient credits stop before provider", reservationErr: ErrInsufficientCredits, wantErr: ErrInsufficientCredits, wantReserve: 1},
		{name: "under estimate settles lower measured charge", promptTokens: 5, completionTokens: 2, wantReserve: 1, wantProvider: 1, wantSettle: 1, wantCost: 1_950},
		{name: "over estimate reports the wallet's capped debit", promptTokens: 500, completionTokens: 5000, wantReserve: 1, wantProvider: 1, wantSettle: 1, wantCost: 3_075_000, wantDebit: 900_900},
		{name: "account tier failure fails closed", accountErr: errors.New("subscription authority unavailable"), wantErrText: "failed to get user tier"},
		{name: "provider ambiguity retains reservation", providerErr: context.DeadlineExceeded, wantErr: ErrInferenceOutcomeUncertain, wantErrText: "openrouter", wantReserve: 1, wantProvider: 1, wantRetain: 1},
		{name: "retention failure remains explicit", providerErr: context.DeadlineExceeded, retainErr: errors.New("retention unavailable"), wantErr: ErrInferenceOutcomeUncertain, wantErrText: "could not be retained", wantReserve: 1, wantProvider: 1, wantRetain: 1, wantRetentionFailure: true},
		{name: "definitive rejection releases unused hold", providerErr: errors.Join(ErrProvider, ErrProviderRequestRejected), wantErr: ErrProviderRequestRejected, wantReserve: 1, wantProvider: 1, wantRelease: 1},
		{name: "release failure remains explicit", providerErr: errors.Join(ErrProvider, ErrProviderRequestRejected), releaseErr: errors.New("release unavailable"), wantErr: ErrProviderRequestRejected, wantReserve: 1, wantProvider: 1, wantRelease: 1, wantCleanupFailure: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newOwnedInferenceFixture(t)
			fixture.providerResponse.Usage.PromptTokens = tc.promptTokens
			fixture.providerResponse.Usage.CompletionTokens = tc.completionTokens
			fixture.providerResponse.Usage.TotalTokens = tc.promptTokens + tc.completionTokens
			fixture.providerError = tc.providerErr
			if tc.accountErr != nil {
				fixture.service.accountService = &MockAccountService{GetBusinessSubscriptionFn: func(string, string) (*landing_page_business_suite_v1.SubscriptionStatus, error) {
					fixture.accountCalls++
					return nil, tc.accountErr
				}}
			}
			fixture.usage.ReserveBusinessAccountWithIDFn = func(_ context.Context, _, _, _, _ string, _ int64, _ string) (string, bool, error) {
				if tc.reservationErr != nil {
					return "", false, tc.reservationErr
				}
				return "account-test-reservation-id", true, nil
			}
			fixture.usage.RetainBusinessAccountFn = func(context.Context, string, string, string) error { return tc.retainErr }
			fixture.usage.ReleaseBusinessAccountFn = func(context.Context, string, string, string) error { return tc.releaseErr }
			wantDebit := tc.wantCost
			if tc.wantDebit > 0 {
				wantDebit = tc.wantDebit
				fixture.usage.FinalizedDebit = &wantDebit
			}

			response, err := fixture.service.ExecuteInferenceForCaller(context.Background(), "actor@example.com", "web-console", fixture.request)
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("ExecuteInferenceForCaller error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && tc.wantErrText == "" && err != nil {
				t.Fatalf("ExecuteInferenceForCaller: %v", err)
			}
			if tc.wantErrText != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErrText)) {
				t.Fatalf("ExecuteInferenceForCaller error = %v, want text %q", err, tc.wantErrText)
			}
			if errors.Is(err, ErrInferenceReservationRetentionFailed) != tc.wantRetentionFailure || errors.Is(err, ErrInferenceReservationCleanupFailed) != tc.wantCleanupFailure {
				t.Fatalf("cleanup classification retention=%t release=%t, want %t/%t: %v", errors.Is(err, ErrInferenceReservationRetentionFailed), errors.Is(err, ErrInferenceReservationCleanupFailed), tc.wantRetentionFailure, tc.wantCleanupFailure, err)
			}
			reservations := fixture.usage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]
			settlements := fixture.usage.Calls["FinalizeBusinessAccountReservationWithCost"]
			if len(reservations) != tc.wantReserve || len(settlements) != tc.wantSettle || fixture.providerCalls != tc.wantProvider {
				t.Fatalf("reserve/provider/settle calls = %d/%d/%d, want %d/%d/%d", len(reservations), fixture.providerCalls, len(settlements), tc.wantReserve, tc.wantProvider, tc.wantSettle)
			}
			if len(fixture.usage.Calls["ReleaseBusinessAccountReservation"]) != tc.wantRelease || len(fixture.usage.Calls["RetainUncertainBusinessAccountReservation"]) != tc.wantRetain {
				t.Fatalf("release/retain calls = %d/%d, want %d/%d", len(fixture.usage.Calls["ReleaseBusinessAccountReservation"]), len(fixture.usage.Calls["RetainUncertainBusinessAccountReservation"]), tc.wantRelease, tc.wantRetain)
			}
			if len(fixture.usage.Calls["RecordUsage"]) != 0 {
				t.Fatalf("account-scoped inference must not write personal usage: %#v", fixture.usage.Calls["RecordUsage"])
			}
			if tc.wantSettle == 1 {
				settlement := settlements[0].([]interface{})
				if settlement[0] != "acct-test" || settlement[1] != "actor@example.com" || settlement[3] != tc.wantCost || settlement[4] != "web-console" || settlement[5] != "openai/gpt-4o-mini" || settlement[6] != int64(1234) || settlement[7] != tc.promptTokens || settlement[8] != tc.completionTokens || settlement[9] != "openrouter" {
					t.Fatalf("settlement = %#v, want independently specified account, actor, app, price and measured usage", settlement)
				}
				if response == nil || response.CreditsCharged != wantDebit || response.BusinessAccountID != "acct-test" || response.AccountingStatus != "settled" {
					t.Fatalf("response = %#v, want account acct-test charged %d", response, wantDebit)
				}
			}
			if tc.wantReserve == 1 {
				reserve := reservations[0].([]interface{})
				if reserve[0] != "acct-test" || reserve[1] != "actor@example.com" || reserve[2] != "business-pro" || reserve[3] != "web-console" || reserve[5] != browserEvidenceOperationID(fixture.request.Metadata.GatewayRootOperationID) {
					t.Fatalf("reservation = %#v, want account/actor/tier/app/root binding", reserve)
				}
			}
		})
	}
}

func TestExecuteInferenceStreamReservationLifecycle(t *testing.T) {
	cases := []struct {
		name                     string
		usage                    *OpenRouterUsage
		providerErr, reserveErr  error
		settlementErr, retainErr error
		wantErr                  error
		wantErrText              string
		wantReserve, wantSettle  int
		wantProvider             int
		wantRelease, wantRetain  int
		wantRetentionFailure     bool
		wantCost                 int64
	}{
		{name: "completed stream settles usage", usage: &OpenRouterUsage{PromptTokens: 10, CompletionTokens: 3, TotalTokens: 13}, wantReserve: 1, wantProvider: 1, wantSettle: 1, wantCost: 3_300},
		{name: "insufficient credits stop before dispatch", reserveErr: ErrInsufficientCredits, wantErr: ErrInsufficientCredits, wantReserve: 1},
		{name: "definitive rejection releases unused hold", providerErr: ErrProviderRequestRejected, wantErr: ErrProviderRequestRejected, wantErrText: "provider definitively rejected", wantReserve: 1, wantProvider: 1, wantRelease: 1},
		{name: "ambiguous no usage retains hold", providerErr: errors.New("connection reset"), wantErr: ErrInferenceOutcomeUncertain, wantErrText: "streaming failed", wantReserve: 1, wantProvider: 1, wantRetain: 1},
		{name: "partial reported usage settles before surfacing stream error", usage: &OpenRouterUsage{PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120, CostMicros: 1234, UsageReported: true}, providerErr: errors.New("stream interrupted"), wantErrText: "stream interrupted", wantReserve: 1, wantProvider: 1, wantSettle: 1, wantCost: 27_000},
		{name: "settlement and retention failures stay unresolved", usage: &OpenRouterUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12, UsageReported: true}, providerErr: context.Canceled, settlementErr: errors.New("settlement unavailable"), retainErr: errors.New("retention unavailable"), wantErr: ErrInferenceOutcomeUncertain, wantReserve: 1, wantProvider: 1, wantSettle: 1, wantRetain: 1, wantRetentionFailure: true, wantCost: 2_700},
		{name: "completed stream settlement failure retains without fallback", usage: &OpenRouterUsage{PromptTokens: 10, CompletionTokens: 2, TotalTokens: 12, UsageReported: true}, settlementErr: errors.New("settlement unavailable"), wantErr: ErrInferenceOutcomeUncertain, wantReserve: 1, wantProvider: 1, wantSettle: 1, wantRetain: 1, wantCost: 2_700},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newOwnedInferenceFixture(t)
			fixture.streamUsage, fixture.streamError = tc.usage, tc.providerErr
			fixture.streamChunk = "partial output"
			fixture.usage.ReserveBusinessAccountWithIDFn = func(_ context.Context, _, _, _, _ string, _ int64, _ string) (string, bool, error) {
				if tc.reserveErr != nil {
					return "", false, tc.reserveErr
				}
				return "account-test-reservation-id", true, nil
			}
			fixture.usage.FinalizeBusinessAccountFn = func(context.Context, string, string, string, int64) error { return tc.settlementErr }
			fixture.usage.RetainBusinessAccountFn = func(context.Context, string, string, string) error { return tc.retainErr }
			writer := NewMockFlusherResponseWriter()
			err := fixture.service.ExecuteInferenceStreamForCaller(context.Background(), "actor@example.com", "web-console", fixture.request, writer)
			if tc.wantErr != nil && !errors.Is(err, tc.wantErr) {
				t.Fatalf("ExecuteInferenceStreamForCaller error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr == nil && tc.wantErrText == "" && err != nil {
				t.Fatalf("ExecuteInferenceStreamForCaller: %v", err)
			}
			if tc.wantErrText != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErrText)) {
				t.Fatalf("stream error = %v, want text %q", err, tc.wantErrText)
			}
			if errors.Is(err, ErrInferenceReservationRetentionFailed) != tc.wantRetentionFailure {
				t.Fatalf("retention failure classification = %t, want %t: %v", errors.Is(err, ErrInferenceReservationRetentionFailed), tc.wantRetentionFailure, err)
			}
			reservations := fixture.usage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]
			settlements := fixture.usage.Calls["FinalizeBusinessAccountReservationWithCost"]
			if len(reservations) != tc.wantReserve || len(settlements) != tc.wantSettle || fixture.providerCalls != tc.wantProvider {
				t.Fatalf("reserve/provider/settle calls = %d/%d/%d, want %d/%d/%d", len(reservations), fixture.providerCalls, len(settlements), tc.wantReserve, tc.wantProvider, tc.wantSettle)
			}
			if len(fixture.usage.Calls["ReleaseBusinessAccountReservation"]) != tc.wantRelease || len(fixture.usage.Calls["RetainUncertainBusinessAccountReservation"]) != tc.wantRetain {
				t.Fatalf("release/retain calls = %d/%d, want %d/%d", len(fixture.usage.Calls["ReleaseBusinessAccountReservation"]), len(fixture.usage.Calls["RetainUncertainBusinessAccountReservation"]), tc.wantRelease, tc.wantRetain)
			}
			if len(fixture.usage.Calls["RecordUsage"]) != 0 {
				t.Fatalf("account-scoped streaming must not write personal usage: %#v", fixture.usage.Calls["RecordUsage"])
			}
			if tc.wantSettle == 1 {
				settlement := settlements[0].([]interface{})
				if settlement[0] != "acct-test" || settlement[1] != "actor@example.com" || settlement[3] != tc.wantCost || settlement[4] != "web-console" || settlement[5] != "openai/gpt-4o-mini" || settlement[7] != tc.usage.PromptTokens || settlement[8] != tc.usage.CompletionTokens || settlement[9] != "openrouter" {
					t.Fatalf("stream settlement = %#v, want exact owner/app and measured usage", settlement)
				}
			}
			if tc.name == "completed stream settles usage" && writer.Header().Get("Content-Type") != "text/event-stream" {
				t.Fatalf("content type = %q, want event stream", writer.Header().Get("Content-Type"))
			}
			if tc.name == "partial reported usage settles before surfacing stream error" && !strings.Contains(writer.Body.String(), "partial output") {
				t.Fatalf("partial output missing before stream error: %s", writer.Body.String())
			}
		})
	}
}

func TestExecuteInferenceStream_CodeRoleForwardsToolsAndSettlesAccountUsage(t *testing.T) {
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatalf("EmbeddedCreditFeatureRegistry: %v", err)
	}
	mockUsage := NewMockUsageService()
	toolSpec := json.RawMessage(`{"type":"function","function":{"name":"read_file","parameters":{"type":"object","properties":{"path":{"type":"string"}}}}}`)
	provider := &MockOpenRouterClient{
		ChatStreamEventsFn: func(_ context.Context, request OpenRouterChatRequest, emit func(OpenRouterStreamEvent)) (*OpenRouterUsage, error) {
			if request.Model != "openai/gpt-4o-mini" || len(request.Tools) != 1 || string(request.Tools[0]) != string(toolSpec) {
				t.Fatalf("provider request = %#v, want role-resolved model and tool schema", request)
			}
			if len(request.Messages) != 1 || request.Messages[0].Role != "user" || request.Messages[0].Content != "inspect src/main.go" {
				t.Fatalf("provider messages = %#v", request.Messages)
			}
			emit(OpenRouterStreamEvent{ToolCalls: []OpenRouterToolCallDelta{{Index: 0, ID: "call_1", Type: "function", Function: OpenRouterToolFunctionDelta{Name: "read_file", Arguments: `{"path":"src/main.go"}`}}}})
			return &OpenRouterUsage{PromptTokens: 25, CompletionTokens: 8, TotalTokens: 33, UsageReported: true}, nil
		},
	}
	svc := &MeteredInferenceService{
		usageService: mockUsage, accountService: &MockAccountService{}, openRouterClient: provider,
		modelPricing: defaultModelPricing(), rolePolicies: DefaultRolePolicies(), creditFeatureOwners: owners, log: func(string, map[string]interface{}) {},
	}
	writer := NewMockFlusherResponseWriter()
	err = svc.ExecuteInferenceStreamForCaller(context.Background(), "actor@example.com", "web-console", InferenceRequest{
		Role: "author.generator", BusinessAccountID: "acct-fixture", Messages: []AIMessage{{Role: "user", Content: "inspect src/main.go"}},
		Tools: []json.RawMessage{toolSpec}, ToolChoice: json.RawMessage(`"auto"`), Metadata: AIMetadata{GatewayRootOperationID: strings.Repeat("a", 32)},
	}, writer)
	if err != nil {
		t.Fatalf("ExecuteInferenceStream() error: %v", err)
	}
	if !strings.Contains(writer.Body.String(), `"tool_calls":[{"index":0,"id":"call_1"`) {
		t.Fatalf("SSE did not preserve tool-call delta: %s", writer.Body.String())
	}
	reserve := mockUsage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]
	if len(reserve) != 1 || reserve[0].([]interface{})[0] != "acct-fixture" || reserve[0].([]interface{})[1] != "actor@example.com" || reserve[0].([]interface{})[3] != "web-console" {
		t.Fatalf("feature-scoped reservation attribution = %#v", reserve)
	}
	if got := len(mockUsage.Calls["FinalizeBusinessAccountReservationWithCost"]); got != 1 {
		t.Fatalf("account settlements = %d, want 1 after measured tool-call stream", got)
	}
}

func TestExecuteInference_CodeRoleForwardsToolHistoryAndReturnsToolCall(t *testing.T) {
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatalf("EmbeddedCreditFeatureRegistry: %v", err)
	}
	mockUsage := NewMockUsageService()
	toolSpec := json.RawMessage(`{"type":"function","function":{"name":"read_file","parameters":{"type":"object"}}}`)
	provider := &MockOpenRouterClient{
		ChatFn: func(_ context.Context, request OpenRouterChatRequest) (*OpenRouterChatResponse, error) {
			if len(request.Messages) != 2 || request.Messages[1].Role != "tool" || request.Messages[1].ToolCallID != "call_1" || request.Messages[1].Name != "read_file" {
				t.Fatalf("tool conversation = %#v", request.Messages)
			}
			if len(request.Tools) != 1 || string(request.Tools[0]) != string(toolSpec) {
				t.Fatalf("tools = %s", request.Tools)
			}
			return &OpenRouterChatResponse{
				ID: "chatcmpl-fixture", Model: request.Model,
				ToolCalls: []OpenRouterToolCall{{ID: "call_2", Type: "function", Function: OpenRouterToolFunction{Name: "read_file", Arguments: `{"path":"go.mod"}`}}},
				Usage:     OpenRouterUsage{PromptTokens: 32, CompletionTokens: 6, TotalTokens: 38, UsageReported: true, CostReported: true},
			}, nil
		},
	}
	svc := &MeteredInferenceService{
		usageService: mockUsage, accountService: &MockAccountService{}, openRouterClient: provider,
		modelPricing: defaultModelPricing(), rolePolicies: DefaultRolePolicies(), creditFeatureOwners: owners, log: func(string, map[string]interface{}) {},
	}
	response, err := svc.ExecuteInferenceForCaller(context.Background(), "actor@example.com", "web-console", InferenceRequest{
		Role: "author.generator", BusinessAccountID: "acct-fixture", Metadata: AIMetadata{GatewayRootOperationID: strings.Repeat("b", 32)},
		Messages: []AIMessage{{Role: "assistant", ToolCalls: []OpenRouterToolCall{{ID: "call_1", Type: "function", Function: OpenRouterToolFunction{Name: "read_file", Arguments: `{"path":"src/main.go"}`}}}}, {Role: "tool", Content: "package main", Name: "read_file", ToolCallID: "call_1"}},
		Tools:    []json.RawMessage{toolSpec}, ToolChoice: json.RawMessage(`"auto"`),
	})
	if err != nil {
		t.Fatalf("ExecuteInference() error: %v", err)
	}
	if len(response.ToolCalls) != 1 || response.ToolCalls[0].ID != "call_2" {
		t.Fatalf("response tool calls = %#v", response.ToolCalls)
	}
	reservations := mockUsage.Calls["ReserveBusinessAccountInferenceCreditsWithID"]
	if len(reservations) != 1 || reservations[0].([]interface{})[3] != "web-console" {
		t.Fatalf("feature-scoped reservation = %#v, want app web-console", reservations)
	}
	if len(mockUsage.Calls["FinalizeBusinessAccountReservationWithCost"]) != 1 {
		t.Fatalf("account settlements = %d, want 1", len(mockUsage.Calls["FinalizeBusinessAccountReservationWithCost"]))
	}
	settlement := mockUsage.Calls["FinalizeBusinessAccountReservationWithCost"][0].([]interface{})
	if settlement[4] != "web-console" {
		t.Fatalf("settlement app = %#v, want generated owner web-console", settlement[4])
	}
}

func TestExecuteInferenceForCallerRejectsOwnerMismatchesBeforeEffects(t *testing.T) {
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatalf("EmbeddedCreditFeatureRegistry: %v", err)
	}
	service := NewMeteredInferenceService(MeteredInferenceServiceOptions{CreditFeatureOwners: owners})
	cases := []struct {
		name, caller, role string
	}{
		{name: "wrong scenario", caller: "browser-automation-studio", role: "author.generator"},
		{name: "wrong role for caller", caller: "web-console", role: "write.default"},
		{name: "unowned role", caller: "web-console", role: "code.default"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.ExecuteInferenceForCaller(context.Background(), "actor@example.test", tc.caller, InferenceRequest{
				Role: tc.role, BusinessAccountID: "acct", Messages: []AIMessage{{Role: "user", Content: "safe synthetic request"}},
				Metadata: AIMetadata{GatewayRootOperationID: strings.Repeat("c", 32), AppBundleKey: "caller-controlled"},
			})
			if !errors.Is(err, ErrBillingScopeUnavailable) {
				t.Fatalf("ExecuteInferenceForCaller error = %v, want closed owner mismatch", err)
			}
		})
	}
}

func TestExecuteInferenceForCallerRefusesRepeatedOperationBeforeProvider(t *testing.T) {
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatalf("EmbeddedCreditFeatureRegistry: %v", err)
	}
	usage := NewMockUsageService()
	created := false
	var reservedAmount int64
	usage.ReserveBusinessAccountWithIDFn = func(_ context.Context, accountID, actor, tier, limitKey string, amount int64, operationID string) (string, bool, error) {
		if created {
			if amount != reservedAmount {
				return "", false, commerce.ErrReservationAmountMismatch
			}
			return "account-test-reservation-id", false, nil
		}
		created = true
		reservedAmount = amount
		return "account-test-reservation-id", true, nil
	}
	providerCalls := 0
	provider := &MockOpenRouterClient{ChatFn: func(_ context.Context, request OpenRouterChatRequest) (*OpenRouterChatResponse, error) {
		providerCalls++
		return &OpenRouterChatResponse{ID: "synthetic", Model: request.Model, Content: "ok", Usage: OpenRouterUsage{PromptTokens: 2, CompletionTokens: 1, UsageReported: true, CostReported: true}}, nil
	}}
	service := NewMeteredInferenceService(MeteredInferenceServiceOptions{UsageService: usage, AccountService: &MockAccountService{}, OpenRouterClient: provider, CreditFeatureOwners: owners})
	req := InferenceRequest{Role: "author.generator", BusinessAccountID: "acct", Messages: []AIMessage{{Role: "user", Content: "synthetic"}}, Metadata: AIMetadata{GatewayRootOperationID: strings.Repeat("d", 32)}}
	if _, err := service.ExecuteInferenceForCaller(context.Background(), "actor@example.test", "web-console", req); err != nil {
		t.Fatalf("first operation: %v", err)
	}
	if result, err := service.ExecuteInferenceForCaller(context.Background(), "actor@example.test", "web-console", req); result != nil || !errors.Is(err, ErrInferenceOperationReplay) {
		t.Fatalf("replay result = %+v, error = %v", result, err)
	}
	req.Messages[0].Content = strings.Repeat("different input ", 100)
	if result, err := service.ExecuteInferenceForCaller(context.Background(), "actor@example.test", "web-console", req); result != nil || !errors.Is(err, ErrInferenceOperationReplay) {
		t.Fatalf("changed-input replay result = %+v, error = %v", result, err)
	}
	if finalizations := len(usage.Calls["FinalizeBusinessAccountReservationWithCost"]); providerCalls != 1 || finalizations != 1 {
		t.Fatalf("provider calls = %d, settlements = %d, want exactly one of each", providerCalls, finalizations)
	}
}

func TestCommandGenerationSendsBoundedSupplierRequest(t *testing.T) {
	owners, err := monetization.EmbeddedCreditFeatureRegistry()
	if err != nil {
		t.Fatalf("EmbeddedCreditFeatureRegistry: %v", err)
	}
	for _, test := range []struct {
		name             string
		requested, limit int
	}{
		{"caller limit", 192, 192},
		{"bounded default", 0, defaultCompletionTokens},
	} {
		t.Run(test.name, func(t *testing.T) {
			var calls atomic.Int32
			supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				var request struct {
					MaxTokens int                        `json:"max_tokens"`
					Provider  map[string]json.RawMessage `json:"provider"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					t.Errorf("decode supplier request: %v", err)
				}
				if r.Method != http.MethodPost || r.URL.Path != "/api/v1/chat/completions" || request.MaxTokens != test.limit ||
					string(request.Provider["allow_fallbacks"]) != "false" || string(request.Provider["require_parameters"]) != "true" || len(request.Provider) != 2 {
					t.Errorf("supplier request %s %s: %+v", r.Method, r.URL.Path, request)
				}
				_, _ = w.Write([]byte(`{"id":"loopback","model":"openai/gpt-4o-mini","choices":[{"message":{"content":"ok"}}],"usage":{"prompt_tokens":2,"completion_tokens":1,"cost":0.000003}}`))
			}))
			defer supplier.Close()
			usage := NewMockUsageService()
			service := NewMeteredInferenceService(MeteredInferenceServiceOptions{
				UsageService: usage, AccountService: &MockAccountService{}, CreditFeatureOwners: owners,
				OpenRouterClient: NewOpenRouterClient(OpenRouterClientOptions{APIKey: "test-only", BaseURL: supplier.URL, HTTPClient: supplier.Client()}),
			})
			rootOperationID := strings.Repeat("f", 32)
			response, err := service.ExecuteInferenceForCaller(t.Context(), "actor@example.test", "web-console", InferenceRequest{
				Role: "author.generator", BusinessAccountID: "acct-fixture", MaxTokens: test.requested,
				Messages: []AIMessage{{Role: "user", Content: "synthetic"}}, Metadata: AIMetadata{GatewayRootOperationID: rootOperationID},
			})
			if err != nil || response == nil || response.RootOperationID != rootOperationID || response.Content != "ok" || response.TotalTokens != 3 {
				t.Fatalf("response = %+v, error = %v", response, err)
			}
			if finalizations := len(usage.Calls["FinalizeBusinessAccountReservationWithCost"]); calls.Load() != 1 || finalizations != 1 {
				t.Fatalf("supplier calls = %d, settlements = %d, want exactly one of each", calls.Load(), finalizations)
			}
		})
	}
}

func TestCommandGenerationRetainsUnmeasuredSupplierResult(t *testing.T) {
	for _, test := range []struct{ name, usage string }{
		{"missing usage", "null"},
		{"missing completion tokens", `{"prompt_tokens":2,"cost":0.000003}`},
		{"missing cost", `{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}`},
		{"negative cost", `{"prompt_tokens":2,"completion_tokens":1,"cost":-0.000003}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newOwnedInferenceFixture(t)
			var calls atomic.Int32
			supplier := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls.Add(1)
				_, _ = w.Write([]byte(`{"id":"loopback","choices":[{"message":{"content":"unmeasured output"}}],"usage":` + test.usage + `}`))
			}))
			defer supplier.Close()
			fixture.service.openRouterClient = NewOpenRouterClient(OpenRouterClientOptions{
				APIKey: "test-only", BaseURL: supplier.URL, HTTPClient: supplier.Client(),
			})

			response, err := fixture.service.ExecuteInferenceForCaller(t.Context(), "actor@example.com", "web-console", fixture.request)
			if response != nil || !errors.Is(err, ErrInferenceOutcomeUncertain) {
				t.Fatalf("response = %+v, error = %v, want uncertain", response, err)
			}
			if calls.Load() != 1 || len(fixture.usage.Calls["RetainUncertainBusinessAccountReservation"]) != 1 ||
				len(fixture.usage.Calls["FinalizeBusinessAccountReservationWithCost"]) != 0 || len(fixture.usage.Calls["ReleaseBusinessAccountReservation"]) != 0 {
				t.Fatalf("supplier calls=%d, wallet calls=%v", calls.Load(), fixture.usage.Calls)
			}
		})
	}
}

type nonFlusherWriter struct{ header http.Header }

func (w *nonFlusherWriter) Header() http.Header          { return w.header }
func (*nonFlusherWriter) Write(data []byte) (int, error) { return len(data), nil }
func (*nonFlusherWriter) WriteHeader(int)                {}

// Deliberately does not implement http.Flusher.
func TestExecuteChatStream_NotFlusher_ReturnsError(t *testing.T) {
	fixture := newOwnedInferenceFixture(t)
	fixture.usage.ReserveBusinessAccountWithIDFn = func(context.Context, string, string, string, string, int64, string) (string, bool, error) {
		return "account-test-reservation-id", true, nil
	}
	err := fixture.service.ExecuteInferenceStreamForCaller(context.Background(), "actor@example.com", "web-console", fixture.request, &nonFlusherWriter{header: make(http.Header)})
	if !errors.Is(err, ErrStreamingNotSupported) || len(fixture.usage.Calls["ReleaseBusinessAccountReservation"]) != 1 || len(fixture.usage.Calls["ReleaseReservation"]) != 0 {
		t.Fatalf("non-flusher result=%v release=%#v personal=%#v", err, fixture.usage.Calls["ReleaseBusinessAccountReservation"], fixture.usage.Calls["ReleaseReservation"])
	}
}

// TestGetUserTier_ValidSubscription tests tier extraction from subscription.
func TestGetOpenRouterClient_Injected(t *testing.T) {
	injectedClient := &MockOpenRouterClient{}

	svc := &MeteredInferenceService{
		openRouterClient: injectedClient,
		log:              func(event string, fields map[string]interface{}) {},
	}

	client, err := svc.getOpenRouterClient(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client != injectedClient {
		t.Error("expected injected client to be returned")
	}
}

// TestGetOpenRouterClient_CreatesNew tests creating a new client from API key.
func TestGetOpenRouterClient_CreatesNew(t *testing.T) {
	mockAPIKey := &MockAPIKeyService{
		GetFn: func(ctx context.Context, provider string) (string, error) {
			return "test-api-key", nil
		},
	}

	svc := &MeteredInferenceService{
		apiKeyService:    mockAPIKey,
		openRouterClient: nil, // No injected client
		log:              func(event string, fields map[string]interface{}) {},
		clientFactory: func(string, func(string, map[string]interface{})) OpenRouterClient {
			return &MockOpenRouterClient{}
		},
	}

	client, err := svc.getOpenRouterClient(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if client == nil {
		t.Error("expected client to be created")
	}
}

// TestGetOpenRouterClient_NoKey tests error when no API key is configured.
func TestGetOpenRouterClient_NoKey(t *testing.T) {
	mockAPIKey := &MockAPIKeyService{
		GetFn: func(ctx context.Context, provider string) (string, error) {
			return "", nil // Empty key
		},
	}

	svc := &MeteredInferenceService{
		apiKeyService:    mockAPIKey,
		openRouterClient: nil,
		log:              func(event string, fields map[string]interface{}) {},
	}

	_, err := svc.getOpenRouterClient(context.Background())

	if !errors.Is(err, ErrNoAPIKeyConfigured) {
		t.Errorf("expected ErrNoAPIKeyConfigured, got: %v", err)
	}
}

func TestCreditAdmissionFailsClosedBeforeAnyBillingOrProviderSideEffect(t *testing.T) {
	for _, account := range []string{"", "acct-selected"} {
		for _, route := range []string{"chat", "chat-stream", "inference", "inference-stream"} {
			t.Run(route+"/"+account, func(t *testing.T) {
				// Nil dependencies intentionally panic if admission reaches any owner.
				svc := NewMeteredInferenceService(MeteredInferenceServiceOptions{})
				req := AIRequest{BusinessAccountID: account, Model: "openai/gpt-4o", Metadata: AIMetadata{AppBundleKey: "caller-controlled"}}
				inference := InferenceRequest{BusinessAccountID: account, Role: "code.default", Metadata: req.Metadata}
				w := httptest.NewRecorder()
				var err error
				switch route {
				case "chat":
					_, err = svc.ExecuteChat(context.Background(), "actor@example.test", req)
				case "chat-stream":
					err = svc.ExecuteChatStream(context.Background(), "actor@example.test", req, w)
				case "inference":
					_, err = svc.ExecuteInference(context.Background(), "actor@example.test", inference)
				case "inference-stream":
					err = svc.ExecuteInferenceStream(context.Background(), "actor@example.test", inference, w)
				}
				want := ErrBillingScopeUnavailable
				if account == "" {
					want = ErrBillingAccountRequired
				}
				if !errors.Is(err, want) {
					t.Fatalf("error=%v want=%v", err, want)
				}
				if w.Body.Len() != 0 || len(w.Header()) != 0 {
					t.Fatalf("stream setup before admission: %v %s", w.Header(), w.Body)
				}
			})
		}
	}
}
