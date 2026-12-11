package module

import (
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/connectmux"
)

// Connect constructs a module for a generated Connect service handler.
// Handler construction and endpoint descriptors remain owned by the scenario.
func Connect(name, path string, handler http.Handler, descriptors []EndpointDescriptor) Module {
	return Module{
		Name: name,
		Mount: func(router *mux.Router) {
			connectmux.RegisterServices(router, connectmux.ServiceMount{Path: path, Handler: handler})
		},
		Endpoints: descriptors,
	}
}
