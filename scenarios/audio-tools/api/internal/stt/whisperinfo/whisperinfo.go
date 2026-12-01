// Package whisperinfo reports the configured local Whisper model. Lifecycle
// passes the chosen model to Audio Tools via AUDIO_WHISPER_MODEL. This value
// has configuration provenance. The managed inference client separately
// verifies the worker's selected launch artifact at request time. EnvClient
// returns ModelUnknown when configuration is absent.
package whisperinfo

import (
	"audio-tools/internal/envx"
)

// ModelUnknown is the sentinel for "we don't know what the sidecar is
// running." Never fabricate a model name in its place.
const ModelUnknown = "whisper-unknown"

// envVar is the operator-visible knob. Production sets it from the
// whisper resource's resolved model at scenario start.
const envVar = "AUDIO_WHISPER_MODEL"

// Info is the model-truth snapshot returned by Client.
type Info struct {
	ModelID string
	// Engine is the sidecar engine (e.g. "faster_whisper"). Optional —
	// not all production setups surface it.
	Engine string
	// Source is human-readable provenance for diagnostics.
	Source string
}

// Client is the model-truth seam.
//
// seam: whisperinfo.Client is the local-Whisper model-truth seam
// (SEAMS.md row "whisperinfo.Client"). Production wires EnvClient;
// tests inject FakeClient from internal/stt/whisperinfo/mocks.
type Client interface {
	CurrentModel() Info
}

// EnvClient resolves the configured model from the process environment
// via an envx.Reader. Cheap and deterministic — no I/O, no caching
// needed (env values do not change mid-process).
type EnvClient struct {
	Env envx.Reader
}

// New constructs an EnvClient reading the real OS env.
func New() *EnvClient {
	return &EnvClient{Env: envx.OS{}}
}

// NewWith constructs an EnvClient with an injected reader.
func NewWith(env envx.Reader) *EnvClient {
	if env == nil {
		env = envx.OS{}
	}
	return &EnvClient{Env: env}
}

// CurrentModel returns the resolved Info.
func (c *EnvClient) CurrentModel() Info {
	env := c.Env
	if env == nil {
		env = envx.OS{}
	}
	model := env.Get(envVar)
	if model == "" {
		return Info{ModelID: ModelUnknown, Source: "default (env unset)"}
	}
	return Info{
		ModelID: "whisper-" + model,
		Engine:  env.Get("AUDIO_WHISPER_ENGINE"),
		Source:  envVar,
	}
}

var _ Client = (*EnvClient)(nil)
