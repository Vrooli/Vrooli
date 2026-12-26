package catalog

// EligibleStrategies returns the strategy whitelist for an engine as raw
// strings (the selector converts to sttchain.StrategyKind — kept string-typed
// here so this package does not import sttchain and risk an import cycle).
// Unknown engine ids return nil so the caller falls back to provider traits.
func (r *EngineRegistry) EligibleStrategies(engineID string) []string {
	e, ok := r.byID[engineID]
	if !ok {
		return nil
	}
	out := make([]string, len(e.Strategies))
	copy(out, e.Strategies)
	return out
}

// RequiresPCM reports whether the engine needs the ingress substrate to hand
// it canonical PCM (16 kHz mono s16le), per its manifest requires.pcm16kMono.
// The Segmenter uses this for the Passthrough path: a native-streaming engine
// like Kyutai that requires PCM gets the inbound chunks normalized before they
// reach it, whereas a Passthrough BYOK vendor that decodes for itself (no
// manifest entry) does not. Unknown engine ids return false.
func (r *EngineRegistry) RequiresPCM(engineID string) bool {
	e, ok := r.byID[engineID]
	if !ok {
		return false
	}
	return e.Requires.PCM16kMono
}

// ActiveSpeakerMethod returns the manifest's active speaker-isolation method
// name and its config. ok is false when the active method is absent from the
// methods catalog (an invalid manifest the validator would already reject).
func (r *EngineRegistry) ActiveSpeakerMethod() (string, SpeakerMethod, bool) {
	name := r.manifest.SpeakerIsolation.Active
	m, ok := r.manifest.SpeakerIsolation.Methods[name]
	return name, m, ok
}

// knownStrategies is the set of strategy ids the manifest may reference. It is
// duplicated from sttchain.Strategy* string values on purpose so this package
// avoids importing sttchain (which would cycle via egress); registry_test.go
// asserts the two sets stay in lockstep.
var knownStrategies = map[string]struct{}{
	"vad_segment":       {},
	"overlap_agree":     {},
	"passthrough":       {},
	"buffered_fallback": {},
}

var knownSelectionSignals = map[string]struct{}{
	"platform_supported":    {},
	"resource_serviceable":  {},
	"workload_capable":      {},
	"accelerated":           {},
	"native_streaming":      {},
	"low_footprint":         {},
	"dictation_performance": {},
	"recognition_quality":   {},
}

// Validate enforces the manifest invariants the schema cannot express in pure
// JSON-schema terms (cross-field rules). registry_test.go additionally checks
// the manifest against schema.json.

// IsKnownStrategy reports whether id is a declared strategy identifier the
// engine manifest may reference.
func IsKnownStrategy(id string) bool {
	_, ok := knownStrategies[id]
	return ok
}
