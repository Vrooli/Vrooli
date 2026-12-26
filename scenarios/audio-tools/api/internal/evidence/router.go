package evidence

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// Router is the single live seam that turns stored evidence into a request
// route choice using the checked lexicographic rule. The request path and the
// `evidence explain` CLI share this implementation so they cannot drift.
type Router struct {
	Store *Store
	Rule  SelectionRule
	// Serving maps kept post-processor route ids to executable plans. It is
	// data loaded from serving_routes.json; the rule still decides the route.
	Serving ServingRoutes
}

// NewRouter binds a store, the checked selection rule and the declared serving
// route contracts.
func NewRouter(store *Store, rule SelectionRule) *Router {
	return &Router{Store: store, Rule: rule, Serving: DefaultServingRoutes()}
}

// ServingPlan resolves a kept post-processor route id to its executable plan.
func (r *Router) ServingPlan(routeID string, job Job) (ServingRouteContract, bool, string) {
	if r == nil {
		return ServingRouteContract{}, false, "evidence router is not configured"
	}
	contract, ok := r.Serving.Resolve(routeID)
	if !ok {
		return ServingRouteContract{}, false, "no declared serving contract for this route id"
	}
	if err := contract.ValidateForJob(job); err != nil {
		return ServingRouteContract{}, false, err.Error()
	}
	return contract, true, ""
}

// MatchRequest is the request-routing query: one job in one host condition.
type MatchRequest struct {
	Job       Job
	Platform  string
	Condition string
}

// Explain selects the route and returns the full trace, recording a degraded
// fallback when no measured route is eligible. It never hides a fallback.
func (r *Router) Explain(ctx context.Context, match MatchRequest) (Explanation, error) {
	if r == nil || r.Store == nil {
		return Explanation{}, errors.New("evidence router: store is not configured")
	}
	if strings.TrimSpace(r.Rule.ID) == "" {
		return Explanation{}, errors.New("evidence router: selection rule is not configured")
	}
	return ExplainChoice(ctx, r.Store, r.Rule, ChoiceRequest{
		Job: match.Job, Platform: match.Platform, Condition: match.Condition, WriteFallback: true,
	})
}

// FallbackRoute returns the declared degraded route for a job from the rule
// data. It is never promoted as a measured choice.
func (r *Router) FallbackRoute(job Job) string {
	if r == nil {
		return ""
	}
	return strings.TrimSpace(r.Rule.Fallback.RouteByJob[string(job)])
}

// RecordUnservable records an explicit fallback when the measured winner is a
// route this request path cannot serve (for example a post-processing version
// with no adapter). The caller must surface the returned reason as degraded.
func (r *Router) RecordUnservable(ctx context.Context, match MatchRequest, selectedRoute, cause string) (Fallback, error) {
	if r == nil || r.Store == nil {
		return Fallback{}, errors.New("evidence router: store is not configured")
	}
	fallbackRoute := r.FallbackRoute(match.Job)
	if fallbackRoute == "" {
		fallbackRoute = selectedRoute
	}
	reason := fmt.Sprintf("measured route %s was selected by rule %s for %s/%s but cannot be served by this request path: %s; degraded fallback route %s is not promoted by evidence",
		selectedRoute, r.Rule.ID, match.Platform, match.Condition, cause, fallbackRoute)
	return r.Store.RecordFallback(ctx, Fallback{
		Job: match.Job, Platform: match.Platform, Condition: match.Condition,
		RequestedRouteID: selectedRoute, FallbackRouteID: fallbackRoute,
		Cause: reason, Source: "selection_route_unservable",
		SourceRef: fmt.Sprintf("%s/%s/%s/%s", match.Job, match.Platform, match.Condition, selectedRoute),
	})
}

// RecordSelectionError records the reason the evidence decision itself could
// not be made, returning the stored fallback row or an error that callers must
// fail closed on rather than silently using a default.
func (r *Router) RecordSelectionError(ctx context.Context, match MatchRequest, cause string) (Fallback, error) {
	if r == nil || r.Store == nil {
		return Fallback{}, errors.New("evidence router: store is not configured")
	}
	fallbackRoute := r.FallbackRoute(match.Job)
	reason := fmt.Sprintf("evidence selection failed for %s on %s/%s: %v; degraded fallback route %s is not promoted by evidence",
		match.Job, match.Platform, match.Condition, cause, fallbackRoute)
	return r.Store.RecordFallback(ctx, Fallback{
		Job: match.Job, Platform: match.Platform, Condition: match.Condition,
		RequestedRouteID: "", FallbackRouteID: fallbackRoute,
		Cause: reason, Source: "selection_error",
		SourceRef: fmt.Sprintf("%s/%s/%s/error", match.Job, match.Platform, match.Condition),
	})
}

// DetectDeviceClass reports the observed host placement class from the shared
// host device presence. Callers on a GPU host get "gpu"; once the accelerator
// device disappears they get "cpu" and drift is detected.
func DetectDeviceClass(nvidiaDevice string) string {
	if strings.TrimSpace(nvidiaDevice) == "" {
		nvidiaDevice = "/dev/nvidia0"
	}
	if _, err := os.Stat(nvidiaDevice); err == nil {
		return "gpu"
	}
	return "cpu"
}
