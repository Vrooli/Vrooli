package programs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/cli-core/cliutil"
)

// DelegationCharge extracts only an explicitly per-run monetary charge. The
// charge receipt is authoritative; an explicit unmeasured receipt remains
// measured=false and is never converted into a misleading zero-cost
// observation. Legacy flat fields remain accepted for compatibility with older
// agent-manager deployments, but are not inferred from aggregate measures.
func DelegationCharge(result map[string]any) (costMicros int64, measured bool, note string) {
	if receipt, ok := findObject(result, "charge_receipt", "chargeReceipt"); ok {
		note, _ := receipt["note"].(string)
		if measured, _ := findBool(receipt, "measured"); !measured {
			if strings.TrimSpace(note) == "" {
				note = "agent-manager explicitly marked delegation charge as unmeasured"
			}
			return 0, false, note
		}
		value, ok := findNumberShallow(receipt, "amount_micro_usd", "amountMicroUsd")
		if !ok {
			return 0, false, "agent-manager charge receipt was marked measured but omitted amount_micro_usd"
		}
		if strings.TrimSpace(note) == "" {
			note = "agent-manager returned an explicit per-run metered charge"
		}
		return value, true, note
	}
	if value, ok := findNumber(result, "total_charge_micro_usd", "totalChargeMicroUsd", "charge_micro_usd", "chargeMicroUsd"); ok {
		return value, true, "agent-manager returned an explicit per-run charge"
	}
	if value, ok := findNumber(result, "cost_micros", "costMicros"); ok {
		return value, true, "agent-manager returned an explicit per-run cost"
	}
	return 0, false, "agent-manager delegation result contained no per-run charge field"
}

func findObject(value map[string]any, keys ...string) (map[string]any, bool) {
	for _, key := range keys {
		if object, ok := value[key].(map[string]any); ok {
			return object, true
		}
	}
	return nil, false
}

func findBool(value map[string]any, keys ...string) (bool, bool) {
	for _, key := range keys {
		if candidate, ok := value[key]; ok {
			boolean, ok := candidate.(bool)
			return boolean, ok
		}
	}
	return false, false
}

func findNumberShallow(value map[string]any, keys ...string) (int64, bool) {
	for _, key := range keys {
		if candidate, ok := value[key]; ok {
			return nonnegativeMicros(candidate)
		}
	}
	return 0, false
}

func findNumber(value any, keys ...string) (int64, bool) {
	if object, ok := value.(map[string]any); ok {
		for _, key := range keys {
			if candidate, exists := object[key]; exists {
				return nonnegativeMicros(candidate)
			}
		}
		for _, child := range object {
			if number, ok := findNumber(child, keys...); ok {
				return number, true
			}
		}
	}
	if list, ok := value.([]any); ok {
		for _, child := range list {
			if number, ok := findNumber(child, keys...); ok {
				return number, true
			}
		}
	}
	return 0, false
}

func nonnegativeMicros(value any) (int64, bool) {
	var n int64
	switch v := value.(type) {
	case int:
		n = int64(v)
	case int32:
		n = int64(v)
	case int64:
		n = v
	case uint:
		if uint64(v) > math.MaxInt64 {
			return 0, false
		}
		n = int64(v)
	case uint32:
		n = int64(v)
	case uint64:
		if v > math.MaxInt64 {
			return 0, false
		}
		n = int64(v)
	case float32:
		f := float64(v)
		if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Trunc(f) != f || f >= float64(math.MaxInt64) {
			return 0, false
		}
		n = int64(f)
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || math.Trunc(v) != v || v >= float64(math.MaxInt64) {
			return 0, false
		}
		n = int64(v)
	case json.Number:
		parsed, err := v.Int64()
		if err != nil {
			f, floatErr := v.Float64()
			if floatErr != nil || math.IsNaN(f) || math.IsInf(f, 0) || f < 0 || math.Trunc(f) != f || f >= float64(math.MaxInt64) {
				return 0, false
			}
			parsed = int64(f)
		}
		n = parsed
	case string:
		// Protobuf JSON renders int64 fields (including charge receipts) as strings.
		parsed, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return 0, false
		}
		n = parsed
	default:
		return 0, false
	}
	return n, n >= 0
}

// HTTPDelegator is the only program-runtime client for delegated agent work.
// It uses agent-manager's typed Connect JSON routes, waits for terminal state,
// and returns the explicit result projection as bounded handle data.
type HTTPDelegator struct {
	baseURL string
	client  *http.Client
}

const delegationHTTPTimeout = 6 * time.Minute

type delegationHTTPError struct {
	status int
	detail string
}

func (e *delegationHTTPError) Error() string {
	return fmt.Sprintf("remote status %d: %s", e.status, e.detail)
}

// DelegationAdmissionError preserves the owner's definite refusal of a Start.
// Agent Manager returns an accepted execution once admission is durable, even
// if advancing its first node fails. An ambiguous transport error has no receipt.
type DelegationAdmissionError struct {
	StatusCode int
	Detail     string
}

