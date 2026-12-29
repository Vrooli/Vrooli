package wiring

import (
	"errors"
	"net/http"
	"os"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/handlers/heldcopy"

	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/installation"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/neighbours"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/setup"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/signin"
)

// Recovery mounts only the four calls owned by the backup app. This computer
// is always the receiver. A tunnel, desktop or installation session has to
// survive independent verification at both ends. A loopback address, service
// token or permission to look at the library cannot stand in for the owner.
func Recovery(router *mux.Router) {
	auth, err := authn.WithDesktopSessionFromEnvironment(os.Getenv)
	if err == nil {
		auth = auth.WithOwnerSignIn(installation.ScenarioName)
	} else {
		auth = authn.Config{}
	}
	mountRecovery(router, auth, waking(setup.WordsFor("copy").Owner))
}

func mountRecovery(router *mux.Router, auth authn.Config, app neighbours.App) {
	relay := &authn.Relay{Auth: auth, Resolve: app.Resolve}
	for _, endpoint := range heldcopy.Endpoints {
		relay.Routes = append(relay.Routes, authn.RelayRoute{Target: app.ID, Procedure: endpoint.Path, Capability: app.ID + ":write"})
	}
	refuse := connect.NewErrorWriter()
	handle := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := authz.RequireMutation(r.Context()); err != nil {
			_ = refuse.Write(w, r, err)
			return
		}
		if len(r.Header.Values("Origin")) > 0 && !apihttp.MatchesWebSocketOrigin(r) {
			_ = refuse.Write(w, r, connect.NewError(connect.CodePermissionDenied, errors.New("Open recovery on this computer's own page.")))
			return
		}
		relay.ServeHTTP(w, signin.ForOwnerRelay(r))
	})
	for _, path := range relay.Paths() {
		router.Handle(path, handle).Methods(http.MethodPost)
	}
}
