// Package sttengine is the single source of truth for which speech-to-text
// engines audio-tools can run and what each one is capable of. One checked-in
// JSON manifest (manifest.json, validated against schema.json by
// registry_test.go) describes every engine with positive capability
// declarations plus the speaker-isolation axis. The strategy selector derives
// strategy eligibility from each engine's strategies[]; the post-recognition
// egress gate derives stage applicability from provides.*. No code branches on
// an engine id — callers ask the registry, so adding engine facts is a
// manifest edit backed by a provider declaration and runtime adapter.
//
// Layering: this package owns static capability facts only. Streaming engine
// selection + operator tunables live in persisted StreamConfig; unary batch
// selection is explicit on the transcription request. Both resolve through
// this manifest before routing.
package catalog

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
)

// schemaJSON is the JSON-schema doc for manifest.json. It is embedded so the
// validation test can assert it is well-formed and ships alongside the binary
// as the authoritative shape reference.
//
//go:embed engine_schema.json
var engineSchemaJSON []byte

// Engine kinds — the discriminator that generalises the Local/BYOK/Vrooli
// tiers. Only local_resource engines own a resources/<name>/ folder.
const (
	EngineKindLocalResource = "local_resource"
	EngineKindBYOKAPI       = "byok_api"
	KindVrooliHosted        = "vrooli_hosted"
)

// Confidence-signal identifiers an engine may declare in provides.
const (
	SignalNoSpeechProb = "no_speech_prob"
	SignalAvgLogProb   = "avg_logprob"
)

// Provides is an engine's positive capability declaration. Every field is a
// capability the engine HAS — there are no negative "disable" flags.
type Provides struct {
	NativeStreaming   bool     `json:"nativeStreaming"`
	LowFootprint      bool     `json:"lowFootprint"`
	BuiltinVad        bool     `json:"builtinVad"`
	ConfidenceSignals []string `json:"confidenceSignals"`
	WordTimestamps    bool     `json:"wordTimestamps"`
}

// HasConfidenceSignals reports whether the engine emits the per-segment
// confidence signals the signal-domain egress stage consumes.
func (p Provides) HasConfidenceSignals() bool {
	for _, s := range p.ConfidenceSignals {
		if s == SignalNoSpeechProb || s == SignalAvgLogProb {
			return true
		}
	}
	return false
}

// Requires is what an engine needs from the ingress substrate.
type Requires struct {
	PCM16kMono bool `json:"pcm16kMono"`
}

// Engine is one selectable STT engine.
type Engine struct {
	ID          string `json:"id"`
	DisplayName string `json:"displayName"`
	Kind        string `json:"kind"`
	Resource    string `json:"resource"`
	// AttachOnly marks a local engine whose runtime is managed outside scenario
	// lifecycle. The provider's own health probe, not a lifecycle dependency,
	// proves that the attached runtime is serviceable.
	AttachOnly bool `json:"attachOnly,omitempty"`
	// AutoPlacementModes limits automatic selection to qualified observed
	// placements. A running engine can still be selected explicitly.
	AutoPlacementModes []string `json:"autoPlacementModes,omitempty"`
	Provides           Provides `json:"provides"`
	Requires           Requires `json:"requires"`
	Strategies         []string `json:"strategies"`
}

// SpeakerMethod is one pluggable speaker-isolation method.
type SpeakerMethod struct {
	BackendResource  string  `json:"backendResource"`
	DefaultThreshold float64 `json:"defaultThreshold"`
	Status           string  `json:"status"`
}

// SpeakerIsolation is the parallel pluggable axis: which method is active and
// the catalog of methods. Swapping the method is a one-field manifest edit.
type SpeakerIsolation struct {
	Active  string                   `json:"active"`
	Methods map[string]SpeakerMethod `json:"methods"`
}

// Manifest is the decoded manifest.json.
type Manifest struct {
	Engines          []Engine              `json:"engines"`
	SelectionPolicy  EngineSelectionPolicy `json:"selectionPolicy"`
	SpeakerIsolation SpeakerIsolation      `json:"speakerIsolation"`
}

