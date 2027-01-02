// Package sourceintake exposes machine activity to the owner. The private
// runtime has already chosen and authenticated the workspace. The intent
// addresses that apps once used to ask for time answer 410 Gone and name
// the Time Requests service that replaced them.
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
	"github.com/vrooli/api-core/schedule"
	"github.com/vrooli/vrooli/packages/proto/gen/go/personal-planner/v1/requests/requests_v1connect"

	"personal-planner/internal/apps"
	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

const Root = "/api/v1/source-intake"

// maxActivityRange bounds one activity read to a month view with margins.
const maxActivityRange = 62 * 24 * time.Hour

func nativeRESTException(request, response, errorPayload module.RESTPayload) *module.RESTException {
	return module.NewRESTException(
		module.RESTReasonThirdPartyShape,
		"Machine activity observations from registered apps, read by the owner.",
		request, response, errorPayload,
	)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "source_intake_retired", Method: http.MethodPost, Path: Root + "/intents", Summary: "Retired: apps ask for time through Time Requests", Category: "source-intake", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload(), module.ManualJSONPayload())},
	{ID: "source_intake_activity_list", Method: http.MethodGet, Path: Root + "/activity", Summary: "List machine activity (FYI, never counted) overlapping a time range", Category: "source-intake", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload(), module.ErrorEnvelopePayload())},
	{ID: "source_intake_activity_get", Method: http.MethodGet, Path: Root + "/activity/{id}", Summary: "Open one machine activity job", Category: "source-intake", RESTException: nativeRESTException(module.BodylessPayload(), module.ManualJSONPayload(), module.ErrorEnvelopePayload())},
	{ID: "source_intake_activity_watch", Method: http.MethodPut, Path: Root + "/activity/{id}/watch", Summary: "Choose whether Planner tells you when a machine job ends", Category: "source-intake", RESTException: nativeRESTException(module.ManualJSONPayload(), module.ManualJSONPayload(), module.ErrorEnvelopePayload())},
}

func Schema() string { return d.Schema() }

// Module mounts machine activity and the retired intent addresses.
func Module(db *database.RoutedDB, clock schedule.Clock) module.Module {
	return newModule(db, clock, discovery.ResolveExternalURL)
}

// newModule takes the app resolver that turns owner routes into the absolute
// addresses responses carry as openUrl.
func newModule(db *database.RoutedDB, clock schedule.Clock, resolve apps.URLResolver) module.Module {
	s := d.NewStore(db, clock)
	return module.Module{Name: "source-intake", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		// Every intent address of the retired path, so an old caller learns
		// where to go instead of failing silently.
		r.PathPrefix(Root + "/intents").HandlerFunc(retired)
		r.HandleFunc(Root+"/capabilities", retired)
		r.HandleFunc(Root+"/activity", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			from, fromErr := time.Parse(time.RFC3339, req.URL.Query().Get("from"))
			to, toErr := time.Parse(time.RFC3339, req.URL.Query().Get("to"))
			if fromErr != nil || toErr != nil || !to.After(from) || to.Sub(from) > maxActivityRange {
				httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, "choose an RFC 3339 from/to range of up to 62 days")
				return
			}
			result, err := s.ListActivities(req.Context(), from, to)
			links := apps.NewLinks(req.Context(), resolve)
			for i := range result {
				result[i].OpenURL = links.OpenURL(result[i].Source, result[i].OwnerRoute)
			}
			resultJSON(w, result, err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/activity/{id}", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			result, err := s.GetActivity(req.Context(), mux.Vars(req)["id"])
			result.OpenURL = apps.NewLinks(req.Context(), resolve).OpenURL(result.Source, result.OwnerRoute)
			resultJSON(w, result, err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/activity/{id}/watch", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input d.ActivityWatch
			if decode(w, req, &input) {
				result, err := s.WatchActivity(req.Context(), mux.Vars(req)["id"], input)
				result.OpenURL = apps.NewLinks(req.Context(), resolve).OpenURL(result.Source, result.OwnerRoute)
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

// retired answers the intent path Time Requests replaced.
func retired(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	apihttp.WriteJSONResponse(w, http.StatusGone, map[string]string{
		"error":      "source intents are retired",
		"replacedBy": requests_v1connect.TimeRequestServiceName,
		"docs":       "docs/operations/TIME-REQUESTS.md",
	})
}

func resultJSON(w http.ResponseWriter, result any, err error) {
	var invalid d.Invalid
	switch {
	case err == nil:
		apihttp.WriteJSONResponse(w, http.StatusOK, result)
	case errors.As(err, &invalid):
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeInvalidRequest, err.Error())
	case errors.Is(err, d.ErrNotFound), errors.Is(err, d.ErrWithdrawn):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, err.Error())
	case errors.Is(err, d.ErrConflict):
		httpx.WriteError(w, http.StatusConflict, "source_intent_conflict", err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, "Planner could not complete the source request")
	}
}
