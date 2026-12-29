package studio

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/gorilla/mux"
	"prose-studio/internal/formats"
	"prose-studio/internal/inspection"
	"prose-studio/internal/models"
	"prose-studio/internal/module"
	"prose-studio/internal/prose"
)

func Module(s *prose.Studio) module.Module {
	return module.Module{Name: "studio", Endpoints: Endpoints, Mount: func(router *mux.Router) {
		m := http.NewServeMux()
		formats.Register(m)
		inspection.Register(m)
		models.Register(m)
		for _, e := range Endpoints {
			if strings.HasPrefix(e.Path, "/api/v1/studio/") {
				m.HandleFunc(e.Method+" "+e.Path, handler(s, e.ID))
			}
			router.Handle(e.Path, m).Methods(e.Method)
		}
	}}
}
func handler(s *prose.Studio, op string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		ctx := r.Context()
		var result any
		var err error
		status := http.StatusOK
		decode := func(v any) error {
			d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
			d.DisallowUnknownFields()
			if err := d.Decode(v); err != nil {
				return err
			}
			if d.Decode(new(any)) != io.EOF {
				return errors.New("expected a single request")
			}
			return nil
		}
		switch op {
		case "studio_voices":
			if key := r.URL.Query().Get("key"); key != "" {
				result, err = s.Voice(ctx, key)
			} else {
				result, err = s.Voices(ctx)
			}
		case "studio_situations":
			result, err = s.Situations(ctx)
		case "studio_upsert":
			var v prose.Situation
			if err = decode(&v); err == nil {
				result, err = s.PutSituation(ctx, v)
			}
		case "studio_showcase":
			result, err = s.Showcase(ctx)
		case "studio_rate":
			var v prose.Rating
			if err = decode(&v); err == nil {
				err = s.Rate(ctx, v)
				result = v
			}
		case "studio_history":
			switch r.URL.Query().Get("view") {
			case "summary":
				result, err = s.History(ctx)
			case "":
				result, err = s.Runs(ctx)
			default:
				err = errors.New("unknown writing history view")
			}
		case "studio_handoff":
			var run prose.Run
			if run, err = s.Run(ctx, r.PathValue("id")); err == nil {
				result, err = run.Handoff()
			}
		case "studio_recover":
			var in prose.RecoveryRequest
			if err = decode(&in); err == nil {
				var next prose.Run
				next, err = s.Recover(ctx, r.PathValue("id"), in)
				result = map[string]string{"id": next.ID, "status": next.Status, "recoveredFrom": next.RecoveredFrom}
				status = http.StatusAccepted
			}
		case "studio_run":
			var run prose.Run
			if run, err = s.Run(ctx, r.PathValue("id")); err == nil {
				switch r.URL.Query().Get("view") {
				case "sample":
					// Expose only the selected visible text. No other draft,
					// source links, job evidence or private prompt fields.
					n, parseErr := strconv.Atoi(r.URL.Query().Get("version"))
					if parseErr != nil || run.Status != "done" || run.Request.Preview || n < 1 || n > len(run.Drafts) {
						err = errors.New("select a completed draft version")
						break
					}
					result = map[string]any{"text": formats.ReaderText(run.Drafts[n-1]), "generated": len(run.Steps) > 0}
				case "receipt":
					result = run.Receipt()
				case "":
					result = run
				default:
					err = errors.New("unknown writing run view")
				}
			}
		case "studio_write", "studio_save":
			var b prose.Brief
			if err = decode(&b); err == nil {
				result, err = s.Submit(ctx, b, op == "studio_save")
			}
			if op == "studio_write" {
				status = http.StatusAccepted
			}
		}
		if err != nil {
			status = http.StatusBadRequest
			if errors.Is(err, sql.ErrNoRows) {
				status = http.StatusNotFound
				err = errors.New("run not found")
			}
			result = map[string]string{"code": "studio_request", "message": err.Error(), "error": err.Error()}
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(result)
	}
}
func endpoint(id, method, path, summary string) module.EndpointDescriptor {
	return module.EndpointDescriptor{ID: id, Method: method, Path: "/api/v1/" + path, Category: "studio", Summary: summary, Description: summary, RESTException: &module.RESTException{Reason: module.RESTReasonBrowserSurface, Note: "Writing workspace browser API shared by the interactive editor and its CLI."}}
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
}