type EngineSelectionPolicy struct {
	HardFilters       []string `json:"hardFilters"`
	RankedPreferences []string `json:"rankedPreferences"`
	// RecognitionQualityOrder is the data-backed transcript-quality ranking
	// across local batch and streaming engines. Unranked engines come after all
	// declared candidates at this preference.
	RecognitionQualityOrder []string `json:"recognitionQualityOrder,omitempty"`
	// DictationPerformanceOrder is the latency/performance ranking among local
	// native streaming engines only.
	DictationPerformanceOrder []string `json:"dictationPerformanceOrder,omitempty"`
	TiebreakRank              []string `json:"tiebreakRank"`
	ProbeTTLSeconds           int      `json:"probeTtlSeconds"`
}

// Registry is the loaded, validated engine manifest.
//
// seam: EngineRegistry is the engine-capability seam (SEAMS.md row
// "sttengine.Registry"). Production wires the embedded manifest via Default();
// tests build a Registry from an in-test manifest via New.
type EngineRegistry struct {
	manifest Manifest
	byID     map[string]Engine
}

// Default returns the Registry loaded from the embedded manifest.json. It
// panics on a malformed/invalid manifest because a broken capability source is
// a build-time defect, not a runtime condition.
func DefaultEngines() *EngineRegistry {
	r, err := LoadEngines(catalogSeedJSON)
	if err != nil {
		panic(fmt.Sprintf("sttengine: embedded manifest invalid: %v", err))
	}
	return r
}

// Load parses and validates a manifest from raw JSON. Tests use it to build a
// Registry from fixture manifests.
func LoadEngines(raw []byte) (*EngineRegistry, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("parse manifest: %w", err)
	}
	r := NewEngineRegistry(m)
	if err := r.Validate(); err != nil {
		return nil, err
	}
	return r, nil
}

// New builds a Registry from an already-decoded manifest (no validation).
func NewEngineRegistry(m Manifest) *EngineRegistry {
	byID := make(map[string]Engine, len(m.Engines))
	for _, e := range m.Engines {
		byID[e.ID] = e
	}
	return &EngineRegistry{manifest: m, byID: byID}
}

// Engines returns every declared engine in manifest order.
func (r *EngineRegistry) Engines() []Engine { return r.manifest.Engines }

// Engine looks up an engine by id.
func (r *EngineRegistry) Engine(id string) (Engine, bool) {
	e, ok := r.byID[id]
	return e, ok
}

var ErrNoServiceableEngine = errors.New("no_serviceable_engine")

type Candidate struct {
	Engine   Engine `json:"engine"`
	Verdict  string `json:"verdict"`
	Reason   string `json:"reason"`
	Selected bool   `json:"selected"`
}

type Resolution struct {
	Selected   string      `json:"selected"`
	Candidates []Candidate `json:"candidates"`
	// RankedEngineIDs lists all serviceable engines in selection order.
	// Admission can continue down the same order when a request cannot use an engine.
	RankedEngineIDs []string `json:"rankedEngineIds,omitempty"`
	// Degraded is true when the selected engine was admitted from a
	// signal-unavailable snapshot (for example stale control-plane inventory
	// confirmed only by live provider liveness). Callers can surface this
	// instead of mistaking a degraded route for a fresh measured default.
	Degraded bool `json:"degraded,omitempty"`
}

// EngineFacts are the bounded host observations used by ResolveFacts. They
// are intentionally supplied by the caller so the registry remains portable
// and testable; control-plane probing belongs to the audio-tools integration
// seam, not to this static manifest package.
type EngineFacts struct {
	worker                 observedWorker
	PlatformSupported      bool   `json:"platformSupported"`
	Installed              bool   `json:"installed"`
	Running                bool   `json:"running"`
	Healthy                bool   `json:"healthy"`
	ServiceabilityObserved bool   `json:"serviceabilityObserved,omitempty"`
	Serviceable            bool   `json:"serviceable,omitempty"`
	WorkloadCapable        bool   `json:"workloadCapable"`
	Accelerated            bool   `json:"accelerated"`
	ObservedMode           string `json:"observedMode,omitempty"`
	Attached               bool   `json:"attached,omitempty"`
	SignalUnavailable      bool   `json:"signalUnavailable"`
	Reason                 string `json:"reason,omitempty"`
}

