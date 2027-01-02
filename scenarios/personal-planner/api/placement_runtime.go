package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/api-core/timerequests"

	requestsH "personal-planner/handlers/requests"
	"personal-planner/internal/placement/autoplace"
	"personal-planner/internal/requests"
	"personal-planner/internal/review"
	"personal-planner/internal/workspaceaccess"
)

// startFlexiblePlacement runs the placer in every workspace: after changes
// that affect free time (debounced), at day rollover and on a slow sweep.
func startFlexiblePlacement(ctx context.Context, workspaces *workspaceaccess.Store, clock schedule.Clock, reminds requests.Reminds, logger *log.Logger, tick time.Duration) func() {
	runner := &autoplace.Runner{Placer: requests.NewPlacer(clock, reminds), Workspaces: workspaces, Logger: logger, Tick: tick,
		Missing: workspaceaccess.ErrWorkspaceMissing}
	return runner.Start(ctx)
}

// timeRequestReminds is the one rule for an app request's planner_reminds:
// Planner reminds only when it will reach the owner's phone for that app
// (review.AppRemindersCovered), so the app can skip its own reminder. The
// workspace is the one a background pass or app call names, else the
// requesting owner's.
func timeRequestReminds(setup func() review.DeliverySetup) requests.Reminds {
	return func(ctx context.Context, db database.SQLExecutor, app string) (bool, error) {
		key := autoplace.WorkspaceKey(ctx)
		if key == "" {
			key, _ = workspaceaccess.OwnerKey(ctx)
		}
		if key == "" {
			return false, nil
		}
		return review.AppRemindersCovered(ctx, db, key, app, setup)
	}
}

// timeRequestVerifier verifies apps' time-request tokens against the
// scenario-authenticator keys the owner's sign-ins use.
func timeRequestVerifier(getenv func(string) string) authn.TokenVerifier {
	return timerequests.Role.NewVerifierWithJWKSURL(getenv("VROOLI_AUTH_SCENARIO_JWKS_URL"))
}

// routeTimeRequestApps serves apps' time requests in the installation
// owner's workspace and everything else through next. A runtime with no
// owner (an embedded test) takes no app calls.
func routeTimeRequestApps(next http.Handler, workspaces *workspaceaccess.Store, ownerKey string, clock schedule.Clock, reminds requests.Reminds, logger *log.Logger) http.Handler {
	if ownerKey == "" {
		return next
	}
	apps := &requestsH.Apps{Verifier: timeRequestVerifier(os.Getenv), Workspaces: workspaces, OwnerKey: ownerKey, Clock: clock, Reminds: reminds, Logger: logger,
		Missing: workspaceaccess.ErrWorkspaceMissing}
	return apps.Route(next)
}

// appCallsBypass lets apps' time requests past the owner's workspace gate:
// their own token authenticates them.
func appCallsBypass(runtime, gated http.Handler, verifier authn.TokenVerifier) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := requestsH.VerifiedApp(r, verifier); ok {
			runtime.ServeHTTP(w, r)
			return
		}
		gated.ServeHTTP(w, r)
	})
}
