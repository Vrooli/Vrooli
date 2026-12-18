package control

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAICallerAuthorizationKeepsGatewayIdentitySeparateFromScenarioAuth(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agents/start", strings.NewReader(`{}`))
	request.Header.Set("Authorization", "Bearer device-control-service-token")
	request.Header.Set("X-Vrooli-AI-Caller-Authorization", "Bearer gateway-human-token")
	if got := aiCallerAuthorization(request); got != "Bearer gateway-human-token" {
		t.Fatalf("AI caller credential = %q, want the distinct Gateway human credential", got)
	}
	request.Header.Del("X-Vrooli-AI-Caller-Authorization")
	if got := aiCallerAuthorization(request); got != "Bearer device-control-service-token" {
		t.Fatalf("AI caller fallback = %q, want Authorization for direct API callers", got)
	}
}

func TestAgentStartRejectsRunBoundsAboveServiceCeiling(t *testing.T) {
	h := &handler{}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agents/start", strings.NewReader(`{"goal":"Show timer","max_iterations":9}`))
	response := httptest.NewRecorder()
	h.startAgent(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "invalid_agent_bounds") {
		t.Fatalf("over-limit agent bounds response=%d %s", response.Code, response.Body.String())
	}
}

func TestAgentStartRejectsNonProductionSemanticCaptureBeforeServiceCall(t *testing.T) {
	h := &handler{}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agents/start", strings.NewReader(`{"goal":"Show timer","expect_selected":"Timer","semantic_calibration":{"suite_version":"0.5.0","task_id":"emu-clock-choice","target":"api36-emulator","representation":"screen_and_goal_per_option_known_state","screen_context":"Clock"}}`))
	response := httptest.NewRecorder()
	h.startAgent(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "semantic calibration") {
		t.Fatalf("invalid capture representation response=%d %s", response.Code, response.Body.String())
	}
}

func TestAgentStartRequiresTypedSelectedControlForSemanticCapture(t *testing.T) {
	h := &handler{}
	request := httptest.NewRequest(http.MethodPost, "/api/v1/agents/start", strings.NewReader(`{"goal":"Show timer","semantic_calibration":{"suite_version":"0.5.0","task_id":"emu-clock-choice","target":"api36-emulator","representation":"goal_only_per_option_known_state"}}`))
	response := httptest.NewRecorder()
	h.startAgent(response, request)
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "selected control") {
		t.Fatalf("missing terminal assertion response=%d %s", response.Code, response.Body.String())
	}
}
