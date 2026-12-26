// Package voiceclone exposes the explicit consent-gated clone and audio
// extraction HTTP surface. Clone synthesis is a separately named operation;
// ordinary TTS routes cannot reach it.
package voiceclone

import (
	"audio-tools/internal/logx"
	"audio-tools/internal/modulekit"
	intclone "audio-tools/internal/voiceclone"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/schedule"
)

// Deps carries the clone service and the common seams.
type Deps struct {
	Service *intclone.Service
	Logger  logx.Logger
	Clock   schedule.Clock
}

// Module mounts the voice-clone and extraction routes.
func Module(d Deps) modulekit.Module {
	if d.Logger == nil {
		panic("voiceclone.Module requires Deps.Logger")
	}
	h := &handler{service: d.Service, logger: d.Logger}
	return modulekit.Module{
		Name: "voiceclone",
		Mount: func(r *mux.Router) {
			r.HandleFunc("/v1/voiceclone/readiness", h.readiness).Methods("GET")
			r.HandleFunc("/v1/voiceclone/synthesize", h.synthesize).Methods("POST")
			r.HandleFunc("/v1/voiceclone/extract", h.extract).Methods("POST")
		},
		Endpoints: Endpoints,
	}
}

// Endpoints is the machine-readable route description used by codegen.
var Endpoints = []modulekit.EndpointDescriptor{
	{
		ID: "voiceclone.readiness", Path: "/v1/voiceclone/readiness", Method: "GET",
		Summary:     "Report clone/extract readiness, consent authority state and small-sample guard",
		Description: "Explicit local cloning route status; reports whether the local engine, consent authority and extraction enhancer are ready without loading model weights.",
		Category:    "voiceclone",
		RESTException: &modulekit.RESTException{
			Reason: modulekit.RESTReasonOpsProbe,
			Note:   "Local operator readiness probe for the explicit clone/extract route; consumed by curl and the UI without a Connect client.",
		},
	},
	{
		ID: "voiceclone.synthesize", Path: "/v1/voiceclone/synthesize", Method: "POST",
		Summary:     "Clone a consented voice across a script (multipart source+consent+text; returns WAV)",
		Description: "Requires a signed consent record bound to the exact source WAV digest; fails closed on missing, mismatched, expired or revoked consent and on samples outside the small-sample guard.",
		Category:    "voiceclone",
		RESTException: &modulekit.RESTException{
			Reason: modulekit.RESTReasonMultipartUpload,
			Note:   "Carries the consent-bound source WAV plus signed consent JSON as one multipart upload; returns WAV with consent/route headers and never caches audio.",
		},
	},
	{
		ID: "voiceclone.extract", Path: "/v1/voiceclone/extract", Method: "POST",
		Summary:     "Enhance noisy, far-field, whispered or mumbled audio and keep the target intelligible",
		Description: "Noise-floor-aware Wiener denoise and bounded long-term speech-spectrum EQ; optional target clip reports clone-sensor match before and after.",
		Category:    "voiceclone",
		RESTException: &modulekit.RESTException{
			Reason: modulekit.RESTReasonMultipartUpload,
			Note:   "Carries the input WAV (and optional target WAV) as multipart; returns enhanced WAV with signal-processing telemetry headers.",
		},
	},
}
