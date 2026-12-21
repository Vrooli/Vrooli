//go:build lpbs_qualification || lpbs_rehearsal

package serviceorders

import (
	"errors"

	"github.com/gorilla/mux"

	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/verificationpages"
)

// RegisterVerificationPages lets a sandbox buyer use the same local origin
// as checkout. No proxy or alternate checkout authority is introduced.
func (h *Handler) RegisterVerificationPages(router *mux.Router, dir string) error {
	if !h.deps.TestMode || router == nil || dir == "" || !h.deps.Runtime.SupportsOffer(commerce.WebsiteVerificationOffer, 1) {
		return errors.New("verification pages require a configured sandbox checkout")
	}
	pages := router.NewRoute().Subrouter()
	pages.Use(directRehearsal)
	return verificationpages.RegisterRoutes(pages, dir)
}
