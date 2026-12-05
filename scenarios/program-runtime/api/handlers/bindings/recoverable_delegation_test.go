package bindings

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	apidb "github.com/vrooli/api-core/database"
	dbtest "github.com/vrooli/api-core/databasetest"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"

	"program-runtime/internal/programs"
	"program-runtime/internal/sessions"
)

func delegationRequest(t *testing.T, bridge http.Handler, agent string, body map[string]any) (int, map[string]any) {
	t.Helper()
	data, err := json.Marshal(body)
	require.NoError(t, err)
	r := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(data))
	r.Header.Set(cliutil.HeaderAgentIdentityToken, agent)
	w := httptest.NewRecorder()
	provenance.Middleware(provenance.VerifierFunc(func(token string) (*cliutil.VerifyResult, error) {
		return &cliutil.VerifyResult{Valid: token != "", Claims: &cliutil.VerifiedClaims{RunID: token}}, nil
	}))(bridge).ServeHTTP(w, r)
	var reply map[string]any
	require.NoError(t, json.Unmarshal(w.Body.Bytes(), &reply), w.Body.String())
	return w.Code, reply
}

func TestRecoverableDelegationRecoversLostLaunchAndSettlesCancellationOnce(t *testing.T) {
	const caller = "verified-agent-run"
	const executionID = "test-owner-execution"
	const callerKey = "public-attempt-key"
	var starts, waits, results atomic.Int32
	var cancelled atomic.Bool
	var ownerKey atomic.Value
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get(cliutil.HeaderAgentIdentityToken); got != caller {
			t.Errorf("owner received unexpected caller %q", got)
		}
		if r.Method == http.MethodPost && r.URL.Path == "/api/v1/workflow-executions" {
			starts.Add(1)
			var request struct{ IdempotencyKey string }
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
				t.Errorf("decode owner start: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			ownerKey.Store(request.IdempotencyKey)
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Errorf("drop owner start response: %v", err)
				return
			}
			_ = conn.Close()
			return
		}
		status := "WORKFLOW_EXECUTION_STATUS_RUNNING"
		if cancelled.Load() {
			status = "WORKFLOW_EXECUTION_STATUS_CANCELLED"
		}
		execution := map[string]any{
			"id": executionID, "idempotencyKey": ownerKey.Load(), "owner": "fixture",
			"workflowKey": "fixture/prove", "definitionDigest": "fixture-revision", "status": status,
		}
		switch r.URL.Path {
		case "/api/v1/workflow-executions":
			if key := ownerKey.Load(); key != nil && r.URL.Query().Get("idempotency_key") == key {
				_ = json.NewEncoder(w).Encode(map[string]any{"executions": []any{execution}})
				return
			}
			_, _ = w.Write([]byte(`{}`))
		case "/api/v1/workflow-executions/" + executionID + "/wait":
			waits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"execution": execution})
		case "/api/v1/workflow-executions/" + executionID + "/result":
			results.Add(1)
			if status == "WORKFLOW_EXECUTION_STATUS_CANCELLED" {
				execution["terminalReason"] = map[string]any{"code": "cancelled", "message": "cancelled by the owner"}
				execution["chargeReceipt"] = map[string]any{"measured": true, "amountMicroUsd": "7"}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"execution": execution})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(owner.Close)
	delegator := programs.NewHTTPDelegator(owner.URL)
	db := dbtest.NewSQLite(t)
	require.NoError(t, apidb.EnsureSchemas(t.Context(), db, apidb.SchemaProviderFunc(sessions.Schema)))
	manager := sessions.NewManager(sessions.Options{Store: db})
	origin, err := manager.CreateWithBudgets(t.Context(), "first wrapper", "", nil, 0, 7)
	require.NoError(t, err)
	start := map[string]any{
		"session_id": origin.ID, "recoverable": true, "idempotency_key": callerKey,
		"owner": "fixture", "workflow_key": "fixture/prove", "definition_digest": "fixture-revision",
		"input": map[string]any{"checkpoint": "predecessor"},
	}
	status, reply := delegationRequest(t, AgentStartBridge(manager, delegator), caller, start)
	require.Equal(t, http.StatusBadGateway, status, reply)
	require.Equal(t, "ambiguous_response", reply["class"])
	require.NotContains(t, reply["error"], ownerKey.Load())
	require.True(t, strings.HasPrefix(ownerKey.Load().(string), sessions.DelegationLaunchKeyPrefix))
	originState, err := manager.Get(t.Context(), origin.ID)
	require.NoError(t, err)
	require.True(t, originState.DelegationUsageObserved)
	require.False(t, originState.DelegationSpendMeasured)
	_, err = manager.Delete(t.Context(), origin.ID, "wrapper cancelled")
	require.NoError(t, err)

	restarted := sessions.NewManager(sessions.Options{Store: db})
	replacement, err := restarted.CreateWithBudgets(t.Context(), "replacement wrapper", "", nil, 0, 7)
	require.NoError(t, err)
	start["session_id"] = replacement.ID
	bridge := AgentStartBridge(restarted, delegator)
	status, _ = delegationRequest(t, bridge, "different-agent-run", start)
	require.Equal(t, http.StatusForbidden, status)
	start["input"] = map[string]any{"checkpoint": "forged"}
	status, _ = delegationRequest(t, bridge, caller, start)
	require.Equal(t, http.StatusForbidden, status)
	start["input"] = map[string]any{"checkpoint": "predecessor"}
	status, reply = delegationRequest(t, bridge, caller, start)
	require.Equal(t, http.StatusOK, status, reply)
	require.Equal(t, executionID, reply["execution_id"])
	require.Equal(t, callerKey, reply["idempotency_key"])
	require.Equal(t, true, reply["recoverable"])

	collect := map[string]any{
		"session_id": replacement.ID, "execution_id": executionID, "idempotency_key": callerKey,
		"recoverable": true, "wait_seconds": 1,
	}
	collector := AgentCollectBridge(restarted, delegator)
	status, _ = delegationRequest(t, collector, "different-agent-run", collect)
	require.Equal(t, http.StatusForbidden, status)
	collect["execution_id"] = "unrelated-execution"
	status, _ = delegationRequest(t, collector, caller, collect)
	require.Equal(t, http.StatusForbidden, status)
	collect["execution_id"] = executionID
	collect["recoverable"] = false
	status, _ = delegationRequest(t, collector, caller, collect)
	require.Equal(t, http.StatusForbidden, status)
	collect["recoverable"] = true
	require.Zero(t, results.Load())
	status, reply = delegationRequest(t, collector, caller, collect)
	require.Equal(t, http.StatusOK, status, reply)
	require.Equal(t, "WORKFLOW_EXECUTION_STATUS_RUNNING", reply["status"])
	require.EqualValues(t, 1, waits.Load())
	cancelled.Store(true)
	var collections sync.WaitGroup
	for range 5 {
		collections.Go(func() {
			status, _ := delegationRequest(t, collector, caller, collect)
			if status != http.StatusOK {
				t.Errorf("collect terminal cancellation returned %d", status)
			}
		})
	}
	collections.Wait()
	status, reply = delegationRequest(t, collector, caller, collect)
	require.Equal(t, http.StatusOK, status, reply)
	require.Equal(t, "WORKFLOW_EXECUTION_STATUS_CANCELLED", reply["status"])
	require.Equal(t, "cancelled", reply["terminal_reason"].(map[string]any)["code"])
	meter, err := restarted.Get(t.Context(), replacement.ID)
	require.NoError(t, err)
	require.EqualValues(t, 7, meter.DelegationCostMicros)
	require.True(t, meter.DelegationSpendMeasured)
	status, reply = delegationRequest(t, bridge, caller, start)
	require.Equal(t, http.StatusOK, status, reply)
	require.Equal(t, "cancelled", reply["status"])
	require.EqualValues(t, 1, starts.Load())
	require.Equal(t, 1, restarted.CountDelegations(t.Context()))
	beforeWaits := waits.Load()
	status, _ = delegationRequest(t, collector, caller, collect)
	require.Equal(t, http.StatusOK, status)
	require.Equal(t, beforeWaits, waits.Load(), "a retained terminal result skips waiting")
}

