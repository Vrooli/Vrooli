package prose

import (
	"encoding/json"
	"time"

	"github.com/vrooli/textmetrics"
)

type Style struct {
	Key              string             `json:"key"`
	Version          int                `json:"version"`
	Parent           string             `json:"parent,omitempty"`
	Exemplars        []string           `json:"exemplars,omitempty"`
	Directives       []string           `json:"directives,omitempty"`
	AntiPatterns     []string           `json:"anti_patterns,omitempty"`
	Lexicon          []string           `json:"lexicon,omitempty"`
	Targets          map[string]float64 `json:"targets,omitempty"`
	TargetDirections map[string]string  `json:"target_directions,omitempty"`
	AxisDefaults     map[string]string  `json:"axis_defaults,omitempty"`
	Authority        string             `json:"authority"`
	SourcePath       string             `json:"source_path,omitempty"`
	ContentHash      string             `json:"content_hash,omitempty"`
	Frozen           bool               `json:"frozen"`
	Status           string             `json:"status"`
	CreatedAt        time.Time          `json:"created_at"`
}

type Profile struct {
	Key               string              `json:"key"`
	Version           int                 `json:"version"`
	Parent            string              `json:"parent,omitempty"`
	Mode              string              `json:"mode,omitempty"`
	StyleRefs         []string            `json:"style_refs,omitempty"`
	Sampler           Sampler             `json:"sampler"`
	Constraints       Constraints         `json:"constraints"`
	SelectionPolicy   string              `json:"selection_policy"`
	SelectionParams   map[string]float64  `json:"selection_params,omitempty"`
	MeasurementTiers  []string            `json:"measurement_tiers,omitempty"`
	Budget            Budget              `json:"budget"`
	ContextPolicy     ContextPolicy       `json:"context_policy"`
	OutlineProfileKey string              `json:"outline_profile_key,omitempty"`
	SectionProfileKey string              `json:"section_profile_key,omitempty"`
	AxisSpaceKey      string              `json:"axis_space_key,omitempty"`
	Coherence         CoherenceThresholds `json:"coherence_thresholds,omitempty"`
	Composition       CompositionPolicy   `json:"composition,omitempty"`
	GatewayRole       string              `json:"gateway_role"`
	// Locality is the caller's stance on where inference may run, named in the
	// gateway's Profile vocabulary without the PROFILE_ prefix. The write roles
	// are local-first by catalog order, so a profile that needs frontier prose
	// quality says so here rather than by reordering the catalog for everyone.
	Locality string `json:"locality,omitempty"`
	// PrivacyClass declares the content sensitivity of this profile's channel:
	// PUBLIC, INTERNAL, CONFIDENTIAL, or SECRET. Empty keeps the historical
	// CONFIDENTIAL default. A remote-only profile with CONFIDENTIAL content is
	// still refused by AI Gateway without a per-user consent grant, so a
	// reader-facing channel whose content is safe to send to an approved
	// provider declares INTERNAL here rather than silently weakening the
	// scenario-wide default.
	PrivacyClass string    `json:"privacy_class,omitempty"`
	Authority    string    `json:"authority"`
	SourcePath   string    `json:"source_path,omitempty"`
	ContentHash  string    `json:"content_hash,omitempty"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
}

type Sampler struct {
	Kind              string  `json:"kind"`
	K                 int     `json:"k"`
	Tau               float64 `json:"tau"`
	TemperatureStance string  `json:"temperature_stance"`
	MaxOutputTokens   int     `json:"max_output_tokens"`
}

type Constraints struct {
	MinWords int `json:"min_words,omitempty"`
	MaxWords int `json:"max_words,omitempty"`
	// MaxCodePoints is a caller-supplied Unicode code-point ceiling. It is a
	// generic output bound, not a platform character-count guarantee; platforms
	// may count URLs, grapheme clusters, or media differently.
	MaxCodePoints int     `json:"max_code_points,omitempty"`
	MinGrade      float64 `json:"min_grade,omitempty"`
	MaxGrade      float64 `json:"max_grade,omitempty"`
	// MaxDemonstrativeOpenerRate bounds the share of sentences that begin with a
	// demonstrative (This/That/These/Those). It targets a specific slop tic -- a
	// run of "This ... This ... This ..." sentences that name nothing -- which
	// length, grade and novelty checks all pass. Zero disables it.
	MaxDemonstrativeOpenerRate float64  `json:"max_demonstrative_opener_rate,omitempty"`
	BannedLexicon              []string `json:"banned_lexicon,omitempty"`
	RequiredFormat             string   `json:"required_format,omitempty"`
	// RequireArtifacts refuses generation when the caller supplies no source
	// artifacts. Prose Studio cannot verify caller approval. MinArtifacts
	// controls how many supplied facts a candidate must quote when a
	// claim-grounded profile enables this flag.
	RequireArtifacts bool `json:"require_artifacts,omitempty"`
	// RequireExactClaimPhrases enables a strict claim-only mode: every sentence
	// in a generated candidate must match a supplied supported claim phrase
	// after case, whitespace and terminal-punctuation normalization. It proves
	// phrase membership, not upstream claim truth, freshness or approval.
	RequireExactClaimPhrases bool `json:"require_exact_claim_phrases,omitempty"`
	// MinSectionNovelty is the share of a section's content terms that must not
	// already appear in the section before it. It is the one constraint here
	// that a candidate cannot be judged against on its own: a passage is only
	// redundant relative to something, so it is evaluated against the committed
	// prior text a continuation carries and is skipped where there is none.
	//
	// It exists because the length, grade, and format constraints beside it are
	// all satisfiable by a section that re-argues its predecessor in fresh
	// words, and that is the failure this scenario's own long-form output was
	// measured to have.
	MinSectionNovelty float64 `json:"min_section_novelty,omitempty"`
	// MinArtifacts is how many distinct declared artifacts a passage must
	// quote. It is a policy about how concrete prose has to be, which is why it
	// lives on the profile, while the artifacts themselves arrive on the
	// request: what is available to quote is editorial content the consumer
	// owns, and this scenario decides no brief.
	//
	// Without it, "do not invent implementation details" is satisfiable only by
	// writing nothing specific, and an accuracy rule silently becomes a
	// vagueness rule.
	MinArtifacts int `json:"min_artifacts,omitempty"`
}

type Budget struct {
	MaxOutputTokens int `json:"max_output_tokens"`
	MaxSessionCost  int `json:"max_session_cost_micros"`
}

type ContextPolicy struct {
	FullTextTokenBudget int  `json:"full_text_token_budget"`
	SummarizeBeyond     int  `json:"summarize_beyond"`
	AlwaysFullPrevious  bool `json:"always_full_previous"`
	// DeclaredContextCeiling is a profile-owned worst-case ceiling used by the
	// static feasibility check. It is not a provider context-window fact.
	DeclaredContextCeiling int `json:"declared_context_ceiling,omitempty"`
}

type ResolvedProfile struct {
	Profile         Profile `json:"profile"`
	Styles          []Style `json:"styles"`
	InstructionText string  `json:"instruction_text"`
}

// CPUWorkerReceipt identifies the local worker whose placement and cleanup the gateway verified.
type CPUWorkerReceipt struct {
	Model                string `json:"model"`
	ArtifactDigestSHA256 string `json:"artifact_digest_sha256"`
	ObservedAt           string `json:"observed_at"`
}

type Provenance struct {
	CPUWorker                CPUWorkerReceipt `json:"cpu_worker,omitzero"`
	ProfileVersion           string           `json:"profile_version"`
	Locality                 string           `json:"locality,omitempty"`
	PrivacyClass             string           `json:"privacy_class,omitempty"`
	PrivacySource            string           `json:"privacy_source,omitempty"`
	StyleVersions            []string         `json:"style_versions"`
	Strategy                 string           `json:"strategy"`
	StrategyParameters       Sampler          `json:"strategy_parameters"`
	Provider                 string           `json:"provider"`
	ResolvedModelRef         string           `json:"resolved_model_ref"`
	DeclaredContextWindow    int              `json:"context_window,omitempty"`
	PromptSHA256             string           `json:"prompt_sha256,omitempty"`
	GatewayRole              string           `json:"gateway_role"`
	TemperatureSent          float64          `json:"temperature_sent"`
	TemperatureSupport       string           `json:"temperature_support"`
	MaxOutputTokensEffective int              `json:"max_output_tokens_effective"`
	MaxOutputTokensSource    string           `json:"max_output_tokens_source"`
	InputTokens              int              `json:"input_tokens"`
	OutputTokens             int              `json:"output_tokens"`
	CostMicros               int64            `json:"cost_micros"`
	MachineGenerated         bool             `json:"machine_generated"`
	Disclosure               string           `json:"disclosure"`
	ContextSnapshot          *ContextSnapshot `json:"context_snapshot,omitempty"`
}

type Candidate struct {
	ID              string           `json:"id"`
	RoundID         string           `json:"round_id"`
	DerivedFrom     []string         `json:"derived_from,omitempty"`
	Text            string           `json:"text"`
	SetIndex        int              `json:"set_index"`
	Measurements    any              `json:"measurements"`
	SetMeasurements any              `json:"set_measurements"`
	Provenance      Provenance       `json:"provenance"`
	VerbalizedHint  *VerbalizedHint  `json:"verbalized_hint,omitempty"`
	Eligibility     Eligibility      `json:"eligibility"`
	SectionAssembly *SectionAssembly `json:"section_assembly,omitempty"`
	Committed       bool             `json:"committed"`
	Transform       *Transform       `json:"transform,omitempty"`
	AxisCell        string           `json:"axis_cell,omitempty"`
}

// SectionAssembly records how multiple short local candidates became one
// canonical book section. Part candidate payloads remain independently
// persisted under CandidateID and are linked through DerivedFrom.
type SectionAssembly struct {
	SchemaVersion string                `json:"schema_version"`
	Kind          string                `json:"kind"`
	Intent        string                `json:"intent"`
	MinWords      int                   `json:"min_words"`
	MaxWords      int                   `json:"max_words"`
	WordCount     int                   `json:"word_count"`
	Parts         []SectionPartEvidence `json:"parts"`
}

type SectionPartEvidence struct {
	Index        int    `json:"index"`
	Purpose      string `json:"purpose"`
	CandidateID  string `json:"candidate_id"`
	Provider     string `json:"provider"`
	Model        string `json:"model"`
	Locality     string `json:"locality"`
	WordCount    int    `json:"word_count"`
	InputTokens  int    `json:"input_tokens"`
	OutputTokens int    `json:"output_tokens"`
	PromptSHA256 string `json:"prompt_sha256"`
	OutputSHA256 string `json:"output_sha256"`
}

type VerbalizedHint struct {
	Ordinal    int  `json:"ordinal"`
	Calibrated bool `json:"calibrated"`
}
type Eligibility struct {
	Eligible bool   `json:"eligible"`
	Reason   string `json:"reason,omitempty"`
}

type Round struct {
	ID              string   `json:"id"`
	SessionID       string   `json:"session_id"`
	CompositionMode string   `json:"composition_mode,omitempty"`
	Strategy        Sampler  `json:"strategy"`
	CandidateIDs    []string `json:"candidate_ids"`
	// SamplingKey is the round's effective generation identity. It is recorded
	// at birth because comparability is otherwise undecidable after the fact:
	// two set-diversity numbers mean nothing side by side unless the conditions
	// that produced them are known to match.
	SamplingKey             textmetrics.SamplingKey `json:"sampling_key"`
	SelectionSeed           int64                   `json:"selection_seed"`
	TotalCostMicros         int64                   `json:"total_cost_micros"`
	NegativeContext         NegativeContext         `json:"negative_context,omitempty"`
	LexicalSetMeasurements  any                     `json:"lexical_set_measurements,omitempty"`
	SemanticSetMeasurements any                     `json:"semantic_set_measurements,omitempty"`
	MeasurementBasis        string                  `json:"measurement_basis,omitempty"`
	MeasurementFallback     string                  `json:"measurement_fallback,omitempty"`
}
type NegativeContext struct {
	// These values are prose resolved from session candidate identifiers before
	// they reach the gateway. Identifiers remain in Session for audit linkage.
	Pinned   []string `json:"pinned,omitempty"`
	Rejected []string `json:"rejected,omitempty"`
}
type Session struct {
	CPUOnly    bool     `json:"cpu_only,omitempty"`
	ID         string   `json:"id"`
	ProfileKey string   `json:"profile_key"`
	Query      string   `json:"query"`
	Status     string   `json:"status"`
	Pinned     []string `json:"pinned,omitempty"`
	Rejected   []string `json:"rejected,omitempty"`
	RoundIDs   []string `json:"round_ids"`
	BudgetUsed int64    `json:"budget_used_micros"`
}
type SelectionEvent struct {
	ID                     string    `json:"id"`
	SessionID              string    `json:"session_id"`
	CandidateID            string    `json:"candidate_id"`
	ConsideredCandidateIDs []string  `json:"considered_candidate_ids"`
	Measurements           any       `json:"measurements"`
	DistanceBasis          string    `json:"distance_basis,omitempty"`
	OutcomeRef             string    `json:"outcome_ref,omitempty"`
	CreatedAt              time.Time `json:"created_at"`
}

type Transform struct {
	Operation       string         `json:"operation"`
	Parameters      map[string]any `json:"parameters,omitempty"`
	SourceCandidate string         `json:"source_candidate"`
	GatewayRole     string         `json:"gateway_role"`
	CreatedAt       time.Time      `json:"created_at"`
}

type AxisSpace struct {
	Key       string `json:"key"`
	Axes      []Axis `json:"axes"`
	Authority string `json:"authority,omitempty"`
}

type Axis struct {
	Name     string   `json:"name"`
	Variants []string `json:"variants"`
}

type AxisCell struct {
	Key      string            `json:"key"`
	Variants map[string]string `json:"variants"`
}

type CellCoverage struct {
	Planned []AxisCell `json:"planned"`
	Covered []string   `json:"covered"`
	Missed  []string   `json:"missed"`
}

// CompositeGeneration is the auditable result of sampling one candidate set
// per planned axis cell. Candidates retain their ordinary round provenance;
// the aggregate only adds the cell coverage needed to prove the grid was
// actually exercised.
type CompositeGeneration struct {
	Candidates []Candidate  `json:"candidates"`
	Rounds     []Round      `json:"rounds"`
	Sessions   []Session    `json:"sessions"`
	Coverage   CellCoverage `json:"coverage"`
}
type Declaration struct {
	Path          string          `json:"path"`
	SchemaVersion string          `json:"schema_version"`
	Kind          string          `json:"kind"`
	Key           string          `json:"key"`
	CreatedBy     string          `json:"created_by"`
	ContentHash   string          `json:"content_hash"`
	Status        string          `json:"status"`
	Error         string          `json:"error,omitempty"`
	Record        json.RawMessage `json:"record,omitempty"`
}

type RegistryKind struct {
	Kind            string         `json:"kind"`
	Description     string         `json:"description"`
	ParameterSchema map[string]any `json:"parameter_schema"`
}
type Registry struct {
	Samplers   []RegistryKind `json:"samplers"`
	Policies   []RegistryKind `json:"policies"`
	Metrics    []RegistryKind `json:"metrics"`
	Transforms []RegistryKind `json:"transforms"`
}

type GenerateRequest struct {
	CPUOnly    bool   `json:"cpu_only,omitempty"`
	ProfileKey string `json:"profile_key"`
	Query      string `json:"query"`
	// PersistenceMode may be "private_ephemeral" for private writing that must
	// not enter Prose Studio's session, candidate, round, or event records. That
	// route requires a local_only profile and cannot resume a prior session.
	PersistenceMode   string          `json:"persistence_mode,omitempty"`
	SchemaJSON        string          `json:"schema_json,omitempty"`
	IncludeCandidates bool            `json:"include_candidates"`
	SessionID         string          `json:"session_id,omitempty"`
	Negative          NegativeContext `json:"negative_context,omitempty"`
	// Selection carries the already-committed surroundings a continuation
	// policy needs. It is nil for instance-level generation, where a candidate
	// set has no position in anything.
	Selection *SelectionContext `json:"selection_context,omitempty"`
	// Artifacts are the literals this request is permitted to quote: commands,
	// paths, identifiers, figures. They are carried per request rather than on
	// the profile because they are the caller's brief, and a style record that
	// pinned them would make one voice usable for exactly one subject.
	Artifacts []string `json:"artifacts,omitempty"`
	// SupportedClaimPhrases are the exact statements from the caller-owned
	// truth base that the candidate may contain when strict claim checking is on.
	SupportedClaimPhrases []string `json:"supported_claim_phrases,omitempty"`
}

// SelectionContext is what a policy needs in order to choose a candidate for a
// position in a document rather than for its own sake. It carries prose, not
// record identifiers, so selection never becomes a second prompt seam.
type SelectionContext struct {
	PriorText   []string `json:"prior_text,omitempty"`
	TargetWords int      `json:"target_words,omitempty"`
}
type GenerateResponse struct {
	Session            Session          `json:"session"`
	Round              Round            `json:"round"`
	Selected           *Candidate       `json:"selected,omitempty"`
	Candidates         []Candidate      `json:"candidates,omitempty"`
	SelectedCandidates []Candidate      `json:"selected_candidates,omitempty"`
	Degraded           *DegradedOutcome `json:"degraded,omitempty"`
}

type DegradedOutcome struct {
	Kind                     string `json:"kind"`
	Reason                   string `json:"reason"`
	RequestedCandidates      int    `json:"requested_candidates"`
	ReceivedCandidates       int    `json:"received_candidates"`
	MaxOutputTokensEffective int    `json:"max_output_tokens_effective"`
	MaxOutputTokensSource    string `json:"max_output_tokens_source"`
}

type GatewayRequest struct {
	CPUOnly           bool            `json:"cpu_only,omitempty"`
	Role              string          `json:"role"`
	Instruction       string          `json:"instruction"`
	Query             string          `json:"query"`
	SchemaJSON        string          `json:"schema_json,omitempty"`
	Strategy          string          `json:"strategy"`
	K                 int             `json:"k"`
	Tau               float64         `json:"tau"`
	MaxOutputTokens   int             `json:"max_output_tokens"`
	TemperatureStance string          `json:"temperature_stance"`
	Locality          string          `json:"locality,omitempty"`
	PrivacyClass      string          `json:"privacy_class"`
	PrivacySource     string          `json:"privacy_source"`
	Negative          NegativeContext `json:"negative_context,omitempty"`
}
type GatewayCandidate struct {
	CPUWorker          CPUWorkerReceipt `json:"cpu_worker,omitzero"`
	Text               string           `json:"text"`
	Provider           string           `json:"provider"`
	Model              string           `json:"model"`
	Temperature        float64          `json:"temperature"`
	TemperatureSupport string           `json:"temperature_support"`
	InputTokens        int              `json:"input_tokens"`
	OutputTokens       int              `json:"output_tokens"`
	CostMicros         int64            `json:"cost_micros"`
	// MaxOutputTokensEffective and its source are the gateway's report of the
	// cap it actually imposed, which is not always the cap the profile asked
	// for: a role policy can supply one, and the gateway can impose none.
	MaxOutputTokensEffective int    `json:"max_output_tokens_effective"`
	MaxOutputTokensSource    string `json:"max_output_tokens_source"`
	// ContextWindow is the model context window the gateway declines to
	// fabricate: zero means undeclared, never a guessed ceiling.
	ContextWindow int `json:"context_window,omitempty"`
	// HintOrdinal is the candidate's rank by the probability the model verbalized
	// for it, 1 being the highest, scoped to this round only. It is zero for any
	// strategy that elicits no probability. The probability itself is deliberately
	// not carried: verbalized confidence is uncalibrated and sparse, so a stored
	// float would invite the averaging and thresholding OT-P0-009 forbids, while
	// a within-round rank cannot be compared across rounds by accident.
	HintOrdinal int `json:"hint_ordinal"`
}