// Resolve chooses from observed serviceability and declared capabilities. The
// registry owns policy ordering; callers provide the live liveness seam. A
// native-streaming engine is preferred because it avoids buffered fallback,
// while manifest order remains the deterministic tie-break.
func (r *EngineRegistry) Resolve(available func(string) bool) (Resolution, error) {
	facts := make(map[string]EngineFacts, len(r.manifest.Engines))
	for _, e := range r.manifest.Engines {
		ok := available == nil || available(e.ID)
		reason := "no liveness callback configured; assumed available"
		if available != nil && ok {
			reason = "provider health reports serviceable"
		} else if available != nil {
			reason = ""
		}
		facts[e.ID] = EngineFacts{
			PlatformSupported:      true,
			Installed:              available == nil,
			Running:                available == nil,
			Healthy:                available == nil,
			ServiceabilityObserved: available != nil,
			Serviceable:            ok,
			Attached:               e.AttachOnly && available != nil && ok,
			WorkloadCapable:        true,
			Reason:                 reason,
		}
	}
	return r.ResolveFacts(facts)
}

// ResolveFacts chooses an engine from explicit host facts. Hard filters reject
// candidates before ranked preferences are applied. The final tie-break is
// manifest order, which is deterministic but never the primary selection
// signal.
func (r *EngineRegistry) ResolveFacts(facts map[string]EngineFacts) (Resolution, error) {
	resolution := Resolution{Candidates: make([]Candidate, 0, len(r.manifest.Engines))}
	hardFilters := r.manifest.SelectionPolicy.HardFilters
	if len(hardFilters) == 0 {
		hardFilters = []string{"platform_supported", "resource_serviceable"}
	}
	for _, e := range r.manifest.Engines {
		candidate := Candidate{Engine: e, Verdict: "rejected"}
		fact, ok := facts[e.ID]
		if !ok {
			candidate.Reason = "signal_unavailable: no host facts for candidate"
			resolution.Candidates = append(resolution.Candidates, candidate)
			continue
		}
		for _, filter := range hardFilters {
			var rejected string
			switch filter {
			case "platform_supported":
				if !fact.PlatformSupported {
					rejected = "platform_unsupported: observed platform is unsupported"
				}
			case "resource_serviceable":
				if fact.ServiceabilityObserved {
					if !fact.Serviceable {
						rejected = "not_serviceable: provider health reports unavailable"
					}
				} else if !fact.Installed {
					rejected = "not_installed: backing resource is not installed"
				} else if !fact.Running || !fact.Healthy {
					rejected = "not_serviceable: observed running=false or healthy=false"
				}
			case "workload_capable":
				if !fact.WorkloadCapable {
					rejected = "capability_mismatch: workload_capable=false"
				}
			}
			if rejected != "" {
				if fact.Reason != "" {
					rejected += " (" + fact.Reason + ")"
				}
				candidate.Reason = rejected
				resolution.Candidates = append(resolution.Candidates, candidate)
				break
			}
		}
		if candidate.Reason != "" {
			continue
		}
		if len(e.AutoPlacementModes) != 0 && !slices.Contains(e.AutoPlacementModes, fact.ObservedMode) {
			candidate.Reason = fmt.Sprintf("placement_not_qualified: automatic selection requires one of %v; observed placement %q", e.AutoPlacementModes, fact.ObservedMode)
			resolution.Candidates = append(resolution.Candidates, candidate)
			continue
		}
		candidate.Verdict = "candidate"
		candidate.Reason = fact.Reason
		if candidate.Reason == "" {
			candidate.Reason = "serviceability signal: backing engine is available"
		}
		if fact.SignalUnavailable {
			candidate.Reason = "signal_unavailable: " + candidate.Reason
		}
		resolution.Candidates = append(resolution.Candidates, candidate)
	}
	ranked := make([]int, 0, len(resolution.Candidates))
	for i := range resolution.Candidates {
		if resolution.Candidates[i].Verdict == "candidate" {
			ranked = append(ranked, i)
		}
	}
	if len(ranked) == 0 {
		return resolution, fmt.Errorf("%w: start a configured STT resource", ErrNoServiceableEngine)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		return betterByPolicy(r.manifest.SelectionPolicy, resolution.Candidates[ranked[i]].Engine, resolution.Candidates[ranked[j]].Engine, facts)
	})
	resolution.RankedEngineIDs = make([]string, 0, len(ranked))
	for _, index := range ranked {
		resolution.RankedEngineIDs = append(resolution.RankedEngineIDs, resolution.Candidates[index].Engine.ID)
	}
	selected := ranked[0]
	resolution.Candidates[selected].Selected = true
	resolution.Candidates[selected].Verdict = "selected"
	selectedFacts := facts[resolution.Candidates[selected].Engine.ID]
	reason := selectionReason(r.manifest.SelectionPolicy, resolution.Candidates, selected, facts)
	if selectedFacts.SignalUnavailable {
		resolution.Degraded = true
		reason = "degraded (control-plane inventory signal unavailable or stale; provider liveness confirmed); " + reason
	}
	if selectedFacts.Attached {
		reason = "attached (provider health confirmed, lifecycle external); " + reason
	}
	resolution.Candidates[selected].Reason = reason
	resolution.Selected = resolution.Candidates[selected].Engine.ID
	return resolution, nil
}

