package control

import (
	"net/http"

	"github.com/vrooli/platform-go/substrate"
)

// substratesReport returns the canonical execution-substrate report for this
// host: the data-driven catalogue, the live probe, the machine profile and the
// providers linked into this process. It is the same value `vrooli-substrate`
// prints, served from the owning scenario. Read-only.
func (h *handler) substratesReport(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, substrate.BuildReport(r.Context()))
}

// substratesDoctor returns one finding per catalogue kind with a named remedy
// for every gap. Read-only; an unready provider is reported as ready=false with
// a next_action rather than failing the request.
func (h *handler) substratesDoctor(w http.ResponseWriter, r *http.Request) {
	write(w, http.StatusOK, substrate.Doctor(r.Context()))
}

// substratesGuest answers where a hardware-accelerated guest could run: a local
// candidate, a remote trusted node (with its consent), or an explicit gap. It
// resolves the guest substrate requirement against the same fleet inventory the
// strategy placement uses. Read-only; it dispatches nothing.
func (h *handler) substratesGuest(w http.ResponseWriter, r *http.Request) {
	result := map[string]any{
		"substrates": substrate.GuestSubstrates(),
		"verdict":    h.service.GuestPlacement(r.Context()),
	}
	// The plan a local guest would use, so an operator can see the chosen
	// acceleration, GPU and resources before anything boots.
	if kind := substrate.GuestKind(); kind != "" {
		result["local_plan"] = substrate.PlanLaunch(kind, substrate.CurrentMachine(), substrate.LaunchOptions{Headless: true})
	}
	write(w, http.StatusOK, result)
}
