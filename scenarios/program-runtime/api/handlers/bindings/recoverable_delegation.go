package bindings

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/provenance"

	"program-runtime/internal/bindings"
	"program-runtime/internal/programs"
	"program-runtime/internal/sessions"
)

type delegationLookup interface {
	LookupDelegation(context.Context, programs.DelegationRequest) (map[string]any, error)
}

func reservedDelegationKey(key string) bool {
	return strings.HasPrefix(strings.TrimSpace(key), sessions.DelegationLaunchKeyPrefix)
}

func delegationAuthority(ctx context.Context) string {
	if provenance.ForwardedIdentityToken(ctx) == "" ||
		(provenance.OperationProofOffered(ctx) && provenance.ForwardedOperationToken(ctx) == "") {
		return ""
	}
	return provenance.FromContext(ctx).RunID
}

func startRecoverableDelegation(w http.ResponseWriter, r *http.Request, manager *sessions.Manager, owner programs.AsyncDelegator, request programs.DelegationRequest) {
	ctx := r.Context()
	authority := delegationAuthority(ctx)
	if authority == "" {
		writeBridgeError(w, http.StatusForbidden, "recoverable delegation requires verified agent authority")
		return
	}
	request.IdempotencyKey = strings.TrimSpace(request.IdempotencyKey)
	request.Owner = strings.TrimSpace(request.Owner)
	request.WorkflowKey = strings.TrimSpace(request.WorkflowKey)
	request.DefinitionDigest = strings.TrimSpace(request.DefinitionDigest)
	if request.IdempotencyKey == "" || len(request.IdempotencyKey) > 256 || request.Owner == "" || request.WorkflowKey == "" {
		writeBridgeError(w, http.StatusBadRequest, "recoverable delegation requires owner, workflow_key and a bounded idempotency_key")
		return
	}
	lookup, ok := owner.(delegationLookup)
	if !ok {
		writeBridgeError(w, http.StatusServiceUnavailable, "owner delegation recovery is not configured")
		return
	}
	if request.Input == nil {
		request.Input = map[string]any{}
	}
	// The wrapper session and submission identify an invocation. The digest
	// binds the exact owner request across invocations and process restarts.
	intent, err := json.Marshal([]any{request.Owner, request.WorkflowKey, request.DefinitionDigest, request.Input})
	if err != nil {
		writeBridgeError(w, http.StatusBadRequest, "invalid recoverable delegation input")
		return
	}
	intentHash := sha256.Sum256(intent)
	launch, err := manager.ReserveDelegationLaunch(ctx, request.SessionID, request.IdempotencyKey, authority, hex.EncodeToString(intentHash[:]))
	if err != nil {
		writeDelegationRecoveryError(w, err)
		return
	}
	child, err := manager.GetLaunchedDelegation(ctx, launch)
	if errors.Is(err, sessions.ErrDelegationNotFound) {
		child, err = recoverOwnerExecution(ctx, manager, owner, lookup, request, launch)
	}
	if err != nil {
		writeDelegationRecoveryError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"execution_id": child.ExecutionID, "status": child.LastStatus,
		"owner": child.Owner, "workflow_key": child.WorkflowKey,
		"idempotency_key": request.IdempotencyKey, "recoverable": true,
	})
}

func recoverOwnerExecution(ctx context.Context, manager *sessions.Manager, owner programs.AsyncDelegator, lookup delegationLookup, request programs.DelegationRequest, launch sessions.DelegationLaunch) (*sessions.Delegation, error) {
	private := request
	private.IdempotencyKey = launch.OwnerKey
	result, err := lookup.LookupDelegation(ctx, private)
	if err != nil {
		return nil, uncertainRecovery(manager, ctx, request.SessionID, launch, err)
	}
	if result == nil {
		// An execution started by the previous bridge may have used the caller
		// key directly. Keep it single and require separate owner investigation
		// because a legacy key alone cannot establish who launched it.
		legacy, err := lookup.LookupDelegation(ctx, request)
		if err != nil {
			return nil, uncertainRecovery(manager, ctx, request.SessionID, launch, err)
		}
		if legacy != nil {
			return nil, errLegacyDelegation
		}
		if err := manager.EnsureDelegationLaunchAvailable(ctx, launch, request.SessionID); err != nil {
			var exceeded *sessions.SpendExceededError
			if errors.As(err, &exceeded) {
				return nil, admissionCeilingError{exceeded}
			}
			return nil, err
		}
		result, err = owner.Start(ctx, private)
		if err != nil {
			var refused *programs.DelegationAdmissionError
			if errors.As(err, &refused) {
				return nil, &programs.DelegationAdmissionError{StatusCode: refused.StatusCode, Detail: redactOwnerKey(refused.Detail, launch)}
			}
			return nil, uncertainRecovery(manager, ctx, request.SessionID, launch, err)
		}
	}
	executionID, _ := result["execution_id"].(string)
	status, _ := result["status"].(string)
	if executionID == "" || status == "" {
		return nil, uncertainRecovery(manager, ctx, request.SessionID, launch, errors.New("owner omitted delegation identity or status"))
	}
	if err := manager.RecordLaunchedDelegation(ctx, launch, executionID, request.Owner, request.WorkflowKey, status); err != nil {
		return nil, uncertainRecovery(manager, ctx, request.SessionID, launch, err)
	}
	if sessions.IsTerminalDelegationStatus(status) {
		if err := settleRecoveredDelegation(ctx, manager, launch, request.SessionID, executionID, status, result); err != nil {
			return nil, err
		}
	}
	return manager.GetLaunchedDelegation(ctx, launch)
}

