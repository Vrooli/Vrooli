package handlers

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"

	"agent-manager/internal/orchestration"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
)

const managedResearchDispatchPath = "/api/v1/research/managed-dispatch"

type ManagedResearchDispatchReceipt = orchestration.ResearchDispatchGoalReceipt

type ManagedResearchDispatcher interface {
	Ready(context.Context) error
	Dispatch(context.Context, orchestration.ResearchDispatchRequest, uuid.UUID) (ManagedResearchDispatchReceipt, error)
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
			writeJSON(w, http.StatusServiceUnavailable, map[string]bool{"ready": false})
			return
		}
		if r.Method == http.MethodGet {
			var err error
			if route, ok := dispatcher.(interface {
				ReadyRunner(context.Context, string) error
			}); ok {
				err = route.ReadyRunner(ctx, r.URL.Query().Get("manager_runner"))
			} else {
				err = dispatcher.Ready(ctx)
			}
			if err != nil {
				writeJSON(w, http.StatusServiceUnavailable, map[string]bool{"ready": false})
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"ready": true})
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
		if err != nil || receipt.ResearchDispatchRequest != request.ResearchDispatchRequest || receipt.RunID == uuid.Nil ||
			receipt.SessionID == "" || (receipt.ThreadID == "") != (request.Runner == "opencode") || receipt.AcceptedAt.IsZero() ||
			receipt.GoalVerifiedAt.Before(receipt.AcceptedAt) || receipt.GoalVerifiedAt.After(time.Now()) {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "managed research dispatch has no verified goal receipt"})
			return
		}
		writeJSON(w, http.StatusOK, receipt)
	}).Methods(http.MethodGet, http.MethodPost)
}
