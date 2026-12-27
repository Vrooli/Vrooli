// Package evidence exposes the same model choice used by jobs and records a
// comparison of released results. Pictures and prompts stay in job storage.
package evidence

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gorilla/mux"
	"image-tools/internal/ai"
	"image-tools/internal/backends"
	"image-tools/internal/evidence"
	"image-tools/internal/httpx"
	"image-tools/internal/jobs"
	"image-tools/internal/models"
	"image-tools/internal/module"
	"image-tools/internal/opid"
)

type Queue interface {
	Get(context.Context, string) (jobs.Job, error)
	Schedule(context.Context, string, string) error
}
type handler struct {
	preview    *models.Previewer
	queue      Queue
	setupBytes func(models.Model) int64
}

const (
	explainPath  = "/api/v1/evidence/{operation}"
	pickPath     = "/api/v1/evidence/pick"
	schedulePath = "/api/v1/jobs/{id}/schedule"
)

func Module(preview *models.Previewer, queue Queue, setupBytes func(models.Model) int64) module.Module {
	h := handler{preview, queue, setupBytes}
	return module.Module{Name: "evidence", Endpoints: Endpoints, Mount: func(r *mux.Router) {
		r.HandleFunc(explainPath, h.explain).Methods(http.MethodGet)
		r.HandleFunc(pickPath, h.pick).Methods(http.MethodPost)
		r.HandleFunc(schedulePath, h.schedule).Methods(http.MethodPost)
	}}
}

type explanation struct {
	ModelBytes int64  `json:"model_bytes"`
	PeakBytes  int64  `json:"peak_bytes"`
	LocalFile  bool   `json:"local_file"`
	Manual     bool   `json:"manual_install"`
	SetupBytes int64  `json:"setup_bytes"`
	Model      string `json:"model_id"`
	Reason     string `json:"reason"`
	Wait       int    `json:"estimated_seconds"`
	Wins       int    `json:"wins"`
	Picks      int    `json:"picks"`
}

