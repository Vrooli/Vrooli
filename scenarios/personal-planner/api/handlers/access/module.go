// Package access reports the workspace granted by the current Vrooli session.
package access

import (
	"context"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/identity"

	"personal-planner/internal/module"
)

const StatusPath = "/api/v1/access/status"

var Endpoints = []module.EndpointDescriptor{
	{
		ID: "access_status", Method: http.MethodPost, Path: StatusPath,
		Summary: "Resolve the private workspace for the existing Vrooli session", Category: "access",
		RESTException: module.NewRESTException(
			module.RESTReasonThirdPartyShape,
			"Same-origin status facade for browser bootstrapping through Vrooli.",
			module.BodylessPayload(),
			// The handler writes the mode/session envelope and the 503
			// {code:"unavailable"} body directly with encoding/json.
			module.ManualJSONPayload(),
			module.ManualJSONPayload(),
		),
	},
}

type session struct {
	Workspace  string `json:"workspace"`
	Email      string `json:"email,omitempty"`
	CanSignOut bool   `json:"canSignOut"`
}

func Module(ownerKey func(context.Context) (string, error)) module.Module {
	return ModuleForMode(ownerKey, "")
}

func ModuleForMode(ownerKey func(context.Context) (string, error), mode string) module.Module {
	return module.Module{Name: "access", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(StatusPath, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			owner, err := ownerKey(r.Context())
			var current *session
			if err == nil {
				principal, _ := identity.PrincipalFromContext(r.Context())
				current = &session{Workspace: owner, Email: principal.Email}
			} else if status, _ := identity.StatusFromContext(r.Context()); status.FailureClass == identity.FailureUnavailable {
				apihttp.WriteJSONResponse(w, http.StatusServiceUnavailable, struct {
					Code string `json:"code"`
				}{Code: "unavailable"})
				return
			}
			apihttp.WriteJSONResponse(w, http.StatusOK, struct {
				Mode    string   `json:"mode,omitempty"`
				Session *session `json:"session"`
			}{Mode: mode, Session: current})
		}).Methods(http.MethodPost)
	}}
}
