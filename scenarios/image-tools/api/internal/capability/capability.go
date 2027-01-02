// Package capability reads the one tool list. Every caller projects the same
// ports, controls, runner and decisions from manifests.seed.json.
package capability

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"image-tools/internal/paramschema"
)

// Family is the application axis: what the user is trying to achieve. It is
// presentation/discovery only and must never decide execution ownership.
type Family string

const (
	FamilyGenerate Family = "generate"
	FamilyEdit     Family = "edit"
	FamilyEnhance  Family = "enhance"
	FamilyRestore  Family = "restore"
	FamilyExtract  Family = "extract"
	FamilyCompose  Family = "compose"
)

func (f Family) valid() bool {
	switch f {
	case FamilyGenerate, FamilyEdit, FamilyEnhance, FamilyRestore, FamilyExtract, FamilyCompose:
		return true
	default:
		return false
	}
}

// ValidFamily reports whether s names an application family. Discovery filters
// reject an unknown value rather than returning an empty catalog.
func ValidFamily(s string) bool { return Family(s).valid() }

// Mechanism is what actually executes the operation.
type Mechanism string

const (
	// MechanismCompute is closed-form code over pixels/bytes; no learned weights.
	MechanismCompute Mechanism = "compute"
	// MechanismInfer is learned weights on a runtime.
	MechanismInfer Mechanism = "infer"
	// MechanismFetch is a remote, credential-gated capability.
	MechanismFetch Mechanism = "fetch"
)

func (m Mechanism) valid() bool {
	switch m {
	case MechanismCompute, MechanismInfer, MechanismFetch:
		return true
	default:
		return false
	}
}

// ConsentWeight is how much an operation can change who a person is. It is
// policy input, never an availability gate.
type ConsentWeight string

const (
	ConsentWeightNone ConsentWeight = "none"
	ConsentWeightLow  ConsentWeight = "low"
	ConsentWeightHigh ConsentWeight = "high"
)

func (w ConsentWeight) valid() bool {
	switch w {
	case ConsentWeightNone, ConsentWeightLow, ConsentWeightHigh:
		return true
	default:
		return false
	}
}

// ReferencePort is the input name that marks an image port as a reference image
// (the source face of face_swap) rather than the image being edited. The AI
// engine, the REST edge and the CLI generator all key on it, so the name lives
// once, here.
const ReferencePort = "reference"

// PortSpec is one typed input or output. Kind is one of image / mask / text /
// data / audio / video / mesh (see docs/concepts/COMPOSITION.md).
type PortSpec struct {
	Description string `json:"description,omitempty"`
	Name        string `json:"name,omitempty"`
	Kind        string `json:"kind"`
	Required    bool   `json:"required"`
}

// IO declares the operation's ports for composition and validation.
type IO struct {
	Inputs []PortSpec `json:"inputs"`
	Output PortSpec   `json:"output"`
}

// Requires is the environment requirement class. The fields are independent
// facts, not a single enum, because an operation can need a process and weights
// (diffusers) or a process only (tesseract).
type Requires struct {
	Process bool `json:"process"`
	Weights bool `json:"weights"`
	Network bool `json:"network"`
}

// Engine selects a runnable owner. Retired tools live outside the public list.
type Engine string

const (
	// EngineAI is the durable model-backed job lane (internal/ai).
	EngineAI Engine = "ai"
	// EngineAnalysis is the structured image→data service (internal/analysis).
	EngineAnalysis Engine = "analysis"
	// EngineCompute is the in-process deterministic table (internal/ops).
	EngineCompute Engine = "compute"
	// EngineVideo is the local temporal media job lane.
	EngineVideo Engine = "video"
)

func (e Engine) valid() bool {
	switch e {
	case EngineAI, EngineAnalysis, EngineCompute, EngineVideo:
		return true
	default:
		return false
	}
}

// Runs reports whether the engine has a runner for the operation.
func (e Engine) Runs() bool { return e.valid() }

// CLISpec preserves existing names. Compute commands default to hyphenated
// verbs. Model flags resolve to controls or shared arguments.
type CLISpec struct {
	Group   string    `json:"group"`
	Verb    string    `json:"verb"`
	Flags   []string  `json:"flags,omitempty"`
	Options []flagArg `json:"options,omitempty"`
}