// eligible reports the candidates that survived the hard filters. A claim about
// "all candidates" is only true of these; rejected engines were never in the
// running and must not be counted for or against a preference.
func eligible(candidates []Candidate) []Candidate {
	out := make([]Candidate, 0, len(candidates))
	for _, c := range candidates {
		if c.Verdict == "rejected" {
			continue
		}
		out = append(out, c)
	}
	return out
}

func countEligible(candidates []Candidate, pred func(Candidate) bool) int {
	n := 0
	for _, c := range eligible(candidates) {
		if pred(c) {
			n++
		}
	}
	return n
}

// selectionReason explains the decision in terms that survive being read back
// as evidence.
//
// The prior version inferred a universal from a single fact: when the SELECTED
// engine was not accelerated it reported "accelerated=false for all
// candidates", without looking at any other candidate. That sentence reads as a
// benign tuning note, and it is what a stalled GPU engine hid behind while
// every dictation session ran on a CPU batch engine. A reason string is a
// diagnostic surface; it may only assert what it has actually checked.
func selectionReason(policy EngineSelectionPolicy, candidates []Candidate, selected int, facts map[string]EngineFacts) string {
	for _, preference := range policy.RankedPreferences {
		switch preference {
		case "dictation_performance":
			if rank := slices.Index(policy.DictationPerformanceOrder, candidates[selected].Engine.ID); rank >= 0 {
				return fmt.Sprintf("dictation_performance: highest serviceable engine at declared rank %d", rank+1)
			}
		case "recognition_quality":
			if rank := slices.Index(policy.RecognitionQualityOrder, candidates[selected].Engine.ID); rank >= 0 {
				return fmt.Sprintf("recognition_quality: highest serviceable engine at declared rank %d", rank+1)
			}
		case "native_streaming":
			if candidates[selected].Engine.Provides.NativeStreaming {
				return "native_streaming=true ranked above buffered candidates"
			}
			if others := countEligible(candidates, func(c Candidate) bool {
				return c.Engine.Provides.NativeStreaming
			}); others > 0 {
				// The winner is buffered while a streaming engine was eligible.
				// Say so: this is the shape of a policy inversion, not a tie.
				return fmt.Sprintf("selected engine is buffered while %d native-streaming candidate(s) were eligible; check ranked preference order", others)
			}
			return "no eligible candidate offers native streaming; tiebreak=manifest_order"
		case "low_footprint":
			if candidates[selected].Engine.Provides.LowFootprint {
				return "low_footprint=true ranked above larger-footprint candidates"
			}
			if others := countEligible(candidates, func(c Candidate) bool {
				return c.Engine.Provides.LowFootprint
			}); others > 0 {
				return fmt.Sprintf("selected engine is not low-footprint while %d low-footprint candidate(s) were eligible; check ranked preference order", others)
			}
			return "no eligible candidate declared low_footprint; tiebreak=manifest order"
		case "accelerated":
			if facts[candidates[selected].Engine.ID].Accelerated {
				return "accelerated=true ranked above non-accelerated candidates"
			}
			if others := countEligible(candidates, func(c Candidate) bool {
				return facts[c.Engine.ID].Accelerated
			}); others > 0 {
				return fmt.Sprintf("selected engine is not accelerated while %d accelerated candidate(s) were eligible; check ranked preference order", others)
			}
			return "no eligible candidate reported acceleration; tiebreak=manifest_order"
		}
	}
	return "tiebreak: declared policy then manifest order"
}

