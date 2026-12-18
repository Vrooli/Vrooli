package browsertargets

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	profiles "github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

// Get projects one retained target without opening a provider session.
func (s *Service) Get(owner string, id uuid.UUID) (Target, error) {
	profile, err := s.repository(owner).Get(profiles.ProfileID(id.String()))
	if err != nil {
		return Target{}, err
	}
	if profile == nil {
		return Target{}, ErrNotFound
	}
	return s.describe(profile, owner), nil
}

func registerTargetStateRoute(r chi.Router, service *Service) {
	r.Get("/state", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
		target, err := service.Get(owner, id)
		writeResult(w, http.StatusOK, target, err)
	}))
}