// Manifest is one capability record.
type Manifest struct {
	ColourGuard bool `json:"colour_guard,omitempty"`
	KeepFrame   bool `json:"keep_frame,omitempty"`
	CardFields
	Cloud       string       `json:"cloud,omitempty"`
	Layered     bool         `json:"layered,omitempty"`
	Techniques  []Technique  `json:"techniques,omitempty"`
	Suggestions []Suggestion `json:"suggestions,omitempty"`
	// ModelOperation names a raster capability whose installed models this operation reuses.
	ModelOperation string        `json:"model_operation,omitempty"`
	ID             string        `json:"id"`
	Engine         Engine        `json:"engine"`
	Summary        string        `json:"summary"`
	Family         Family        `json:"family"`
	Mechanism      Mechanism     `json:"mechanism"`
	IO             IO            `json:"io"`
	Requires       Requires      `json:"requires"`
	Backends       []string      `json:"backends"`
	ConsentWeight  ConsentWeight `json:"consent_weight"`
	// ParamsSchema is the operation's parameter contract (JSON Schema, validated
	// by internal/paramschema). It replaces adding a typed AIParams sub-message
	// for every new operation.
	ParamsSchema json.RawMessage `json:"params_schema,omitempty"`
	CLI          *CLISpec        `json:"cli,omitempty"`
	// Extent declares how much of a person the operation can transfer, as an
	// ordered set of independent stages and the presets composed from them. See
	// ExtentSpec.
	Extent *ExtentSpec `json:"extent,omitempty"`
	// Preset declares that this operation is a named way of running another one,
	// with a default model and a standing adapter stack. See PresetSpec.
	Preset *PresetSpec `json:"preset,omitempty"`
}

// seedDoc is the on-disk shape of manifests.seed.json.
type seedDoc struct {
	AICommon          []flagArg              `json:"ai_common"`
	AIArguments       map[string]flagArg     `json:"ai_arguments"`
	LayerArguments    []flagArg              `json:"layer_arguments"`
	Groups            map[string]string      `json:"groups"`
	Retired           map[string]string      `json:"retired"`
	JoinsNothing      map[string]string      `json:"joins_nothing"`
	RetiredTechniques map[string][]Technique `json:"retired_techniques"`
	SchemaVersion     string                 `json:"schema_version"`
	Manifests         []Manifest             `json:"manifests"`
}

//go:embed manifests.seed.json
var seedBytes []byte

// Registry is the validated manifest set.
type Registry struct {
	doc       seedDoc
	compute   map[string]string
	providers map[string][]binding
	byID      map[string]Manifest
	schemas   map[string]*paramschema.Schema
	settings  map[string]*paramschema.Schema
}

// Load parses and validates the embedded manifest seed. It never reads the
// filesystem at runtime; the seed ships in the binary.
func Load() (*Registry, error) { return load(seedBytes) }

func load(raw []byte) (*Registry, error) {
	var doc seedDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("capability: parse manifests: %w", err)
	}
	if doc.SchemaVersion == "" {
		return nil, fmt.Errorf("capability: manifests.seed.json has no schema_version")
	}
	r := &Registry{doc: doc, compute: attachmentFields(),
		byID:     make(map[string]Manifest, len(doc.Manifests)),
		schemas:  make(map[string]*paramschema.Schema, len(doc.Manifests)),
		settings: make(map[string]*paramschema.Schema, len(doc.Manifests)),
	}
	if len(doc.Manifests) == 0 {
		return nil, fmt.Errorf("capability: manifest set is empty")
	}
	verbs := map[string]bool{}
	for i := range r.doc.Manifests {
		m := &r.doc.Manifests[i]
		m.applyDefaults()
		if err := r.register(*m, verbs); err != nil {
			return nil, fmt.Errorf("capability: %q: %w", m.ID, err)
		}
	}
	// Resolve cross-operation references only after every target is registered.
	for _, m := range r.doc.Manifests {
		if err := r.checkReferences(m); err != nil {
			return nil, fmt.Errorf("capability: %q: %w", m.ID, err)
		}
	}
	if err := r.bindTechniques(); err != nil {
		return nil, err
	}
	return r, nil
}

// applyDefaults fills the facts a manifest's engine already implies. A
// deterministic operation is compute by definition, runs in this process, needs
// no backend and no environment requirement, and cannot alter who a person is —
// so a deterministic record declares only what is specific to it. The zero values
// are the correct ones for every deterministic field; only the mechanism and the
// consent weight need to be made explicit for downstream readers.
//
// The model-backed registry keeps every field explicit: its operations differ in
// every one of them, and the consent weight is the input to a host-policy
// decision that must never be guessed.
func (m *Manifest) applyDefaults() {
	if m.CLI == nil {
		group := string(m.Engine)
		if m.Engine == EngineCompute {
			group = "ops"
		}
		if m.Engine == EngineAnalysis {
			group = "analyze"
		}
		m.CLI = &CLISpec{Group: group, Verb: strings.ReplaceAll(m.ID, "_", "-")}
	}

	if m.Engine != EngineCompute {
		return
	}
	if m.Mechanism == "" {
		m.Mechanism = MechanismCompute
	}
	if m.ConsentWeight == "" {
		m.ConsentWeight = ConsentWeightNone
	}
	// An in-process operation edits one image and produces one image. That is what
	// most tools need. Descriptions that read metadata, transform vectors, or
	// take other images declare their ports explicitly.
	if len(m.IO.Inputs) == 0 && m.IO.Output.Kind == "" {
		m.IO = IO{
			Inputs: []PortSpec{{Name: "image", Kind: "image", Required: true}},
			Output: PortSpec{Kind: "image"},
		}
	}
}

