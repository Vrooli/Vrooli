package shopper

import (
	"deployment-manager/internal/authz"
	"deployment-manager/internal/shopper"
	"deployment-manager/shared"
	"encoding/json"
	"errors"
	"github.com/vrooli/api-core/authn"
	"io"
	"mime"
	"net/http"
)

func (h *Handler) WithRepairs(prepare shopper.PrepareTask) *Handler {
	h.prepare = prepare
	return h
}

func (h *Handler) repair(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	// A deployment grant alone cannot delegate task creation to an agent.
	actor, actorErr := authn.RequireIndependentHuman(ctx)
	if actorErr != nil || authz.RequireWrite(ctx) != nil {
		shared.JSONError(w, "A signed-in operator with write permission must prepare the task.", http.StatusForbidden)
		return
	}
	var req struct {
		WalkID string `json:"walk_id"`
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if media != "application/json" || dec.Decode(&req) != nil || req.WalkID == "" || dec.Decode(new(any)) != io.EOF {
		shared.JSONError(w, "Specify only the walk ID.", http.StatusBadRequest)
		return
	}
	status, err := h.service.PrepareRepair(ctx, req.WalkID, actor.Subject, h.prepare)
	writeRepair(w, status, err)
}

func writeRepair(w http.ResponseWriter, status *shopper.Repair, err error) {
	switch {
	case errors.Is(err, shared.ErrRepairApproval):
		shared.JSONErrorCode(w, http.StatusPreconditionFailed, map[string]string{"code": "repair_approval_pending", "error": shared.ErrRepairApproval.Error()})
	case errors.Is(err, shared.ErrRepairRefused):
		shared.JSONErrorCode(w, http.StatusForbidden, map[string]string{"code": "repair_refused", "error": shared.ErrRepairRefused.Error()})
	case errors.Is(err, shopper.ErrRepairConflict):
		shared.JSONError(w, "Check the latest walk and its repair attempts.", http.StatusConflict)
	case err != nil:
		shared.JSONError(w, "Couldn’t confirm the task in Agent Manager. Retry this walk.", http.StatusServiceUnavailable)
	default:
		shared.JSONOK(w, status)
	}
}
