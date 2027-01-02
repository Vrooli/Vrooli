// Package models loads the embedded model catalog, validates imports,
// and selects runnable models using host, rights and local evidence.
//
// The seed owns operation defaults. Valid imports can participate in selection
// and explicit overrides. Local candidates must satisfy the declared RAM floor,
// including forced CPU runs. An installed model also needs its own current
// artifact, build and smoke evidence before execution.
//
// See docs/reference/model-registry.md for the catalog and its license gates.
package models

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"image-tools/internal/capability"
	"image-tools/internal/evidence"
)

//go:embed registry.seed.json
var seedBytes []byte

// GateKind says what a blocklist entry restricts.
type GateKind string

const (
	// GateLicense restricts only the uses a license leaves out (monetized,
	// hosted-for-others, redistributed). Normal local use is never gated by a
	// license (operator stance 2026-11-21), so a catalog row may carry a
	// license-gated model; its rights facts must then agree with the gate so the
	// shared rights evaluator refuses the gated uses.
	GateLicense GateKind = "license"
	// GateExclusion keeps a model out of the catalog entirely, for a safety,
	// technical or hardware-fit reason that holds regardless of license.
	GateExclusion GateKind = "exclusion"
)

// ExclusionKind is the non-license reason behind a GateExclusion entry.
type ExclusionKind string

const (
	ExclusionSafety      ExclusionKind = "safety"
	ExclusionTechnical   ExclusionKind = "technical"
	ExclusionHardwareFit ExclusionKind = "hardware_fit"
)

var exclusionKinds = map[ExclusionKind]bool{ExclusionSafety: true, ExclusionTechnical: true, ExclusionHardwareFit: true}

// licenseGatedUses are the rights uses a license gate may restrict: every use
// the shared evaluator keeps license-bound. Normal local inference is absent on
// purpose; a gate listing it is rejected at parse time.
var licenseGatedUses = map[string]bool{
	RightsUseMonetizedUse:        true,
	RightsUseHostedInference:     true,
	RightsUseRedistributeWeights: true,
	"redistribute_derivative":    true,
	"distribute_runtime":         true,
}

// BlocklistEntry records a model that is restricted, with the reason. A
// GateLicense entry is a monetization/redistribution gate, not a normal-use
// exclusion; a GateExclusion entry is a real block.
type BlocklistEntry struct {
	ID         string   `json:"id"`
	Operations []string `json:"operations"`
	License    string   `json:"license"`
	Reason     string   `json:"reason"`
	Gate       GateKind `json:"gate"`
	// GatedUses lists the rights uses the license refuses (license gates only).
	GatedUses []string `json:"gated_uses,omitempty"`
	// ExclusionKind names why an exclusion holds (exclusion gates only).
	ExclusionKind                   ExclusionKind `json:"exclusion_kind,omitempty"`
	ExportingONNXRemovesRestriction bool          `json:"exporting_onnx_removes_restriction"`
}

// IsExclusion reports whether the entry keeps its model out of the catalog.
func (b BlocklistEntry) IsExclusion() bool { return b.Gate == GateExclusion }

func (b BlocklistEntry) validate() error {
	if strings.TrimSpace(b.Reason) == "" {
		return fmt.Errorf("blocklist entry %q has no reason", b.ID)
	}
	switch b.Gate {
	case GateLicense:
		if len(b.GatedUses) == 0 {
			return fmt.Errorf("license gate %q lists no gated_uses", b.ID)
		}
		for _, use := range b.GatedUses {
			if !licenseGatedUses[use] {
				return fmt.Errorf("license gate %q lists %q: a license gate restricts only monetized, hosted or redistributed use, never normal local inference", b.ID, use)
			}
		}
		if b.ExclusionKind != "" {
			return fmt.Errorf("license gate %q must not set exclusion_kind", b.ID)
		}
	case GateExclusion:
		if !exclusionKinds[b.ExclusionKind] {
			return fmt.Errorf("exclusion %q needs exclusion_kind safety, technical or hardware_fit (got %q); a license-only reason is a license gate", b.ID, b.ExclusionKind)
		}
		if len(b.GatedUses) != 0 {
			return fmt.Errorf("exclusion %q must not list gated_uses", b.ID)
		}
	default:
		return fmt.Errorf("blocklist entry %q has gate %q, want license or exclusion", b.ID, b.Gate)
	}
	return nil
}