func (r *Registry) register(m Manifest, verbs map[string]bool) error {
	if r.Has(m.ID) {
		return fmt.Errorf("duplicate manifest")
	}
	if err := r.checkExecution(m); err != nil {
		return err
	}
	if err := m.IO.checkPorts(); err != nil {
		return err
	}
	if err := m.CLI.register(verbs); err != nil {
		return err
	}
	if len(m.ParamsSchema) > 0 {
		schema, err := paramschema.Compile(m.ParamsSchema)
		if err != nil {
			return fmt.Errorf("params_schema: %w", err)
		}
		r.schemas[m.ID] = schema
	}
	if err := r.validateCard(m); err != nil {
		return err
	}
	if err := validateExtent(m.ID, r.schemas[m.ID], m.Extent); err != nil {
		return err
	}
	r.byID[m.ID] = m
	return nil
}

func (r *Registry) checkExecution(m Manifest) error {
	if !m.Engine.valid() {
		return fmt.Errorf("invalid engine %q", m.Engine)
	}
	if !m.Family.valid() {
		return fmt.Errorf("invalid family %q", m.Family)
	}
	if !m.Mechanism.valid() {
		return fmt.Errorf("invalid mechanism %q", m.Mechanism)
	}
	// Consent defaults only for in-process tools. Model operations must
	// declare the weight explicitly, including when it is none.
	if !m.ConsentWeight.valid() {
		return fmt.Errorf("missing or invalid consent_weight %q", m.ConsentWeight)
	}
	if m.Engine == EngineCompute {
		return r.bindCompute(m)
	}
	if m.Requires.Weights && len(m.Backends) == 0 {
		return fmt.Errorf("weights require a backend")
	}
	return nil
}

func (c CLISpec) register(verbs map[string]bool) error {
	if missing(c.Group, c.Verb) {
		return fmt.Errorf("incomplete cli spec")
	}
	if err := validateVerb(c.Verb); err != nil {
		return err
	}
	key := c.Group + " " + c.Verb
	if verbs[key] {
		return fmt.Errorf("duplicate cli command %q", key)
	}
	verbs[key] = true
	seen := map[string]bool{}
	for _, f := range c.Flags {
		if f == "" || seen[f] {
			return fmt.Errorf("empty or repeated cli flag %q", f)
		}
		seen[f] = true
	}
	return nil
}

func (r *Registry) checkReferences(m Manifest) error {
	if m.ModelOperation != "" {
		source := r.byID[m.ModelOperation]
		if m.Engine != EngineVideo || source.Mechanism != MechanismInfer || !slices.Contains([]Engine{EngineAI, EngineAnalysis}, source.Engine) {
			return fmt.Errorf("must reference a raster inference operation")
		}
	}
	if m.Preset != nil {
		return r.validatePreset(m)
	}
	return nil
}

// Vocabulary returns the non-compute operations in seed order. It is a view of
// the manifest set for consumers that need this subset.
func (r *Registry) Vocabulary() []Manifest {
	out := make([]Manifest, 0, len(r.doc.Manifests))
	for _, m := range r.doc.Manifests {
		if m.Engine != EngineCompute {
			out = append(out, m)
		}
	}
	return out
}

// VocabularyNames returns the non-compute operation ids in seed order.
func (r *Registry) VocabularyNames() []string {
	out := make([]string, 0, len(r.doc.Manifests))
	for _, m := range r.doc.Manifests {
		if m.Engine != EngineCompute {
			out = append(out, m.ID)
		}
	}
	return out
}

// ByEngine returns the manifests an engine serves, in seed order.
func (r *Registry) ByEngine(engine Engine) []Manifest {
	out := make([]Manifest, 0, len(r.doc.Manifests))
	for _, m := range r.doc.Manifests {
		if m.Engine == engine {
			out = append(out, m)
		}
	}
	return out
}

// Has reports whether the operation is declared by any manifest.
func (r *Registry) Has(id string) bool {
	_, ok := r.byID[id]
	return ok
}

// Runs reports whether the operation has an engine that can execute it.
func (r *Registry) Runs(id string) bool {
	m, ok := r.byID[id]
	return ok && m.Engine.Runs()
}

