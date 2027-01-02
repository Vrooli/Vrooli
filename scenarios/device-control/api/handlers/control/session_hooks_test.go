package control

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/require"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy"
	"github.com/vrooli/vrooli/scenarios/device-control/api/strategy/fakes"
	strategyregistry "github.com/vrooli/vrooli/scenarios/device-control/api/strategy/registry"
)

func TestSessionHookModuleFailsClosedWithoutActiveHook(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("session-hook-handler", strategy.StatusAvailable, strategy.CapInput)}
	service := internal.New(strategyregistry.New(fixture))
	router := mux.NewRouter()
	SessionHookModule(service).Mount(router)

	request := func(token, body string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/api/v1/agent-sessions/missing/batch-hooks", strings.NewReader(body))
		if token != "" {
			req.Header.Set(internal.AgentSessionBatchHookHeader, token)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}

	missingToken := request("", `{"step_id":"session-1","kind":"wait"}`)
	require.Equal(t, http.StatusForbidden, missingToken.Code)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(missingToken.Body.Bytes(), &decoded))
	require.Equal(t, "batch_hook_denied", decoded["code"])

	wrongToken := request("inactive-token", `{"step_id":"session-1","kind":"wait"}`)
	require.Equal(t, http.StatusForbidden, wrongToken.Code)

	malformed := request("inactive-token", `{`)
	require.Equal(t, http.StatusBadRequest, malformed.Code)
	require.Equal(t, "invalid_request", mustDecodeMap(t, malformed.Body.Bytes())["code"])
}

func mustDecodeMap(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(body, &decoded))
	return decoded
}

func TestFlowRunHandlerForwardsStepHookBeforeNodeStep(t *testing.T) {
	fixture := &sessionHandlerFixture{Strategy: fakes.New("flow-step-hook-handler", strategy.StatusAvailable, strategy.CapInput)}
	service := internal.New(strategyregistry.New(fixture))
	require.NotEmpty(t, service.Devices(t.Context()))
	router := mux.NewRouter()
	Module(service).Mount(router)
	lease, err := service.Acquire("session-phone", "owner", time.Minute)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = service.ReleaseContext(t.Context(), lease.ID) })

	var hookCalls int
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hookCalls++
		require.Equal(t, "hook-token-1234", r.Header.Get(internal.AgentSessionBatchHookHeader))
		var request internal.RemoteBatchStepRequest
		require.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		require.Equal(t, "session-1", request.StepID)
		require.Equal(t, "wait", request.Kind)
		_, _ = w.Write([]byte(`{"halt":false}`))
	}))
	defer hook.Close()
	body := map[string]any{
		"flow":      map[string]any{"steps": []any{map[string]any{"id": "session-1", "kind": "wait", "arguments": map[string]any{"settle_ms": 1}}}},
		"device_id": "session-phone", "actor": "owner", "lease_token": lease.LeaseToken,
		"step_hook": map[string]any{"url": hook.URL, "token": "hook-token-1234"},
	}
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	response := httptest.NewRecorder()
	router.ServeHTTP(response, scopedControlRequest(http.MethodPost, "/api/v1/flows/run", string(raw)))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result internal.RunResult
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	require.Equal(t, "passed", result.Disposition)
	require.Len(t, result.Chapters, 1)
	require.Equal(t, "passed", result.Chapters[0].Disposition)
	require.Equal(t, 1, hookCalls)
}
