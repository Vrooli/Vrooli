package shops

import (
	"net/http"

	"deployment-manager/releases"
	"deployment-manager/shared"
)

func (h *Handler) activity(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	items, err := releases.NewSQLRepository(h.Ledger.DB).Outstanding(r.Context())
	if err != nil {
		shared.JSONError(w, "Couldn’t check active releases and readiness reviews.", http.StatusServiceUnavailable)
		return
	}
	shared.JSONOK(w, items)
}