// licenseGateAgrees reports whether a catalog row carrying a license-gated
// model has rights facts that keep the gated uses refused: it must not claim
// commercial use, and its shared rights record must not be unrestricted.
func licenseGateAgrees(m Model) error {
	if m.CapabilityLabels.CommercialUse == CommercialUseYes {
		return fmt.Errorf("model %q is license-gated but labelled commercial_use=yes", m.ID)
	}
	var facts struct {
		Classification string `json:"classification"`
	}
	if len(m.Rights) == 0 {
		return fmt.Errorf("model %q is license-gated but carries no rights record for the shared evaluator", m.ID)
	}
	if err := json.Unmarshal(m.Rights, &facts); err != nil {
		return fmt.Errorf("model %q rights record: %w", m.ID, err)
	}
	if facts.Classification == "" || facts.Classification == "unrestricted" {
		return fmt.Errorf("model %q is license-gated but its rights classification is %q, which would grant the gated uses", m.ID, facts.Classification)
	}
	return nil
}

// seedFile mirrors the on-disk registry.seed.json top-level shape. Operation
// membership is declared by the capability manifests; the model registry reads
// that set and validates every model operation against it.
type seedFile struct {
	SchemaVersion string           `json:"schema_version"`
	Models        []Model          `json:"models"`
	Blocklist     []BlocklistEntry `json:"blocklist"`
}

// Registry is the validated, indexed view of the model catalog.
type Registry struct {
	Evidence      *evidence.Store
	Installed     func(context.Context, string) bool
	schemaVersion string
	models        []Model
	byID          map[string]Model
	byOperation   map[string][]Model // op -> models serving it (seed order)
	defaultFor    map[string]string  // op -> default model id
	vocab         map[string]struct{}
	vocabOrder    []string
	blocklist     []BlocklistEntry
	blockByID     map[string]BlocklistEntry
}

// Load parses and validates the embedded seed catalog. It additionally asserts
// the seed-integrity invariants (restrictive licenses carry notes, ComfyUI
// optional, every op has a default, exclusions disjoint from the catalog,
// license-gated rows' rights agree with their gate) so a bad edit to the seed
// fails loud at boot rather than silently shipping a non-compliant model.
func Load() (*Registry, error) {
	r, err := Parse(seedBytes)
	if err != nil {
		return nil, err
	}
	if err := r.validateSeedInvariants(); err != nil {
		return nil, fmt.Errorf("registry seed invariant: %w", err)
	}
	return r, nil
}

