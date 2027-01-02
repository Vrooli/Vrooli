package deviceworkspace

import (
	"encoding/json"
	"io"
	"net/http"
	"time"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/control"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
)

// Decisions arrive only through the verified Web Console gateway. The
// gateway verifies the conversation and obtains the decision from Agent Manager.
type handoffDecision struct {
	TargetID     string    `json:"target_id"`
	RunID        uuid.UUID `json:"run_id"`
	OwnerKey     string    `json:"owner_key"`
	GrantReceipt string    `json:"grant_receipt"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type handoffRequest struct {
	ControlID string           `json:"control_id"`
	Decision  *handoffDecision `json:"decision,omitempty"`
}

func mountHandoff(router *mux.Router, service *control.Service, verifier authn.TokenVerifier) {
	for _, operation := range []string{"share", "take-control", "return"} {
		router.Handle(Path+"/{id}/"+operation, requireGateway(service, verifier, func(w http.ResponseWriter, r *http.Request, owner, id, token string) {
			var request handoffRequest
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&request) != nil || decoder.Decode(new(any)) != io.EOF {
				writeError(w, control.ErrDeviceTargetHandoff)
				return
			}
			epoch, err := uuid.Parse(request.ControlID)
			if err != nil || epoch == uuid.Nil || epoch.String() != request.ControlID {
				writeError(w, control.ErrDeviceTargetHandoff)
				return
			}
			if operation == "take-control" {
				if request.Decision != nil || token != "" {
					writeError(w, control.ErrDeviceTargetHandoff)
					return
				}
				claim, err := service.TakeDeviceTarget(r.Context(), id, owner, request.ControlID)
				if err != nil {
					writeError(w, err)
					return
				}
				writeJSON(w, http.StatusOK, claim)
				return
			}
			decision := request.Decision
			if decision == nil || decision.TargetID != id || decision.OwnerKey != owner || decision.RunID == uuid.Nil ||
				decision.GrantReceipt == "" || !time.Now().Before(decision.ExpiresAt) {
				writeError(w, control.ErrDeviceTargetHandoff)
				return
			}
			binding := control.DeviceTargetRunBinding{
				Owner: owner, TargetID: id, RunID: decision.RunID, GrantReceipt: decision.GrantReceipt, ExpiresAt: decision.ExpiresAt,
			}
			assign := service.ShareDeviceTarget
			if operation == "return" {
				assign = service.ReturnDeviceTarget
			}
			target, err := assign(r.Context(), binding, token, request.ControlID)
			if err != nil {
				writeError(w, err)
				return
			}
			writeJSON(w, http.StatusOK, target)
		})).Methods(http.MethodPost)
	}
}
