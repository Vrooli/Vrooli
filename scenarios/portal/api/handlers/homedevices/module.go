// Package homedevices tells Portal's page server which devices at home it may
// answer. The page server asks, because only that one sees where a connection
// comes from.
package homedevices

import (
	"encoding/json"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/authn"
	"portal/internal/homedevices"
	"portal/internal/module"
)

const path = "/api/v1/home-devices"

var Endpoints = []module.EndpointDescriptor{{
	ID: "home_devices", Path: path, Method: http.MethodGet, Summary: "List the devices at home that may open Portal",
	Description: "The devices the person chose, from the operator state. Answers only this computer. Any failure is an error status, which the page server takes as a no.", Category: "system",
	RESTException: &module.RESTException{Reason: module.RESTReasonThirdPartyShape, Note: "Portal's page server reads it before it answers a device in the home network."},
}}

func Module(chosen func() ([]homedevices.Device, error)) module.Module {
	return module.Module{Name: "homedevices", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(path, func(w http.ResponseWriter, req *http.Request) {
			// The list names what is in the home, so no other device gets it.
			if !authn.FromThisComputer(req) {
				http.Error(w, "Only this computer may ask", http.StatusForbidden)
				return
			}
			devices, err := chosen()
			if err != nil {
				http.Error(w, "The chosen devices are unreadable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			_ = json.NewEncoder(w).Encode(map[string][]homedevices.Device{"devices": append([]homedevices.Device{}, devices...)})
		}).Methods(http.MethodGet)
	}}
}
