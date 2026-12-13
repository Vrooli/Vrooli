// Package sourceintake exposes owner-controlled source intake. The private
// runtime has already chosen and authenticated the workspace.
package sourceintake

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/endpoints"
	"github.com/vrooli/api-core/schedule"

	"personal-planner/internal/calendar"
	"personal-planner/internal/httpx"
	"personal-planner/internal/module"
	d "personal-planner/internal/sourceintake"
	"personal-planner/internal/workspaceaccess"
)

const Root = "/api/v1/source-intake"

var sourceDocument = &module.RESTException{
	Reason: endpoints.RESTReasonThirdPartyShape,
	Note:   "Versioned scheduling intents and explicit owner review for registered sources.",
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "source_intake_capabilities", Method: http.MethodGet, Path: Root + "/capabilities", Summary: "List registered scheduling source capabilities", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_list", Method: http.MethodGet, Path: Root + "/intents", Summary: "List private intents and reservations for the selected source", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_get", Method: http.MethodGet, Path: Root + "/intents/{id}", Summary: "Open a private source intent and its current reservation by identity", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_deliver", Method: http.MethodPost, Path: Root + "/intents", Summary: "Record an observed source intent or tombstone", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_content_desk", Method: http.MethodPost, Path: Root + "/content-desk", Summary: "Register approved Content Desk work metadata through shared source intake", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_preview", Method: http.MethodPost, Path: Root + "/intents/{id}/preview", Summary: "Preview a private review reservation against current availability", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_apply", Method: http.MethodPost, Path: Root + "/intents/{id}/apply", Summary: "Explicitly accept a previewed review reservation", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_release", Method: http.MethodPost, Path: Root + "/intents/{id}/release", Summary: "Release an accepted source reservation without completing source work", Category: "source-intake", RESTException: sourceDocument},
	{ID: "source_intake_planner_estimate", Method: http.MethodPost, Path: Root + "/intents/{id}/planner-estimate", Summary: "Record a human-supplied Planner estimate separately from source effort", Category: "source-intake", RESTException: sourceDocument},
}

func Schema() string { return d.Schema() }

func Module(db *database.RoutedDB, clock schedule.Clock) module.Module {
	s := d.NewStore(db, clock)
	return module.Module{Name: "source-intake", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(Root+"/capabilities", owner(func(w http.ResponseWriter, _ *http.Request, _ string) {
			apihttp.WriteJSONResponse(w, http.StatusOK, d.Capabilities())
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/intents", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			result, err := s.List(req.Context(), req.URL.Query().Get("source"))
			resultJSON(w, result, err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/intents/{id}", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			result, err := s.Get(req.Context(), req.URL.Query().Get("source"), mux.Vars(req)["id"])
			resultJSON(w, result, err)
		})).Methods(http.MethodGet)
		r.HandleFunc(Root+"/intents", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input d.Delivery
			if decode(w, req, &input) {
				result, err := s.Deliver(req.Context(), input)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPost)
		r.HandleFunc(Root+"/content-desk", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input struct {
				IdempotencyKey string                  `json:"idempotencyKey"`
				Intent         d.ContentDeskWorkIntent `json:"intent"`
			}
			if decode(w, req, &input) {
				result, err := s.DeliverContentDesk(req.Context(), input.Intent, input.IdempotencyKey)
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
		r.HandleFunc(Root+"/intents/{id}/planner-estimate", owner(func(w http.ResponseWriter, req *http.Request, _ string) {
			var input d.PlannerEstimate
			if decode(w, req, &input) {
				result, err := s.SetPlannerEstimate(req.Context(), mux.Vars(req)["id"], input)
				resultJSON(w, result, err)
			}
		})).Methods(http.MethodPost)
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