func (e *DelegationAdmissionError) Error() string { return e.Detail }

func startDelegationError(err error) error {
	var remote *delegationHTTPError
	if errors.As(err, &remote) {
		var refusal struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		switch remote.status {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusConflict, http.StatusTooManyRequests, http.StatusServiceUnavailable:
			// Require the owner's error shape for admission errors. A generic
			// proxy 503, for instance, may have dropped an accepted response.
			if json.Unmarshal([]byte(remote.detail), &refusal) == nil && refusal.Code != "" && refusal.Message != "" &&
				(remote.status != http.StatusServiceUnavailable || strings.HasPrefix(refusal.Code, "CAPACITY_")) {
				return &DelegationAdmissionError{StatusCode: remote.status, Detail: "Agent Manager refused delegation admission: " + refusal.Message}
			}
		}
	}
	return fmt.Errorf("start delegated run: %w", err)
}

func NewHTTPDelegator(baseURL string) *HTTPDelegator {
	d := NewDiscoveryDelegator(nil)
	d.baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	return d
}

func NewDiscoveryDelegator(client *http.Client) *HTTPDelegator {
	if client == nil {
		client = &http.Client{}
	}
	bounded := *client
	if bounded.Timeout == 0 {
		bounded.Timeout = delegationHTTPTimeout
	}
	// Never forward verified caller authority to a redirect target.
	bounded.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &HTTPDelegator{client: &bounded}
}

func (d *HTTPDelegator) ownerURL(ctx context.Context) (string, error) {
	if d.baseURL != "" {
		return d.baseURL, nil
	}
	base, err := discovery.ResolveScenarioURLDefault(ctx, "agent-manager")
	if err != nil {
		return "", fmt.Errorf("resolve agent-manager: %w", err)
	}
	return strings.TrimRight(base, "/"), nil
}

func (d *HTTPDelegator) Delegate(ctx context.Context, request DelegationRequest) (map[string]any, error) {
	started, err := d.Start(ctx, request)
	if err != nil {
		return nil, err
	}
	executionID, _ := started["execution_id"].(string)
	result, err := d.Collect(ctx, request.SessionID, executionID, 30)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"owner", "workflow_key", "idempotency_key"} {
		if value, ok := started[key]; ok {
			result[key] = value
		}
	}
	return result, nil
}

// Start launches a workflow and returns before it reaches a terminal state.
func (d *HTTPDelegator) Start(ctx context.Context, request DelegationRequest) (map[string]any, error) {
	if strings.TrimSpace(request.SessionID) == "" {
		return nil, fmt.Errorf("delegation session_id is required")
	}
	if strings.TrimSpace(request.Owner) == "" || strings.TrimSpace(request.WorkflowKey) == "" {
		return nil, fmt.Errorf("delegation owner and workflow_key are required")
	}
	base, err := d.ownerURL(ctx)
	if err != nil {
		return nil, err
	}

	payload := map[string]any{
		"owner":       request.Owner,
		"workflowKey": request.WorkflowKey,
		"input":       request.Input,
	}
	if payload["input"] == nil {
		payload["input"] = map[string]any{}
	}
	if strings.TrimSpace(request.DefinitionDigest) != "" {
		payload["definitionDigest"] = request.DefinitionDigest
	}
	idempotencyKey := strings.TrimSpace(request.IdempotencyKey)
	if idempotencyKey == "" {
		idempotencyKey = fmt.Sprintf("program-runtime-%s-%d", request.SessionID, time.Now().UnixNano())
	}
	payload["idempotencyKey"] = idempotencyKey
	start, err := d.post(ctx, base+"/api/v1/workflow-executions", payload)
	if err != nil {
		if request.Recoverable {
			return nil, startDelegationError(err)
		}
		return nil, fmt.Errorf("start delegated run: %w", err)
	}
	execution, ok := start["execution"].(map[string]any)
	if !ok {
		return nil, fmt.Errorf("start delegated run: response did not contain execution")
	}
	if request.Recoverable && !matchesDelegationExecution(execution, request) {
		return nil, fmt.Errorf("start delegated run: execution identity did not match the reserved request")
	}
	executionID, _ := execution["id"].(string)
	if strings.TrimSpace(executionID) == "" {
		return nil, fmt.Errorf("start delegated run: response did not contain execution id")
	}
	return map[string]any{
		"execution_id":    executionID,
		"status":          valueOr(execution, "status", ""),
		"charge_receipt":  valueOr(execution, "charge_receipt", valueOr(execution, "chargeReceipt", nil)),
		"owner":           request.Owner,
		"workflow_key":    request.WorkflowKey,
		"idempotency_key": idempotencyKey,
	}, nil
}

