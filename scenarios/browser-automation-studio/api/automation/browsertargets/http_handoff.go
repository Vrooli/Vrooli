package browsertargets

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type targetHandoffDecision struct {
	TargetID            uuid.UUID `json:"target_id"`
	RunID               uuid.UUID `json:"run_id"`
	OwnerKey            string    `json:"owner_key"`
	GrantReceipt        string    `json:"grant_receipt"`
	ProfileID           string    `json:"profile_id"`
	AllowedOrigins      []string  `json:"allowed_origins"`
	MaxActions          int64     `json:"max_actions"`
	MaxBytes            int64     `json:"max_bytes"`
	InvocationStartedAt time.Time `json:"invocation_started_at"`
	ExpiresAt           time.Time `json:"expires_at"`
	Native              bool      `json:"native,omitempty"`
}

type targetHandoffRequest struct {
	ControlID string                 `json:"control_id"`
	Decision  *targetHandoffDecision `json:"decision,omitempty"`
}

// All transitions remain inside the existing Web Console service-role group.
// The gateway derives the owner and supplies a fresh Agent Manager decision
// only for operations that assign input to a run.
func registerTargetHandoffRoutes(r chi.Router, service *Service) {
	for _, operation := range []string{"share", "take-control", "return"} {
		r.Post("/"+operation, targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, targetID uuid.UUID) {
			var handoff targetHandoffRequest
			if err := decodeBody(w, req, &handoff, 8<<10); err != nil || len(handoff.ControlID) > 128 {
				writeError(w, ErrInvalid)
				return
			}
			ctx := req.Context()
			if operation == "take-control" {
				if handoff.Decision != nil {
					writeError(w, ErrInvalid)
					return
				}
				target, err := service.TakeControl(ctx, owner, targetID, handoff.ControlID)
				writeResult(w, http.StatusOK, target, err)
				return
			}
			decision := handoff.Decision
			if decision == nil || decision.TargetID != targetID || decision.OwnerKey != owner || !decision.ExpiresAt.After(service.now()) {
				writeError(w, ErrInvalid)
				return
			}
			binding := RunBinding{
				Owner: owner, TargetID: targetID, RunID: decision.RunID, GrantReceipt: decision.GrantReceipt,
				InvocationStartedAt: decision.InvocationStartedAt.UTC(), ExpiresAt: decision.ExpiresAt,
			}
			if decision.Native {
				if len(decision.AllowedOrigins) != 1 || !IsWorkspaceOrigin(decision.AllowedOrigins[0]) {
					writeError(w, ErrInvalid)
					return
				}
				binding.NativeOrigin = decision.AllowedOrigins[0]
			}
			lease := req.Header.Get(LeaseHeader)
			if operation == "share" {
				target, err := service.Share(ctx, binding, lease, handoff.ControlID)
				writeResult(w, http.StatusOK, target, err)
				return
			}
			target, err := service.ReturnToAgent(ctx, binding, lease, handoff.ControlID)
			writeResult(w, http.StatusOK, target, err)
		}))
	}
}
