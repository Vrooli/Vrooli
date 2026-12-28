package control

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/gorilla/mux"

	internal "github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/module"
)

// SessionHookModule mounts the token-authenticated step-boundary callback a
// trusted node uses for a remote interactive-session batch. It is intentionally
// outside operator.Native: the single-batch bearer token is the authority, and
// an inactive or mismatched hook fails closed before touching session state.
func SessionHookModule(s *internal.Service) module.Module {
	h := &handler{service: s}
	return module.Module{Name: "device-control-session-hooks", Mount: func(r *mux.Router) {
		r.HandleFunc("/api/v1/agent-sessions/{id}/batch-hooks", h.agentSessionBatchHook).Methods(http.MethodPost)
	}}
}

func (h *handler) agentSessionBatchHook(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.Header.Get(internal.AgentSessionBatchHookHeader))
	if token == "" {
		writeError(w, http.StatusForbidden, "batch_hook_denied", internal.ErrAgentSessionBatchHook.Error())
		return
	}
	var request internal.RemoteBatchStepRequest
	decoder := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := decoder.Decode(&request); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid_request", "step hook request is not valid JSON: "+err.Error())
		return
	}
	decision, err := h.service.AgentSessionBatchStep(r.Context(), mux.Vars(r)["id"], token, request)
	if err != nil {
		if errors.Is(err, internal.ErrAgentSessionBatchHook) {
			writeError(w, http.StatusForbidden, "batch_hook_denied", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "invalid_request", err.Error())
		return
	}
	write(w, http.StatusOK, decision)
}