// Parse builds a Registry from raw JSON, enforcing structural validity (the
// rules a usable, well-formed catalog must satisfy regardless of whether it is
// the bundled seed or a user/custom overlay). Malformed entries are rejected.
func Parse(data []byte) (*Registry, error) {
	var sf seedFile
	// Unknown top-level keys in the seed (field_reference, checksum_policy,
	// notes, …) are documentation-only and intentionally ignored.
	if err := json.Unmarshal(data, &sf); err != nil {
		return nil, fmt.Errorf("decode registry: %w", err)
	}
	if sf.SchemaVersion == "" {
		return nil, fmt.Errorf("missing schema_version")
	}
	if len(sf.Models) == 0 {
		return nil, fmt.Errorf("registry has no models")
	}

	// The operation vocabulary is the capability manifest set; the registry reads
	// it rather than carrying its own copy. Per-model operations[] are validated
	// against it below.
	vocabOrder := capability.VocabularyNames()
	r := &Registry{
		schemaVersion: sf.SchemaVersion,
		byID:          make(map[string]Model, len(sf.Models)),
		byOperation:   make(map[string][]Model),
		defaultFor:    make(map[string]string),
		vocab:         make(map[string]struct{}, len(vocabOrder)),
		vocabOrder:    vocabOrder,
		blockByID:     make(map[string]BlocklistEntry, len(sf.Blocklist)),
	}
	for _, op := range vocabOrder {
		r.vocab[op] = struct{}{}
	}

	if err := r.indexBlocklist(sf.Blocklist); err != nil {
		return nil, err
	}
	for _, m := range sf.Models {
		if err := r.addSeedModel(m); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *Registry) indexBlocklist(entries []BlocklistEntry) error {
	for _, b := range entries {
		if b.ID == "" {
			return fmt.Errorf("blocklist entry with empty id")
		}
		if _, dup := r.blockByID[b.ID]; dup {
			return fmt.Errorf("duplicate blocklist id %q", b.ID)
		}
		if err := b.validate(); err != nil {
			return err
		}
		r.blocklist = append(r.blocklist, b)
		r.blockByID[b.ID] = b
	}
	return nil
}

func (r *Registry) addSeedModel(m Model) error {
	if m.CapabilityLabels.CommercialUse == "" && hasRightsRecord(m) {
		m.CapabilityLabels.CommercialUse = SeedCommercialUse(m.Rights)
		if gate, ok := r.Gate(m.ID); ok && slices.Contains(gate.GatedUses, RightsUseMonetizedUse) && m.CapabilityLabels.CommercialUse == CommercialUseConditional {
			m.CapabilityLabels.CommercialUse = CommercialUseNo
		}
	}
	if err := r.validateModel(m); err != nil {
		return fmt.Errorf("model %q: %w", m.ID, err)
	}
	if _, dup := r.byID[m.ID]; dup {
		return fmt.Errorf("duplicate model id %q", m.ID)
	}
	for _, op := range m.DefaultFor {
		if existing, ok := r.defaultFor[op]; ok {
			return fmt.Errorf("operation %q has two defaults: %q and %q", op, existing, m.ID)
		}
		r.defaultFor[op] = m.ID
	}

	r.index(m)
	return nil
}

// Index only proven, offerable techniques. Imported and seed models
// use exactly the same operation map for discovery and selection.
func (r *Registry) index(m Model) {
	r.models = append(r.models, m)
	r.byID[m.ID] = m
	for _, eo := range m.EffectiveOps() {
		if eo.Offerable() {
			r.byOperation[eo.Op] = append(r.byOperation[eo.Op], m)
		}
	}
}

// WithCustom merges imports without changing the receiver or the default
// for any operation. Immutable seed facts stay shared between requests.
func (r *Registry) WithCustom(customs []Model) (*Registry, error) {
	if len(customs) == 0 {
		return r, nil
	}

	clone := *r
	clone.models = slices.Clone(r.models)
	clone.byID = maps.Clone(r.byID)
	clone.byOperation = maps.Clone(r.byOperation)
	for op, ms := range clone.byOperation {
		clone.byOperation[op] = slices.Clip(ms)
	}
	for _, m := range customs {
		if err := clone.validateModel(m); err != nil {
			return nil, fmt.Errorf("custom model %q: %w", m.ID, err)
		}
		if _, dup := clone.byID[m.ID]; dup {
			return nil, fmt.Errorf("custom model %q collides with an existing model id", m.ID)
		}

		// Both DefaultFor and selection tie-breakers belong to the seed.
		m.DefaultFor = nil
		clone.index(m)
	}
	return &clone, nil
}

// SchemaVersion returns the catalog schema version.
func (r *Registry) SchemaVersion() string { return r.schemaVersion }

// Models returns all catalog entries in seed order.
func (r *Registry) Models() []Model { return append([]Model(nil), r.models...) }

// ByID returns the model with the given id.
func (r *Registry) ByID(id string) (Model, bool) {
	m, ok := r.byID[id]
	return m, ok
}

// ForOperation returns every model serving op, in seed order.
func (r *Registry) ForOperation(op string) []Model {
	return append([]Model(nil), r.byOperation[op]...)
}

// OpCandidate pairs a model with how it would serve a requested operation: its
// EffectiveOp carries the native|derived support, the technique, the caveat, and
// whether a derived technique is proven (Ready). Unlike ForOperation (which lists
// only OFFERABLE models — native or proven-derived), OpCandidates includes models
// that could serve the op via an UNPROVEN derivation, so the picker can show
// "inpaint ⚠ via workflow (unproven)" instead of the model disappearing.
type OpCandidate struct {
	Model     Model
	Effective EffectiveOp
}

// OpCandidates returns every model whose effective op set contains op — native
// OR architecture-derived, proven or not — in seed order, each tagged with its
// EffectiveOp. This is the picker's full menu; the handler styles each by support
// + Ready. ForOperation stays the offerable-only set the engine/selector use.
func (r *Registry) OpCandidates(op string) []OpCandidate {
	var out []OpCandidate
	for _, m := range r.models {
		for _, eo := range m.EffectiveOps() {
			if eo.Op == op {
				out = append(out, OpCandidate{Model: m, Effective: eo})
				break
			}
		}
	}
	return out
}

// DefaultFor returns the seeded default model for op.
func (r *Registry) DefaultFor(op string) (Model, bool) {
	id, ok := r.defaultFor[op]
	if !ok {
		return Model{}, false
	}
	return r.byID[id], true
}

// IsOperation reports whether op is a known operation.
func (r *Registry) IsOperation(op string) bool {
	_, ok := r.vocab[op]
	return ok
}

// Operations returns the operation vocabulary in declaration order.
func (r *Registry) Operations() []string { return append([]string(nil), r.vocabOrder...) }

// Blocklist returns every gate: license gates (monetized, hosted and
// redistributed use only) and real exclusions.
func (r *Registry) Blocklist() []BlocklistEntry { return append([]BlocklistEntry(nil), r.blocklist...) }

// Gate returns the blocklist entry for id, whichever kind it is.
func (r *Registry) Gate(id string) (BlocklistEntry, bool) {
	b, ok := r.blockByID[id]
	return b, ok
}

// SortedOperations returns the operations that have at least one model, sorted.
func (r *Registry) SortedOperations() []string {
	ops := make([]string, 0, len(r.byOperation))
	for op := range r.byOperation {
		ops = append(ops, op)
	}
	sort.Strings(ops)
	return ops
}
