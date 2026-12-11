package browsertargets

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	profiles "github.com/vrooli/browser-automation-studio/services/session-profile/persistence"
)

func registerTargetStateRoute(r chi.Router, service *Service) {
	r.Get("/state", targetEndpoint(func(w http.ResponseWriter, req *http.Request, owner string, id uuid.UUID) {
		profile, err := service.repository(owner).Get(profiles.ProfileID(id.String()))
		if err != nil {
			writeError(w, err)
			return
		}
		if profile == nil {
			writeError(w, ErrNotFound)
			return
		}
		writeResult(w, http.StatusOK, service.describe(profile, owner), nil)
	}))
}
