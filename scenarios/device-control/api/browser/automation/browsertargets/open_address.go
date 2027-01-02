package browsertargets

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
)

type openAddressRequest struct {
	URL       string        `json:"url"`
	ControlID string        `json:"control_id"`
	Viewport  *ViewportSize `json:"viewport,omitempty"`
}

type openAddressResponse struct {
	Target
	Viewport *ViewportSize `json:"viewport,omitempty"`
}

func (s *Service) serveOpenAddress(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
	var body openAddressRequest
	if err := decodeBody(w, req, &body, 8<<10); err != nil {
		writeError(w, err)
		return
	}
	result, err := s.openAddress(req.Context(), owner, id, req.Header.Get(LeaseHeader), body)
	writeResult(w, http.StatusOK, result, err)
}

func (s *Service) openAddress(ctx context.Context, owner string, id uuid.UUID, token string, request openAddressRequest) (openAddressResponse, error) {
	address := strings.TrimSpace(request.URL)
	if !validWebURL(address) || request.ControlID == "" || len(request.ControlID) > 128 ||
		(request.Viewport != nil && !request.Viewport.valid()) {
		return openAddressResponse{}, ErrInvalid
	}
	var viewport *ViewportSize
	target, err := s.changeControl(ctx, owner, id, true, func(state *runtimeTarget) error {
		if state.controlID != request.ControlID {
			return ErrLease
		}
		now := s.now()
		if state.claim != nil {
			if !state.claim.matches(token) || !state.claim.active(now) {
				return ErrLease
			}
		} else if token != "" {
			return ErrLease
		}
		state.lastUse = now

		// Once a provider command starts, keep the target serialized until its
		// receipt or deadline, even if the viewer disconnects.
		effect, cancel := context.WithTimeout(context.WithoutCancel(ctx), 20*time.Second)
		defer cancel()
		if request.Viewport != nil {
			applied, err := state.updateViewport(effect, *request.Viewport)
			if err != nil {
				return err
			}
			viewport = &applied
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		deadline, _ := effect.Deadline()
		// Leave time to receive the driver's terminal navigation result.
		timeout := min(15_000, int((time.Until(deadline)-time.Second)/time.Millisecond))
		if timeout <= 0 {
			return ErrUnavailable
		}
		if err := state.navigate(effect, address, session.WithNavigateTimeout(timeout)); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}

		now = s.now()
		if state.claim == nil {
			state.assignHuman(now, nil)
		} else {
			state.claim.expires = now.Add(claimTTL)
			state.lastUse = now
		}
		return nil
	})
	if err != nil {
		return openAddressResponse{}, err
	}
	return openAddressResponse{Target: target, Viewport: viewport}, nil
}
