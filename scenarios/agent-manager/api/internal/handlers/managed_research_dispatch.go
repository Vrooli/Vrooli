package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const managedResearchDispatchPath = "/api/v1/research/managed-dispatch"

type ManagedResearchDispatchReceipt = orchestration.ResearchDispatchGoalReceipt

type ManagedResearchDispatcher interface {
	ReadyFor(context.Context, string, string) error
	Dispatch(context.Context, orchestration.ResearchDispatchRequest, uuid.UUID) (ManagedResearchDispatchReceipt, error)
}

// Publish only stable readiness codes. A typed failure owns its underlying
// cause, which may contain private runtime or credential diagnostics.
func dispatchReadinessReasons(err error) []string {
	var reasons []string
	var collect func(error)
	collect = func(failure error) {
		if group, ok := failure.(interface{ Unwrap() []error }); ok {
			for _, child := range group.Unwrap() {
				collect(child)
			}
			return
		}
		reason := "runtime_unavailable"
		var blocked *orchestration.DispatchReadinessError
		if errors.As(failure, &blocked) {
			switch blocked.Reason {
			case "handoff_unavailable", "profile_unavailable", "goal_loop_disabled", "reservation_unavailable", "callback_unavailable",
				"native_controller_unavailable", "codex_role_unavailable", "native_controls_unavailable", "native_sessions_unavailable", "native_loopback_unsupported":
				reason = blocked.Reason
			}
		}
		if !slices.Contains(reasons, reason) {
			reasons = append(reasons, reason)
		}
	}
	collect(err)
	if len(reasons) == 0 {
		return []string{"runtime_unavailable"}
	}
	return reasons
}

// RegisterManagedResearchDispatch installs the peer-only ingress. An absent
// dispatcher leaves both readiness and launch unavailable.
func RegisterManagedResearchDispatch(router *mux.Router, dispatcher ManagedResearchDispatcher) {
	router.HandleFunc(managedResearchDispatchPath, func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		if err := orchestration.AuthorizeResearchDispatchCaller(ctx, time.Now()); err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "managed research dispatch is limited to the verified Research Desk service"})
			return
		}
		if dispatcher == nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ready": false, "reason": "dispatcher_unavailable"})
			return
		}
		if r.Method == http.MethodGet {
			handoff := r.URL.Query().Get("handoff_contract")
			err := dispatcher.ReadyFor(ctx, r.URL.Query().Get("manager_runner"), handoff)
			if err != nil {
				reasons := dispatchReadinessReasons(err)
				writeJSON(w, http.StatusServiceUnavailable, map[string]any{"ready": false, "reason": reasons[0], "reasons": reasons})
				return
			}
			result := map[string]any{"ready": true}
			if handoff != "" {
				result["handoff_contract"] = handoff
			}
			writeJSON(w, http.StatusOK, result)
			return
		}
		var request struct {
			orchestration.ResearchDispatchRequest
			CallbackID uuid.UUID `json:"callback_id"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || decoder.Decode(new(json.RawMessage)) != io.EOF ||
			request.CallbackID == uuid.Nil || request.ResearchDispatchRequest.Validate() != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "managed dispatch requires a commission, packet revision and callback ID"})
			return
		}
		receipt, err := dispatcher.Dispatch(ctx, request.ResearchDispatchRequest, request.CallbackID)
		if err != nil {
			slog.Warn("commission dispatch failed", "commission", request.CommissionID, "error", err)
		}
		if err != nil || receipt.ResearchDispatchRequest != request.ResearchDispatchRequest || receipt.RunID == uuid.Nil ||
			receipt.SessionID == "" || (receipt.ThreadID == "") != (request.Runner == "opencode") || receipt.AcceptedAt.IsZero() ||
			receipt.GoalVerifiedAt.Before(receipt.AcceptedAt) || receipt.GoalVerifiedAt.After(time.Now()) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "managed research dispatch has no verified goal receipt"})
			return
		}
		writeJSON(w, http.StatusOK, receipt)
	}).Methods(http.MethodGet, http.MethodPost)
}