func betterByPolicy(policy EngineSelectionPolicy, left, right Engine, facts map[string]EngineFacts) bool {
	for _, preference := range policy.RankedPreferences {
		switch preference {
		case "dictation_performance":
			if l, r := policy.dictationRank(left.ID), policy.dictationRank(right.ID); l != r {
				return l < r
			}
		case "recognition_quality":
			if l, r := policy.recognitionQualityRank(left.ID), policy.recognitionQualityRank(right.ID); l != r {
				return l < r
			}
		case "accelerated":
			if facts[left.ID].Accelerated != facts[right.ID].Accelerated {
				return facts[left.ID].Accelerated
			}
		case "low_footprint":
			if left.Provides.LowFootprint != right.Provides.LowFootprint {
				return left.Provides.LowFootprint
			}
		case "native_streaming":
			if left.Provides.NativeStreaming != right.Provides.NativeStreaming {
				return left.Provides.NativeStreaming
			}
		}
	}
	return false
}

func (p EngineSelectionPolicy) dictationRank(id string) int {
	rank := slices.Index(p.DictationPerformanceOrder, id)
	if rank < 0 {
		return len(p.DictationPerformanceOrder)
	}
	return rank
}

func (p EngineSelectionPolicy) recognitionQualityRank(id string) int {
	rank := slices.Index(p.RecognitionQualityOrder, id)
	if rank < 0 {
		return len(p.RecognitionQualityOrder)
	}
	return rank
}

// ResolveEngineID is the compact seam used by pipeline components that need
// only the selected id. It replaces positional defaults.
func (r *EngineRegistry) ResolveEngineID(available func(string) bool) string {
	resolution, err := r.Resolve(available)
	if err != nil {
		return ""
	}
	return resolution.Selected
}