// Vocabulary returns the default registry's non-compute manifests.
func Vocabulary() []Manifest { return registry.Vocabulary() }

// VocabularyNames returns the default registry's vocabulary ids.
func VocabularyNames() []string { return registry.VocabularyNames() }

// ByEngine returns the default registry's manifests for one engine.
func ByEngine(engine Engine) []Manifest { return registry.ByEngine(engine) }

// Has reports whether the default registry declares the operation.
func Has(id string) bool { return registry.Has(id) }

func (r *Registry) All() []Manifest { return append([]Manifest(nil), r.doc.Manifests...) }

// Names returns every manifest id in seed order.
func (r *Registry) Names() []string {
	out := make([]string, len(r.doc.Manifests))
	for i, m := range r.doc.Manifests {
		out[i] = m.ID
	}
	return out
}

// Get returns the manifest and whether it exists.
func (r *Registry) Get(id string) (Manifest, bool) {
	m, ok := r.byID[id]
	return m, ok
}

// ConsentWeight returns the declared weight, defaulting to none for an unknown op.
func (r *Registry) ConsentWeight(id string) ConsentWeight {
	if m, ok := r.byID[id]; ok {
		return m.ConsentWeight
	}
	return ConsentWeightNone
}

// Weights returns a fresh copy of the id→weight map.
func (r *Registry) Weights() map[string]ConsentWeight {
	out := make(map[string]ConsentWeight, len(r.doc.Manifests))
	for _, m := range r.doc.Manifests {
		out[m.ID] = m.ConsentWeight
	}
	return out
}

// SchemaVersion returns the seed schema version.
func (r *Registry) SchemaVersion() string { return r.doc.SchemaVersion }

// SortedNames returns the manifest ids sorted, for deterministic reporting.
func (r *Registry) SortedNames() []string {
	out := r.Names()
	sort.Strings(out)
	return out
}

// registry is the process-wide validated set. A bad seed fails at package init
// (the same failure model as the manifest loader), so a malformed manifest
// cannot reach a running server.
var registry = func() *Registry {
	r, err := Load()
	if err != nil {
		panic(err)
	}
	return r
}()

// Default returns the process-wide manifest registry.
func Default() *Registry { return registry }

// All returns every manifest from the default registry.
func All() []Manifest { return registry.All() }

// Names returns every manifest id from the default registry.
func Names() []string { return registry.Names() }

// Get returns a manifest from the default registry.
func Get(id string) (Manifest, bool) { return registry.Get(id) }

// ConsentWeightFor returns the declared consent weight for an operation,
// defaulting to none for an unknown op.
func ConsentWeightFor(id string) ConsentWeight { return registry.ConsentWeight(id) }

// Weights returns a fresh id→weight copy from the default registry.
func Weights() map[string]ConsentWeight { return registry.Weights() }

// validateVerb enforces the kebab-case CLI verb shape.
func validateVerb(verb string) error {
	if strings.HasPrefix(verb, "-") || strings.HasSuffix(verb, "-") {
		return fmt.Errorf("cli verb %q must not start or end with a hyphen", verb)
	}
	for _, r := range verb {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
			return fmt.Errorf("cli verb %q must be kebab-case [a-z0-9-]", verb)
		}
	}
	return nil
}

// ParamsSchema returns the compiled parameter schema for an operation, if any.
func (r *Registry) ParamsSchema(id string) (*paramschema.Schema, bool) {
	s, ok := r.schemas[id]
	return s, ok
}

// ValidateOpParams validates operation-specific parameters against the operation's
// declared schema. When the operation declares no schema, any non-empty values are
// rejected — an operation must opt in to extra parameters explicitly rather than
// accepting silently-ignored input.
func (r *Registry) ValidateOpParams(id string, values map[string]any) error {
	s, ok := r.schemas[id]
	if !ok {
		if len(values) > 0 {
			return fmt.Errorf("operation %q does not accept op_params", id)
		}
		return nil
	}
	if err := s.Validate(values); err != nil {
		return fmt.Errorf("operation %q op_params: %w", id, err)
	}
	return nil
}

// ValidateOpParams validates against the default registry.
func ValidateOpParams(id string, values map[string]any) error {
	return registry.ValidateOpParams(id, values)
}

// ParamsSchemaFor returns the compiled schema from the default registry.
func ParamsSchemaFor(id string) (*paramschema.Schema, bool) { return registry.ParamsSchema(id) }

// ValidateSettings checks the published JSON schema before an agent call can
// ingest any files. Inference backends still validate model options and
// cross-field constraints after the request has been bound.
func (r *Registry) ValidateSettings(id string, values map[string]any) error {
	schema, ok := r.settings[id]
	if !ok {
		return fmt.Errorf("unknown tool %q", id)
	}
	return schema.Validate(values)
}
