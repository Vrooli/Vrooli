package agentaccess

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/landing"
)

// An agent receives only evidence from its own anonymous page measurement.
// It cannot select the reviewed URL, request another page or read Studio runs.
type LandingReport struct {
	Scope         string          `json:"scope"`
	Status        string          `json:"status"`
	ColdLoads     int             `json:"cold_loads"`
	Accessibility string          `json:"accessibility_status"`
	Scores        *landing.Scores `json:"scores"`
}

var (
	errAuditScope   = errors.New("LIGHTHOUSE_SCOPE")
	errAuditPage    = errors.New("LIGHTHOUSE_ROUTE")
	errAuditMissing = errors.New("LIGHTHOUSE_UNAVAILABLE")
)

func (h *HTTPHandler) lighthouse(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Scenario string `json:"scenario"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	result, err := h.Broker.Lighthouse(r.Context(), chi.URLParam(r, "sessionID"), request.Scenario)
	if err == nil {
		writeResponse(w, result, nil)
		return
	}
	var status int
	switch err {
	case errAuditScope:
		status = http.StatusForbidden
	case errAuditPage:
		status = http.StatusBadRequest
	case errSessionBusy:
		status = http.StatusConflict
	default:
		status = http.StatusUnprocessableEntity
	}
	writeBrowserRejection(w, status, err.Error())
}

func (b *Broker) authorizedLanding(ctx context.Context, sessionID, scenario string, admit bool) (*entry, landing.Route, error) {
	e, _, err := b.lockFreshRun(ctx, sessionID)
	if err != nil {
		return nil, landing.Route{}, errAuditScope
	}
	defer e.opMu.Unlock()
	if admit && e.measuringPage.Load() {
		return nil, landing.Route{}, errSessionBusy
	}
	state, err := e.session.GetNavigationState(ctx, "")
	if err != nil || state == nil || state.SessionID != e.session.ID() || !e.profile.View || !e.profile.AllowsURL(state.URL) {
		return nil, landing.Route{}, errAuditScope
	}
	route, ok := landing.CurrentPage(scenario, state.URL)
	if !ok {
		return nil, landing.Route{}, errAuditPage
	}
	if admit {
		// The isolated load consumes a new navigation admission at this URL.
		if e.session.AuthorizeAction(ctx, "navigate", state.URL, "") != nil || e.revoking.Load() || ctx.Err() != nil {
			return nil, landing.Route{}, errAuditScope
		}
		e.measuringPage.Store(true)
	}
	return e, route, nil
}

// Lighthouse uses the session only to authorize and identify the current page.
// The independent load does not hold the session lock. Recheck the caller,
// grant, lease and selected page before disclosing any measurement.
func (b *Broker) Lighthouse(ctx context.Context, sessionID, scenario string) (*LandingReport, error) {
	e, route, err := b.authorizedLanding(ctx, sessionID, scenario, true)
	if err != nil {
		return nil, err
	}
	defer e.measuringPage.Store(false)
	scores, _ := route.Measure(ctx, b.auditor)
	if scores == nil {
		return nil, errAuditMissing
	}
	current, after, err := b.authorizedLanding(ctx, sessionID, scenario, false)
	if err != nil || current != e || after != route || ctx.Err() != nil {
		return nil, errAuditScope
	}
	status := "scored"
	if len(scores.Limits) > 0 {
		status = "findings"
	}
	return &LandingReport{Scope: "anonymous_landing", Status: status, ColdLoads: 1, Accessibility: "observed_non_gating", Scores: scores}, nil
}