func (r *EngineRegistry) Validate() error {
	if len(r.manifest.Engines) == 0 {
		return fmt.Errorf("manifest must declare at least one engine")
	}
	for _, signal := range append(append([]string{}, r.manifest.SelectionPolicy.HardFilters...), r.manifest.SelectionPolicy.RankedPreferences...) {
		if _, ok := knownSelectionSignals[signal]; !ok {
			return fmt.Errorf("selectionPolicy: unknown signal %q", signal)
		}
	}
	for _, tie := range r.manifest.SelectionPolicy.TiebreakRank {
		if tie != "manifest_order" {
			return fmt.Errorf("selectionPolicy: unknown tiebreak %q", tie)
		}
	}
	if r.manifest.SelectionPolicy.ProbeTTLSeconds < 0 {
		return fmt.Errorf("selectionPolicy.probeTtlSeconds must not be negative")
	}
	seen := make(map[string]struct{}, len(r.manifest.Engines))
	for _, e := range r.manifest.Engines {
		if e.ID == "" {
			return fmt.Errorf("engine has empty id")
		}
		if _, dup := seen[e.ID]; dup {
			return fmt.Errorf("duplicate engine id %q", e.ID)
		}
		seen[e.ID] = struct{}{}
		switch e.Kind {
		case EngineKindLocalResource:
			if e.Resource == "" {
				return fmt.Errorf("engine %q: kind=local_resource requires a resource", e.ID)
			}
		case EngineKindBYOKAPI, KindVrooliHosted:
			if e.AttachOnly {
				return fmt.Errorf("engine %q: attachOnly is only valid for kind=local_resource", e.ID)
			}
		default:
			return fmt.Errorf("engine %q: unknown kind %q", e.ID, e.Kind)
		}
		if len(e.AutoPlacementModes) != 0 && (e.Kind != EngineKindLocalResource || e.AttachOnly) {
			return fmt.Errorf("engine %q: autoPlacementModes requires a managed local resource", e.ID)
		}
		if len(e.Strategies) == 0 {
			return fmt.Errorf("engine %q: must declare at least one strategy", e.ID)
		}
		for _, s := range e.Strategies {
			if _, ok := knownStrategies[s]; !ok {
				return fmt.Errorf("engine %q: unknown strategy %q", e.ID, s)
			}
		}
		// A native-streaming engine is only eligible for passthrough — its
		// stream is decoded server-side by the provider, not chunked by us.
		if e.Provides.NativeStreaming {
			for _, s := range e.Strategies {
				if s != "passthrough" {
					return fmt.Errorf("engine %q declares nativeStreaming but lists non-passthrough strategy %q", e.ID, s)
				}
			}
		}
	}
	if err := r.validateDictationPerformanceOrder(); err != nil {
		return err
	}
	if err := r.validateRecognitionQualityOrder(); err != nil {
		return err
	}
	si := r.manifest.SpeakerIsolation
	if si.Active == "" {
		return fmt.Errorf("speakerIsolation.active must be set")
	}
	if _, ok := si.Methods[si.Active]; !ok {
		return fmt.Errorf("speakerIsolation.active %q is not in methods", si.Active)
	}
	return nil
}

func (r *EngineRegistry) validateRecognitionQualityOrder() error {
	policy := r.manifest.SelectionPolicy
	if slices.Contains(policy.RankedPreferences, "recognition_quality") != (len(policy.RecognitionQualityOrder) > 0) {
		return fmt.Errorf("selectionPolicy: recognition_quality requires a nonempty recognitionQualityOrder and vice versa")
	}
	seen := make(map[string]struct{}, len(policy.RecognitionQualityOrder))
	for _, id := range policy.RecognitionQualityOrder {
		engine, known := r.Engine(id)
		if !known || engine.Kind != EngineKindLocalResource {
			return fmt.Errorf("selectionPolicy.recognitionQualityOrder: %q must name a local resource engine", id)
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("selectionPolicy.recognitionQualityOrder: duplicate engine %q", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}

func (r *EngineRegistry) validateDictationPerformanceOrder() error {
	policy := r.manifest.SelectionPolicy
	if slices.Contains(policy.RankedPreferences, "dictation_performance") != (len(policy.DictationPerformanceOrder) > 0) {
		return fmt.Errorf("selectionPolicy: dictation_performance requires a nonempty dictationPerformanceOrder and vice versa")
	}
	seen := make(map[string]struct{}, len(policy.DictationPerformanceOrder))
	for _, id := range policy.DictationPerformanceOrder {
		engine, known := r.Engine(id)
		if !known || !engine.Provides.NativeStreaming || engine.Kind != EngineKindLocalResource {
			return fmt.Errorf("selectionPolicy.dictationPerformanceOrder: %q must name a local native streaming engine", id)
		}
		if _, duplicate := seen[id]; duplicate {
			return fmt.Errorf("selectionPolicy.dictationPerformanceOrder: duplicate engine %q", id)
		}
		seen[id] = struct{}{}
	}
	return nil
}
