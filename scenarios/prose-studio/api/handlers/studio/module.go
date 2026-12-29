package studio

import (
	"net/http"
	"strings"

	"prose-studio/internal/formats"
	"prose-studio/internal/inspection"
	"prose-studio/internal/models"
	"prose-studio/internal/module"
	"prose-studio/internal/prose"

	"github.com/gorilla/mux"
)

func Module(s *prose.Studio) module.Module {
	return module.Module{Name: "studio", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		m := http.NewServeMux()
		formats.Register(m)
		inspection.Register(m)
		models.Register(m, s.TrainingStore())
		training := trainingOwner(m)
		for _, e := range Endpoints {
			if strings.HasPrefix(e.Path, "/api/v1/studio/") {
				m.HandleFunc(e.Method+" "+e.Path, handler(s, e.ID))
			}
			if strings.HasPrefix(e.Path, "/api/v1/models/") {
				router.Handle(e.Path, training).Methods(e.Method)
			} else {
				router.Handle(e.Path, m).Methods(e.Method)
			}
		}
	}}
}
func endpoint(id, method, path, summary string) module.EndpointDescriptor {
	edge := module.BrowserContract(method, "Writing workspace browser API shared by the interactive editor and its CLI.")
	switch id {
	case "studio_import":
		edge.ProtoPayloads.Request.Transport = "multipart/form-data"
	case "studio_export", "studio_preview":
		edge.ProtoPayloads.Response.Transport = "binary"
	case "studio_events":
		edge.ProtoPayloads.Response.Transport = "text/event-stream"
	}
	return module.EndpointDescriptor{ID: id, Method: method, Path: "/api/v1/" + path, Category: "studio", Summary: summary, Description: summary, RESTException: edge}
}

var Endpoints = []module.EndpointDescriptor{
	endpoint("studio_prepare_training", "POST", "models/jobs/prepare", "Prepare a private writing adapter job without starting training"),
	endpoint("studio_train", "POST", "models/jobs/run", "Submit a reviewed training job"),
	endpoint("studio_events", "GET", "models/jobs/{id}/events", "Track local training events"),
	endpoint("studio_voices", "GET", "studio/voices", "List writing styles or read a selected style by key"),
	endpoint("studio_situations", "GET", "studio/situations", "List writing situations and guidance"),
	endpoint("studio_upsert", "PUT", "studio/situations", "Save a reusable writing situation"),
	endpoint("studio_write", "POST", "studio/write", "Queue a draft, revision or guidance preview"),
	endpoint("studio_save", "POST", "studio/save", "Save a manual draft"),
	endpoint("studio_showcase", "GET", "studio/showcase", "Browse writing examples by situation"),
	endpoint("studio_rate", "PUT", "studio/showcase/rating", "Rate one example draft"),
	endpoint("studio_history", "GET", "studio/runs", "Read recent writing history"),
	endpoint("studio_sources", "POST", "studio/sources", "Preview evidence for an explicit public query or source URLs without sending a manuscript"),
	endpoint("studio_handoff", "GET", "studio/runs/{id}/handoff", "Read research recovery instructions without the writing brief"),
	endpoint("studio_recover", "POST", "studio/runs/{id}/recover", "Queue a new draft from permitted browser observations"),
	endpoint("studio_run", "GET", "studio/runs/{id}", "Inspect a writing run"),
	endpoint("studio_import", "POST", "formats/import", "Extract editable document text"),
	endpoint("studio_export", "POST", "formats/export", "Download a formatted document"),
	endpoint("studio_preview", "POST", "formats/preview", "Render the draft for review"),
	endpoint("studio_analyze", "POST", "inspection/analyze", "Inspect a draft as its reader"),
	endpoint("studio_parse", "POST", "inspection/resume/parse", "Parse a resume"),
	endpoint("studio_match", "POST", "inspection/resume/match", "Compare a resume with a job"),
	endpoint("studio_roles", "GET", "models/roles", "List governed writing roles"),
	endpoint("studio_report", "GET", "models/report", "Read local Model Forge state"),
	endpoint("studio_build", "POST", "models/datasets/build", "Build and verify a private writing corpus"),
	endpoint("studio_inspect", "POST", "models/datasets/inspect", "Inspect a corpus"),
	endpoint("studio_verify", "POST", "models/datasets/verify", "Verify a corpus"),
	endpoint("studio_ingest", "POST", "models/datasets/ingest", "Ingest a writing corpus"),
	endpoint("studio_manuscript_audit", "POST", "studio/manuscript/audit", "Compare a manuscript copy with its plan using local semantic checks without saving"),
}