func (h handler) explain(w http.ResponseWriter, r *http.Request) {
	op := mux.Vars(r)["operation"]
	ctx := r.Context()
	choice, _, err := h.preview.Select(ctx, models.PreviewRequest{Operation: op, OverrideID: r.URL.Query().Get("model")})
	if err != nil {
		httpx.WriteError(w, 409, httpx.CodeInvalidRequest, err.Error())
		return
	}
	tier := backends.TierLocalCPU
	switch {
	case choice.Model.GatewayServed():
		tier = backends.TierGatewayLocal
	case choice.Model.Backend == models.BackendOpenRouter:
		tier = backends.TierBYOK
	case choice.GPUViable:
		tier = backends.TierLocalGPU
	}
	store := h.preview.Registry.Evidence
	id := choice.Model.ID
	history := store.HistoryFor(ctx, op)[id]
	// Studio pins the selected ID when it saves a draft. A later query
	// for that ID still needs the user's evidence, even though the picker
	// now treats it as an explicit choice.
	reason := choice.Reason
	if _, why := history.Rank(); why != "" {
		reason = why + "."
	}
	m := choice.Model
	var size, peak int64
	if m.RequiresWeights() && !m.Source.Manual {
		size, peak = m.Source.DeclaredInstallBytes(m.SizeMBApprox, m.BuildExpansion())
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(explanation{
		ModelBytes: size, PeakBytes: peak, LocalFile: m.Source.LocalPath != "", Manual: m.Source.Manual,
		Model: id, Reason: reason, Wait: store.Wait(ctx, op, id, tier.String()),
		Wins: history.Wins, Picks: history.Picks, SetupBytes: h.setupBytes(choice.Model),
	})
}

// Matching references identify the same immutable, owned upload. Keeping
// comparison data in memory avoids saving private words or filenames as evidence.
type comparisonInput struct {
	operation, seed, words, ref, mask string
}

func comparable(j jobs.Job) (comparisonInput, bool) {
	var p ai.Payload
	if j.State != jobs.StateSucceeded || j.ResultRef == "" || j.Meta["cover"] == "true" || j.Meta["private"] == "true" || json.Unmarshal(j.Payload, &p) != nil {
		return comparisonInput{}, false
	}
	if p.ReferenceKey != "" || len(p.Adapters) > 0 || p.Variations > 1 || p.Params["seed"] == "" {
		return comparisonInput{}, false
	}
	if p.Tier != backends.TierLocalGPU.String() && p.Tier != backends.TierLocalCPU.String() && p.Tier != backends.TierGatewayLocal.String() {
		return comparisonInput{}, false
	}
	v := comparisonInput{operation: p.Operation, seed: p.Params["seed"], words: p.Params["prompt"], ref: p.InputKey, mask: p.MaskKey}
	switch p.Operation {
	case opid.TextToImage:
		return v, v.words != "" && v.ref == "" && v.mask == ""
	case opid.BackgroundRemoval:
		return v, v.ref != "" && v.words == "" && v.mask == ""
	case opid.ObjectRemoval:
		return v, v.ref != "" && v.words == "" && v.mask != ""
	}
	return comparisonInput{}, false
}

func (h handler) pick(w http.ResponseWriter, r *http.Request) {
	var v struct{ Left, Right, Winner string }
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&v); err != nil {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "choose a result or a tie")
		return
	}
	if v.Left == "" && v.Right == "" && v.Winner != "" {
		j, err := h.queue.Get(r.Context(), v.Winner)
		if err != nil || j.State != jobs.StateSucceeded || j.ResultRef == "" {
			httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "choose a finished result")
			return
		}
		if err := h.preview.Registry.Evidence.Prefer(r.Context(), v.Winner); err != nil {
			httpx.WriteError(w, 500, httpx.CodeInternal, "could not record the choice")
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	var left comparisonInput
	for i, id := range []string{v.Left, v.Right} {
		j, err := h.queue.Get(r.Context(), id)
		input, ok := comparable(j)
		if err != nil || !ok || (i > 0 && left != input) {
			httpx.WriteError(w, 409, httpx.CodeInvalidRequest, "choose two released local results made from the same input and seed")
			return
		}
		left = input
	}
	err := h.preview.Registry.Evidence.Pick(r.Context(), v.Left, v.Right, v.Winner)
	if errors.Is(err, evidence.ErrPair) {
		httpx.WriteError(w, 409, httpx.CodeInvalidRequest, err.Error())
		return
	}
	if err != nil {
		httpx.WriteError(w, 500, httpx.CodeInternal, "could not record the comparison")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h handler) schedule(w http.ResponseWriter, r *http.Request) {
	var v struct{ Action string }
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&v) != nil {
		httpx.WriteError(w, 400, httpx.CodeInvalidRequest, "choose pause, tonight, or resume")
		return
	}
	err := h.queue.Schedule(r.Context(), mux.Vars(r)["id"], v.Action)
	if errors.Is(err, jobs.ErrNotFound) {
		httpx.WriteError(w, 404, httpx.CodeInvalidRequest, "job not found")
		return
	}
	if err != nil {
		httpx.WriteError(w, 409, httpx.CodeInvalidRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

var Endpoints = []module.EndpointDescriptor{
	{ID: "model_evidence", Path: explainPath, Method: "GET", Summary: "Explain the next model choice", Category: "models", Description: "Uses the same operation and hardware fit as the selector, with measured waits and blind picks.", RESTException: module.BrowserRESTException("The Studio card displays the selector evidence.")},
	{ID: "blind_pick", Path: pickPath, Method: "POST", Summary: "Record a preferred result", Category: "models", Description: "Saves a selected take or a blind comparison of two released local results made from the same input and seed.", RESTException: module.BrowserRESTException("The Toolkit compares two job identifiers without sending pictures.")},
	{ID: "schedule_job", Path: schedulePath, Method: "POST", Summary: "Pause, defer until tonight or resume work", Category: "jobs", Description: "Acts on an owned job in the durable queue.", RESTException: module.BrowserRESTException("Activity controls the start of one pending job.")},
}
