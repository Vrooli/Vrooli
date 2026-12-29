// Package voiceclone exposes the explicit consent-gated clone and audio
// extraction HTTP surface. Clone synthesis is a separately named operation;
// ordinary TTS routes cannot reach it.
package voiceclone

import (
	"audio-tools/internal/logx"
	"audio-tools/internal/modulekit"
	intclone "audio-tools/internal/voiceclone"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/module"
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
		Summary:       "Report clone/extract readiness, consent authority state and small-sample guard",
		Description:   "Explicit local cloning route status; reports whether the local engine, consent authority and extraction enhancer are ready without loading model weights.",
		Category:      "voiceclone",
		RESTException: module.OpsRESTException("The UI and local operators check clone and extraction readiness over HTTP."),
	},
	{
		ID: "voiceclone.synthesize", Path: "/v1/voiceclone/synthesize", Method: "POST",
		Summary:       "Generate or measure a consented voice with multipart source, consent and text",
		Description:   "Requires signed, unexpired and unrevoked consent bound to the source WAV and checks the sample size and active speech. Set qualify=true to return JSON match and defect readings without audio.",
		Category:      "voiceclone",
		RESTException: wavUpload("Carries the consent-bound WAV and signed record as one upload. The response is uncached WAV or measurement JSON."),
	},
	{
		ID: "voiceclone.extract", Path: "/v1/voiceclone/extract", Method: "POST",
		Summary:       "Enhance noisy, far-field, whispered or mumbled audio and keep the target intelligible",
		Description:   "Noise-floor-aware Wiener denoise and bounded long-term speech-spectrum EQ; optional target clip reports clone-sensor match before and after.",
		Category:      "voiceclone",
		RESTException: wavUpload("Accepts a WAV and optional target WAV. Returns enhanced audio with processing metrics in the headers."),
	},
}

// Both uploads return WAV by default. The synthesize qualifier returns
// measurement JSON instead, as documented on that endpoint.
func wavUpload(note string) *modulekit.RESTException {
	return &modulekit.RESTException{
		Reason: modulekit.RESTReasonMultipartUpload, Note: note,
		ProtoPayloads: &modulekit.RESTProtoPayloads{
			Request:  modulekit.RESTPayload{Transport: "multipart/form-data", Conformance: "transport_only"},
			Response: modulekit.RESTPayload{Transport: "binary", Conformance: "external_shape"},
			Error:    modulekit.RESTPayload{Transport: "json", Conformance: "external_shape"},
		},
	}
}