// LookupDelegation reads the retained execution metadata by its exact owner
// idempotency key. It never drives the workflow or requests result payloads.
func (d *HTTPDelegator) LookupDelegation(ctx context.Context, request DelegationRequest) (map[string]any, error) {
	base, err := d.ownerURL(ctx)
	if err != nil {
		return nil, err
	}
	query := url.Values{"idempotency_key": {request.IdempotencyKey}}
	result, err := d.get(ctx, base+"/api/v1/workflow-executions?"+query.Encode())
	if err != nil {
		return nil, fmt.Errorf("look up delegated execution: %w", err)
	}
	raw, present := result["executions"]
	if !present {
		// Proto JSON omits an empty repeated field.
		return nil, nil
	}
	rows, ok := raw.([]any)
	if !ok || len(rows) > 1 {
		return nil, fmt.Errorf("look up delegated execution: invalid owner response")
	}
	if len(rows) == 0 {
		return nil, nil
	}
	execution, ok := rows[0].(map[string]any)
	if !ok || !matchesDelegationExecution(execution, request) {
		return nil, fmt.Errorf("look up delegated execution: execution identity did not match the requested key")
	}
	id, _ := execution["id"].(string)
	if strings.TrimSpace(id) == "" {
		return nil, fmt.Errorf("look up delegated execution: owner omitted the execution id")
	}
	return map[string]any{
		"execution_id":   id,
		"status":         valueOr(execution, "status", ""),
		"charge_receipt": valueOr(execution, "charge_receipt", valueOr(execution, "chargeReceipt", nil)),
	}, nil
}

func matchesDelegationExecution(execution map[string]any, request DelegationRequest) bool {
	return valueOr(execution, "idempotencyKey", execution["idempotency_key"]) == request.IdempotencyKey &&
		(request.Owner == "" || execution["owner"] == request.Owner) &&
		(request.WorkflowKey == "" || valueOr(execution, "workflowKey", execution["workflow_key"]) == request.WorkflowKey) &&
		(request.DefinitionDigest == "" || valueOr(execution, "definitionDigest", execution["definition_digest"]) == request.DefinitionDigest)
}

// Collect optionally waits for a bounded number of seconds, then returns the
// current explicit result projection. A zero wait performs a status read.
func (d *HTTPDelegator) Collect(ctx context.Context, sessionID, executionID string, waitSeconds int) (map[string]any, error) {
	if strings.TrimSpace(sessionID) == "" || strings.TrimSpace(executionID) == "" {
		return nil, fmt.Errorf("delegation session_id and execution_id are required")
	}
	base, err := d.ownerURL(ctx)
	if err != nil {
		return nil, err
	}
	executionURL := base + "/api/v1/workflow-executions/" + url.PathEscape(executionID)
	if waitSeconds > 0 {
		if waitSeconds > 300 {
			waitSeconds = 300
		}
		_, err := d.post(ctx, executionURL+"/wait", map[string]any{"executionId": executionID, "timeoutSeconds": waitSeconds})
		if err != nil {
			return nil, fmt.Errorf("wait delegated run %s: %w", executionID, err)
		}
	}
	result, err := d.get(ctx, executionURL+"/result?explicitly_authorized=true")
	if err != nil {
		return nil, fmt.Errorf("collect delegated run %s evidence: %w", executionID, err)
	}
	resultExecution, _ := result["execution"].(map[string]any)
	if id, _ := resultExecution["id"].(string); id != executionID {
		return nil, fmt.Errorf("collect delegated run: owner did not return the requested execution id")
	}
	return map[string]any{
		"execution_id":    executionID,
		"status":          valueOr(resultExecution, "status", ""),
		"evidence":        resultExecution["output"],
		"observations":    resultExecution["observations"],
		"charge_receipt":  valueOr(resultExecution, "charge_receipt", valueOr(resultExecution, "chargeReceipt", nil)),
		"terminal_reason": valueOr(resultExecution, "terminal_reason", valueOr(resultExecution, "terminalReason", nil)),
	}, nil
}

func (d *HTTPDelegator) post(ctx context.Context, url string, payload map[string]any) (map[string]any, error) {
	return d.do(ctx, http.MethodPost, url, payload)
}

func (d *HTTPDelegator) get(ctx context.Context, url string) (map[string]any, error) {
	return d.do(ctx, http.MethodGet, url, nil)
}

func (d *HTTPDelegator) do(ctx context.Context, method, url string, payload map[string]any) (map[string]any, error) {
	var body io.Reader
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(encoded)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token := provenance.ForwardedIdentityToken(ctx); token != "" {
		req.Header.Set(cliutil.HeaderAgentIdentityToken, token)
	}
	if token := provenance.ForwardedOperationToken(ctx); token != "" {
		req.Header.Set(cliutil.HeaderAgentOperationToken, token)
	}
	resp, err := d.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &delegationHTTPError{status: resp.StatusCode, detail: strings.TrimSpace(string(data))}
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	return result, nil
}

func valueOr(values map[string]any, key string, fallback any) any {
	if value, ok := values[key]; ok && value != nil {
		return value
	}
	return fallback
}
