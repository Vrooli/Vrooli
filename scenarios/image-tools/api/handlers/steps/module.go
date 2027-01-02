// Package steps exposes the same revision and run operations to Studio and
// the command line. The request shape contains choices only.
package steps

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/gorilla/mux"
	"image-tools/internal/httpx"
	"image-tools/internal/module"
	"image-tools/internal/steps"
	"image-tools/internal/storage"
)

const root = "/api/v1/steps"

type route struct {
	id, method, path, summary string
	run                       func(*steps.Engine, http.ResponseWriter, *http.Request)
}

var routes = []route{
	{"list", "GET", "", "Find pictures, drafts and saved tools", list},
	{"batch", "POST", "/batch", "Apply a batch to one selected photo", batch},
	{"create", "POST", "", "Start a picture or save a tool", edit},
	{"asset", "POST", "/assets", "Attach an image, clip or mask", asset},
	{"preview", "POST", "/preview", "Preview an instant edit on the selected picture", preview},
	{"keep", "POST", "/keep", "Keep a result beyond cache expiry", keep},
	{"read", "GET", "/{id}", "Read a picture, its versions and its results", read},
	{"edit", "PUT", "/{id}", "Add an immutable revision", edit},
	{"restore", "POST", "/{id}/restore", "Select an earlier revision", restore},
	{"render", "POST", "/{id}/render", "Play a saved revision", render},
}

var Endpoints = func() []module.EndpointDescriptor {
	out := make([]module.EndpointDescriptor, 0, len(routes))
	for _, r := range routes {
		d := module.EndpointDescriptor{ID: "steps_" + r.id, Path: root + r.path, Method: r.method, Category: "steps", Summary: r.summary, Description: r.summary + ".", RESTException: module.BrowserRESTException("Studio revisions describe an ordered, manifest-defined graph of typed tool settings.")}
		if r.id == "asset" || r.id == "preview" {
			ex := &module.RESTException{Reason: module.RESTReasonMultipartUpload, Note: "Binary image, clip or mask transfer.", ProtoPayloads: &module.RESTProtoPayloads{
				Request:  module.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
				Response: module.RESTPayload{Transport: "json", Conformance: "external_shape"},
				Error:    module.RESTPayload{ProtoFullName: "vrooli.image_tools.v1.shared.ErrorEnvelope", Transport: "json", Conformance: "protojson"},
			}}
			if r.id == "preview" {
				ex.Reason = module.RESTReasonOpsProbe
				ex.ProtoPayloads.Request = module.RESTPayload{Transport: "json", Conformance: "external_shape"}
				ex.ProtoPayloads.Response = module.RESTPayload{Transport: "none", Conformance: "none"}
			}
			d.RESTException = ex
		}
		out = append(out, d)
	}
	return out
}()

func Module(e *steps.Engine) module.Module {
	return module.Module{Name: "steps", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		for _, r := range routes {
			router.HandleFunc(root+r.path, func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Cache-Control", "private, no-store")
				r.run(e, w, req)
			}).Methods(r.method)
		}
	}}
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.UseNumber()
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "invalid settings: "+err.Error())
		return false
	}
	if d.Decode(new(any)) != io.EOF {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "send a single request")
		return false
	}
	return true
}

func send(w http.ResponseWriter, status int, v any, err error) {
	if err != nil {
		status, code := 422, httpx.CodeInvalidRequest
		switch {
		case errors.Is(err, steps.ErrNotFound):
			status, code = 404, httpx.CodeNotFound
		case errors.Is(err, steps.ErrLicense):
			status, code = 403, httpx.CodeHouseholdLicenseRequired
		case errors.Is(err, steps.ErrConflict):
			status = 409
		case errors.Is(err, storage.ErrTooLarge):
			status = 413
		}
		httpx.WriteError(w, status, code, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func list(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	items, err := e.ListForJob(r.Context(), q.Get("photo_id"), q.Get("kind"), q.Get("job_id"))
	send(w, 200, map[string]any{"items": items}, err)
}

func read(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	p, err := e.Get(r.Context(), mux.Vars(r)["id"], r.URL.Query().Get("revision"))
	send(w, 200, p, err)
}

func edit(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	var input steps.Input
	if !decode(w, r, &input) {
		return
	}
	p, err := e.Edit(r.Context(), mux.Vars(r)["id"], input)
	send(w, 201, p, err)
}

func batch(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	var input struct {
		Photo string       `json:"photo_id"`
		Steps []steps.Step `json:"steps"`
	}
	if !decode(w, r, &input) {
		return
	}
	b, err := e.Batch(r.Context(), input.Photo, input.Steps)
	send(w, 202, b, err)
}

func render(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	var input struct {
		Revision    string `json:"revision"`
		Remake      bool   `json:"remake"`
		ConsentStep string `json:"consent_step"`
	}
	if !decode(w, r, &input) {
		return
	}
	p, err := e.RenderWithConsent(r.Context(), mux.Vars(r)["id"], input.Revision, input.Remake, input.ConsentStep)
	send(w, 202, p, err)
}

func restore(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	var input struct {
		Revision     string `json:"revision"`
		BaseRevision string `json:"base_revision"`
	}
	if !decode(w, r, &input) {
		return
	}
	p, err := e.RestoreFrom(r.Context(), mux.Vars(r)["id"], input.Revision, input.BaseRevision)
	send(w, 200, p, err)
}

func keep(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	var input struct {
		Ref string `json:"ref"`
	}
	if !decode(w, r, &input) {
		return
	}
	err := e.Keep(r.Context(), input.Ref)
	send(w, 200, input, err)
}

func asset(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, storage.DefaultMaxBytes+64<<10)
	if err := r.ParseMultipartForm(4 << 20); err != nil {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "choose an image or clip up to 64 MiB")
		return
	}
	defer r.MultipartForm.RemoveAll()
	file, _, err := r.FormFile("file")
	if err != nil {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "a file is required")
		return
	}
	defer file.Close()
	a, err := e.Upload(r.Context(), file)
	send(w, 201, a, err)
}

func preview(e *steps.Engine, w http.ResponseWriter, r *http.Request) {
	var input struct {
		Input string     `json:"input_ref"`
		Step  steps.Step `json:"step"`
		Edge  int        `json:"max_edge"`
	}
	if !decode(w, r, &input) {
		return
	}
	if input.Edge == 0 {
		input.Edge = 256
	}
	data, err := e.Preview(r.Context(), input.Input, input.Step, input.Edge)
	if err != nil {
		send(w, 422, nil, err)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(data)
}
