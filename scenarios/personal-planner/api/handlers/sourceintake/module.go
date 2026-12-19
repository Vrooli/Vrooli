// Package sourceintake exposes owner-controlled source intake. The private
// runtime has already chosen and authenticated the workspace.
package sourceintake

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/endpoints"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

const Root = "/api/v1/source-intake"

// maxActivityRange bounds one activity read to a month view with margins.
const maxActivityRange = 62 * 24 * time.Hour

var sourceDocument = &module.RESTException{
	Reason: endpoints.RESTReasonThirdPartyShape,
	Note:   "Versioned scheduling intents and explicit owner review for registered sources.",
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "source_intake_capabilities", Method: http.MethodGet, Path: Root + "/capabilities", Summary: "List registered scheduling source capabilities", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_list", Method: http.MethodGet, Path: Root + "/intents", Summary: "List private intents and reservations for the selected source", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_get", Method: http.MethodGet, Path: Root + "/intents/{id}", Summary: "Open a private source intent and its current reservation by identity", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_deliver", Method: http.MethodPost, Path: Root + "/intents", Summary: "Record an observed source intent or tombstone", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_preview", Method: http.MethodPost, Path: Root + "/intents/{id}/preview", Summary: "Preview a private review reservation against current availability", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_apply", Method: http.MethodPost, Path: Root + "/intents/{id}/apply", Summary: "Explicitly accept a previewed review reservation", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_release", Method: http.MethodPost, Path: Root + "/intents/{id}/release", Summary: "Release an accepted source reservation without completing source work", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_activity_list", Method: http.MethodGet, Path: Root + "/activity", Summary: "List machine activity (FYI, never counted) overlapping a time range", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_activity_get", Method: http.MethodGet, Path: Root + "/activity/{id}", Summary: "Open one machine activity job", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_activity_watch", Method: http.MethodPut, Path: Root + "/activity/{id}/watch", Summary: "Choose whether Planner tells you when a machine job ends", Category: "source-intake", RESTException: sourceDocument},
}

func Schema() string { return d.Schema() }

func Module(db *database.RoutedDB, clock schedule.Clock) module.Module {
	return newModule(db, clock, discovery.ResolveExternalURL)
}

// newModule takes the app resolver that turns owner routes into the absolute
// addresses responses carry as openUrl.
func newModule(db *database.RoutedDB, clock schedule.Clock, resolve d.URLResolver) module.Module {
	s := d.NewStore(db, clock)
	return module.Module{Name: "source-intake", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(Root+"/capabilities", owner(func(w http.ResponseWriter, _ *http.Request, _ string) {
			apihttp.WriteJSONResponse(w, http.StatusOK, d.Capabilities())
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/intents", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			source := req.URL.Query().Get("source")
			result, err := s.List(req.Context(), source)
			resultJSON(w, d.NewOwnerLinks(req.Context(), resolve).Entries(source, result), err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/intents/{id}", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			source := req.URL.Query().Get("source")
			result, err := s.Get(req.Context(), source, mux.Vars(req)["id"])
			result.OpenURL = d.NewOwnerLinks(req.Context(), resolve).OpenURL(source, result.Intent.OwnerRoute)
			resultJSON(w, result, err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/intents", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input d.Delivery
			if decode(w, req, &input) {
				result, err := s.Deliver(req.Context(), input)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPost)
		r.HandleFunc(Root+"/intents/{id}/preview", owner(func(w http.ResponseWriter, req *http.Request, key string) {
			var input d.Placement
			if decode(w, req, &input) {
				result, err := s.Preview(req.Context(), key, mux.Vars(req)["id"], input)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPost)
		r.HandleFunc(Root+"/intents/{id}/apply", owner(func(w http.ResponseWriter, req *http.Request, key string) {
			var input d.Apply
			if decode(w, req, &input) {
				result, err := s.Apply(req.Context(), key, mux.Vars(req)["id"], input)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPost)
		r.HandleFunc(Root+"/intents/{id}/release", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input d.Release
			if decode(w, req, &input) {
				result, err := s.Release(req.Context(), mux.Vars(req)["id"], input)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPost)
		r.HandleFunc(Root+"/activity", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			from, fromErr := time.Parse(time.RFC3339, req.URL.Query().Get("from"))
			to, toErr := time.Parse(time.RFC3339, req.URL.Query().Get("to"))
			if fromErr != nil || toErr != nil || !to.After(from) || to.Sub(from) > maxActivityRange {
				httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "choose an RFC 3339 from/to range of up to 62 days")
				return
			}
			result, err := s.ListActivities(req.Context(), from, to)
			resultJSON(w, d.NewOwnerLinks(req.Context(), resolve).Activities(result), err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/activity/{id}", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			result, err := s.GetActivity(req.Context(), mux.Vars(req)["id"])
			result.OpenURL = d.NewOwnerLinks(req.Context(), resolve).OpenURL(result.Source, result.OwnerRoute)
			resultJSON(w, result, err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/activity/{id}/watch", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input d.ActivityWatch
			if decode(w, req, &input) {
				result, err := s.WatchActivity(req.Context(), mux.Vars(req)["id"], input)
				result.OpenURL = d.NewOwnerLinks(req.Context(), resolve).OpenURL(result.Source, result.OwnerRoute)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPut)
	}}
}

func owner(fn func(http.ResponseWriter, *http.Request, string)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		key, err := workspaceaccess.RequestKey(r.Context(), r.Header)
		if err != nil {
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthenticated, "open your private workspace to schedule source work")
			return
		}
		fn(w, r, key)
	}
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		httpx.WriteError(w, http.StatusUnsupportedMediaType, httpx.CodeInvalidRequest, "use a versioned JSON request")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil || decoder.Decode(new(any)) != io.EOF {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "source request has unsupported fields or invalid JSON")
		return false
	}
	return true
}

func resultJSON(w http.ResponseWriter, result any, err error) {
	var invalid d.Invalid
	var revision calendar.ErrAllocationRevisionConflict
	switch {
	case err == nil:
		apihttp.WriteJSONResponse(w, http.StatusOK, result)
	case errors.As(err, &invalid), errors.Is(err, d.ErrUnsupported):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	case errors.Is(err, d.ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, err.Error())
	case errors.Is(err, d.ErrConflict), errors.Is(err, d.ErrStale), errors.Is(err, d.ErrWithdrawn),
		errors.Is(err, d.ErrPreview), errors.Is(err, d.ErrAccepted), errors.Is(err, d.ErrUnavailableSlot), errors.As(err, &revision):
		httpx.WriteError(w, http.StatusConflict, "source_intent_conflict", err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not complete the source request")
	}
}