func TestRecoverableDelegationKeepsDefiniteAdmissionRefusalSeparateFromAmbiguity(t *testing.T) {
	var starts atomic.Int32
	var ownerKey atomic.Value
	owner := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = w.Write([]byte(`{}`))
			return
		}
		var request struct{ IdempotencyKey string }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode owner start: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if starts.Add(1) == 1 {
			ownerKey.Store(request.IdempotencyKey)
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"code":"STATE_TRANSITION_INVALID","message":"owner admission is unavailable; inspect maintenance status"}`))
			return
		}
		if ownerKey.Load() != request.IdempotencyKey {
			t.Error("admission retry changed the durable owner key")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"execution": map[string]any{
			"id": "accepted-after-maintenance", "status": "succeeded", "idempotencyKey": request.IdempotencyKey,
			"owner": "fixture", "workflowKey": "fixture/prove", "chargeReceipt": map[string]any{"measured": true, "amountMicroUsd": "0"},
		}})
	}))
	t.Cleanup(owner.Close)
	manager := sessions.NewManager(sessions.Options{})
	premetered, err := manager.CreateWithBudgets(t.Context(), "at ceiling", "", nil, 0, 1)
	require.NoError(t, err)
	require.NoError(t, manager.SaveDelegation(t.Context(), &sessions.Delegation{SessionID: premetered.ID, ExecutionID: "earlier", CreatedAt: time.Now(), LastStatus: "running"}))
	_, err = manager.SettleDelegationUsage(t.Context(), premetered.ID, "earlier", "succeeded", 1, true, "previous execution")
	require.NoError(t, err)
	bridge := AgentStartBridge(manager, programs.NewHTTPDelegator(owner.URL))
	request := map[string]any{
		"session_id": premetered.ID, "recoverable": true, "owner": "fixture", "workflow_key": "fixture/prove",
		"idempotency_key": "at-ceiling",
	}
	status, reply := delegationRequest(t, bridge, "verified-run", request)
	require.Equal(t, http.StatusTooManyRequests, status, reply)
	require.Equal(t, "delegated_run_spend_exceeded", reply["class"])
	require.Equal(t, "none", reply["effect"])
	require.Zero(t, starts.Load())
	second, err := manager.Create(t.Context(), "before maintenance", "", nil)
	require.NoError(t, err)
	request["session_id"] = second.ID
	request["idempotency_key"] = "maintenance-attempt"
	status, reply = delegationRequest(t, bridge, "verified-run", request)
	require.Equal(t, http.StatusConflict, status, reply)
	require.Equal(t, "refused", reply["status"])
	require.Equal(t, "none", reply["effect"])
	meter, err := manager.Get(t.Context(), second.ID)
	require.NoError(t, err)
	require.False(t, meter.DelegationUsageObserved)
	status, reply = delegationRequest(t, bridge, "verified-run", request)
	require.Equal(t, http.StatusOK, status, reply)
	require.Equal(t, "accepted-after-maintenance", reply["execution_id"])
	meter, err = manager.Get(t.Context(), second.ID)
	require.NoError(t, err)
	require.True(t, meter.DelegationUsageObserved)
	require.True(t, meter.DelegationSpendMeasured, "protobuf receipt with a string zero is explicitly measured")
	require.Zero(t, meter.DelegationCostMicros)
	child, err := manager.GetDelegation(t.Context(), second.ID, "accepted-after-maintenance")
	require.NoError(t, err)
	require.True(t, child.UsageSettled)
}