func collectRecoverableDelegation(w http.ResponseWriter, r *http.Request, manager *sessions.Manager, owner programs.AsyncDelegator, sessionID, executionID, key string, waitSeconds int) {
	ctx := r.Context()
	authority := delegationAuthority(ctx)
	if authority == "" {
		writeBridgeError(w, http.StatusForbidden, "recoverable delegation requires verified agent authority")
		return
	}
	if _, err := manager.Get(ctx, sessionID); err != nil {
		writeBridgeError(w, http.StatusNotFound, "delegation session is unavailable")
		return
	}
	launch, err := manager.GetDelegationLaunch(ctx, strings.TrimSpace(key), authority)
	if err != nil {
		writeDelegationRecoveryError(w, err)
		return
	}
	child, err := manager.GetLaunchedDelegation(ctx, launch)
	if err != nil {
		writeDelegationRecoveryError(w, err)
		return
	}
	if child.ExecutionID != executionID {
		writeDelegationRecoveryError(w, sessions.ErrDelegationNotOwned)
		return
	}
	if sessions.IsTerminalDelegationStatus(child.LastStatus) {
		waitSeconds = 0
	}
	result, err := owner.Collect(ctx, sessionID, child.ExecutionID, waitSeconds)
	if err != nil {
		writeDelegationRecoveryError(w, uncertainRecovery(manager, ctx, sessionID, launch, err))
		return
	}
	status, _ := result["status"].(string)
	if result["execution_id"] != child.ExecutionID || status == "" {
		writeDelegationRecoveryError(w, uncertainRecovery(manager, ctx, sessionID, launch, errors.New("owner returned a different execution or omitted its status")))
		return
	}
	if sessions.IsTerminalDelegationStatus(status) {
		err = settleRecoveredDelegation(ctx, manager, launch, sessionID, child.ExecutionID, status, result)
	} else {
		err = manager.RecordLaunchedDelegation(ctx, launch, child.ExecutionID, child.Owner, child.WorkflowKey, status)
	}
	if err != nil {
		writeDelegationRecoveryError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func settleRecoveredDelegation(ctx context.Context, manager *sessions.Manager, launch sessions.DelegationLaunch, sessionID, executionID, status string, result map[string]any) error {
	cost, measured, note := programs.DelegationCharge(result)
	_, err := manager.SettleRecoveredDelegation(ctx, launch, sessionID, executionID, status, cost, measured, note)
	return err
}

var errLegacyDelegation = errors.New("the attempt key already identifies a legacy owner execution; inspect it with Agent Manager")

type admissionCeilingError struct{ *sessions.SpendExceededError }

type uncertainDelegationError struct{ detail string }

func (e uncertainDelegationError) Error() string { return "ambiguous_response: " + e.detail }

func uncertainRecovery(manager *sessions.Manager, ctx context.Context, sessionID string, launch sessions.DelegationLaunch, err error) error {
	accountingCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	marked := markDelegationUncertain(manager, accountingCtx, sessionID, err)
	return uncertainDelegationError{detail: redactOwnerKey(marked.Error(), launch)}
}

func redactOwnerKey(message string, launch sessions.DelegationLaunch) string {
	return strings.NewReplacer(launch.OwnerKey, "[reserved delegation key]", url.QueryEscape(launch.OwnerKey), "[reserved delegation key]").Replace(message)
}

func writeDelegationRecoveryError(w http.ResponseWriter, err error) {
	var exceeded *sessions.SpendExceededError
	var admissionCeiling admissionCeilingError
	var refused *programs.DelegationAdmissionError
	var uncertain uncertainDelegationError
	switch {
	case errors.Is(err, sessions.ErrDelegationNotOwned), errors.Is(err, sessions.ErrDelegationNotFound):
		writeBridgeFailureResult(w, http.StatusForbidden, "", errors.New("delegation is not owned by the verified caller and request"), bindings.Failure{Status: "refused", Class: "no_grant"}, "none")
	case errors.Is(err, errLegacyDelegation):
		writeBridgeFailureResult(w, http.StatusConflict, "", err, bindings.Failure{Status: "refused", Class: "no_grant"}, "none")
	case errors.As(err, &admissionCeiling):
		writeBridgeFailureResult(w, http.StatusTooManyRequests, "agent/start", err, bindings.ClassifyFailure(err), "none")
	case errors.As(err, &refused):
		writeBridgeFailureResult(w, refused.StatusCode, "agent/start", err, bindings.Failure{Status: "refused", Class: "no_grant", HTTPStatus: refused.StatusCode}, "none")
	case errors.As(err, &exceeded):
		writeBridgeError(w, http.StatusTooManyRequests, exceeded.Error())
	case errors.As(err, &uncertain):
		writeBridgeFailureResult(w, http.StatusBadGateway, "", err, bindings.Failure{Status: "failed", Class: "ambiguous_response"}, "")
	default:
		writeBridgeError(w, http.StatusInternalServerError, fmt.Sprintf("retain recoverable delegation: %v", err))
	}
}
