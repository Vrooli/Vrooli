package library

import (
	"bytes"
	"errors"
	"net/http"
	"net/url"

	"connectrpc.com/connect"
	"github.com/gorilla/mux"
	libraryconnect "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-onboarding/v1/library/libraryv1connect"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/authz"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/library"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/module"
	"github.com/vrooli/vrooli/scenarios/vrooli-onboarding/internal/targetproxy"
)

// Others is how this computer reaches the other ones, what it remembers of them,
// and how other devices reach it.
type Others struct {
	Reach  targetproxy.Reacher
	Memory *library.Remembered
	// Addresses says where a person can open an app.
	Addresses Addresses
	// Authority resolves and authorizes an explicit shared-data app launch
	// before its request is forwarded through Bridge. Ordinary opens ignore it.
	Authority *targetproxy.Authority
}

// Module mounts LibraryService and the route that serves app icons.
func Module(service *library.Library, changes Changes, others Others) module.Module {
	path, handler := libraryconnect.NewLibraryServiceHandler(NewConnectHandler(service, changes),
		connect.WithInterceptors(wayToYes(others.Addresses, changes), authz.MutationInterceptor(), remember(others.Memory), openElsewhere(others.Reach, others.Authority), targetproxy.Interceptor(others.Reach, service.ThisComputer)))
	mounted := module.Connect("library", path, rememberDevice(others.Addresses, handler), Endpoints)
	mountService := mounted.Mount
	mounted.Mount = func(router *mux.Router) {
		mountService(router)
		router.HandleFunc(library.IconRoute+"{app}", iconHandler(service, others.Reach)).Methods(http.MethodGet)
	}
	return mounted
}

// iconHandler serves a picture found by the library, here or on the computer that
// the address names. The browser may keep it, and asks again whether it is still
// the same one.
func iconHandler(service *library.Library, reach targetproxy.Reacher) http.HandlerFunc {
	read := func(r *http.Request) ([]byte, error) {
		app, target := mux.Vars(r)["app"], r.URL.Query().Get("target")
		if isHere(target) {
			return service.Icon(r.Context(), app)
		}
		data, err := targetproxy.Fetch(r.Context(), reach, target, library.IconPath(url.PathEscape(app)), r.Header.Get("Authorization"))
		if err == nil && !bytes.HasPrefix(data, pngStart) {
			return nil, library.ErrNotFound
		}
		return data, err
	}
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := read(r)
		if err != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, library.ErrNotFound) {
				status = http.StatusNotFound
			}
			http.Error(w, "There is no picture for this app.", status)
			return
		}
		tag := etag(data)
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=300")
		w.Header().Set("ETag", tag)
		if r.Header.Get("If-None-Match") == tag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		_, _ = w.Write(data)
	}
}

// pngStart is how every PNG begins. Nothing else from another computer is served
// under this address.
var pngStart = []byte("\x89PNG\r\n\x1a\n")

func endpoint(id, procedure, summary, description string, errs ...module.ErrorDesc) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Path: procedure, Method: http.MethodPost, Summary: summary, Description: description, Category: "library", Errors: errs}
}

var notFound = module.ErrorDesc{Status: 404, Code: "not_found", Description: "No app or part has this id"}

// Endpoints describes every route of this module.
var Endpoints = []module.EndpointDescriptor{
	endpoint("library_overview", libraryconnect.LibraryServiceGetOverviewProcedure, "Read Home", "What needs a person, what is on, and measured memory."),
	endpoint("library_list_apps", libraryconnect.LibraryServiceListAppsProcedure, "List apps", "One page of the merged list, with counts for each kind. Without shelves it leaves out unfinished apps."),
	endpoint("library_get_app", libraryconnect.LibraryServiceGetAppProcedure, "Read one app", "Everything known about one app: what it uses, what needs it, and the keys it asks for by name.", notFound),
	endpoint("library_list_parts", libraryconnect.LibraryServiceListPartsProcedure, "List shared parts", "Engines with their last known state. Never asks every engine."),
	endpoint("library_await_change", libraryconnect.LibraryServiceAwaitChangeProcedure, "Wait for a change", "Returns when the library differs from the given revision, or after at most 10 seconds."),
	endpoint("library_open_app", libraryconnect.LibraryServiceOpenAppProcedure, "Open an app", "Wakes the app when it sleeps and answers with its address.", notFound),
	endpoint("library_plan_change", libraryconnect.LibraryServicePlanChangeProcedure, "Plan a change", "Turns wishes into the exact changes they would cause. Changes nothing."),
	endpoint("library_apply_change", libraryconnect.LibraryServiceApplyChangeProcedure, "Make a planned change", "Accepts one exact plan. A plan that no longer matches is refused.", module.ErrorDesc{Status: 409, Code: "aborted", Description: "Something changed since the plan was made"}),
	endpoint("library_get_change", libraryconnect.LibraryServiceGetChangeProcedure, "Follow a change", "Progress of each step, and the wishes that would undo it.", notFound),
	endpoint("library_list_changes", libraryconnect.LibraryServiceListChangesProcedure, "List earlier changes", "What was changed here, newest first, and whether it can be undone."),
	endpoint("library_inspect_package_source", libraryconnect.LibraryServiceInspectPackageSourceProcedure, "Inspect a package source", "Verifies one local package or HTTPS link and answers with its identity, compatibility and cost. The private location is never returned."),
	endpoint("library_get_package_provenance", libraryconnect.LibraryServiceGetPackageProvenanceProcedure, "Read package provenance", "Where an installed package release came from: kind, publisher, version and an opaque fingerprint.", notFound),
	{ID: "library_icon", Path: library.IconRoute + "{app}", Method: http.MethodGet, Summary: "Read an app's picture", Description: "The app's own icon as a PNG. `target` names another computer.", Category: "library",
		RESTException: &module.RESTException{
			Reason: module.RESTReasonThirdPartyShape,
			Note:   "Browser image elements request PNG bytes by URL. A conditional request may receive a bodyless 304. Errors are plain text.",
			ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "none", Conformance: "none"},
				Response: module.RESTPayload{Transport: "binary", Conformance: "external_shape"},
				Error:    module.RESTPayload{Transport: "text", Conformance: "external_shape"},
			},
		},
	},
}
