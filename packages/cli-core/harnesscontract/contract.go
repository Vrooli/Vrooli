// Package harnesscontract is the executable contract between a coding-agent
// harness and the models it may run.
//
// The contract has four jobs, and every consumer reads the same data:
//
//   - a capability ladder: a model is an agent model because measured evidence
//     at the required stage says so, not because a role or catalog names it;
//   - explicit state machines for a run, a tool call, a provider request and a
//     model's own lifecycle, so traces and failures can be verified rather than
//     inferred from logs;
//   - an ordered error taxonomy that names the layer that must change and says
//     whether a retry can help;
//   - a conservative context, cache and retry model so higher layers can plan
//     against stated assumptions.
//
// The package embeds contract.json. An operator may pass a reviewed external
// contract to Load; Validate enforces the same invariants for both.
package harnesscontract

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"
)

//go:embed contract.json
var embedded []byte

// ContractConfigEnv points at a reviewed external contract. An empty value
// uses the embedded contract.
const ContractConfigEnv = "VROOLI_HARNESS_CONTRACT"

// EvidenceConfigEnv points at the durable probe-evidence record.
const EvidenceConfigEnv = "VROOLI_HARNESS_EVIDENCE"

// SchemaVersion is the document format, independent of the evidence format.
const SchemaVersion = "1"

// Harness identifies the implementation this contract describes.
type Harness struct {
	ID              string `json:"id"`
	DisplayName     string `json:"display_name"`
	ContractVersion string `json:"contract_version"`
	Description     string `json:"description"`
}

// Contract is the whole document.
type Contract struct {
	SchemaVersion    string                  `json:"schema_version"`
	Harness          Harness                 `json:"harness"`
	AgentProfiles    map[string]AgentProfile `json:"agent_profiles"`
	CapabilityLadder Ladder                  `json:"capability_ladder"`
	ProbeSuite       ProbeSuite              `json:"probe_suite"`
	Machines         map[string]*Machine     `json:"machines"`
	ObservedValues   ObservedValues          `json:"observed_values"`
	Controls         ControlSurface          `json:"controls"`
	Transport        TransportConfig         `json:"transport"`
	Coverage         CoveragePolicy          `json:"coverage"`
	Measurement      MeasurementPolicy       `json:"measurement"`
	Admission        AdmissionPolicy         `json:"admission"`
	ErrorTaxonomy    Taxonomy                `json:"error_taxonomy"`
	Behavior         Behavior                `json:"behavior"`
}

// AgentProfile is a named agent configuration the projection may materialize.
// Keeping the prompt and tool map here makes the profile queryable and lets
// conformance distinguish a declared projection from a hand-written patch.
type AgentProfile struct {
	Description string          `json:"description"`
	Mode        string          `json:"mode"`
	Steps       int             `json:"steps"`
	Prompt      string          `json:"prompt"`
	Tools       map[string]bool `json:"tools"`
}

// AgentProfile finds a declared profile by name.
func (c *Contract) AgentProfile(name string) (AgentProfile, bool) {
	profile, ok := c.AgentProfiles[name]
	return profile, ok
}

// Ladder is the ordered capability stages.
type Ladder struct {
	Description string  `json:"description"`
	Stages      []Stage `json:"stages"`
}

// Stage is one rung. RequiresEvidence names the evidence kinds a stage needs.
type Stage struct {
	ID               string   `json:"id"`
	Order            int      `json:"order"`
	Requires         []string `json:"requires"`
	RequiresEvidence []string `json:"requires_evidence"`
}

// ProbeSuite declares the deterministic probes an agent model must pass.
type ProbeSuite struct {
	Version     string  `json:"version"`
	Capability  string  `json:"capability"`
	Description string  `json:"description"`
	Probes      []Probe `json:"probes"`
}

// Probe is one deterministic check.
type Probe struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
}

// AdmissionPolicy is the projection's gate.
type AdmissionPolicy struct {
	Description             string `json:"description"`
	MaxEvidenceAgeDays      int    `json:"max_evidence_age_days"`
	RequireEvidenceForTools bool   `json:"require_evidence_for_tools"`
	RequireDigestMatch      bool   `json:"require_digest_match"`
	ToolCapability          string `json:"tool_capability"`
	MeasurementMode         string `json:"measurement_mode"`
}

// ControlSurface is the queryable set of operations a higher layer may invoke.
// It is data because the same operation may be exposed differently by a harness
// version, and a caller must be able to check support before invoking it.
type ControlSurface struct {
	Description string      `json:"description"`
	Operations  []Operation `json:"operations"`
}

// Operation is one harness control. Machine and Events bind it to a declared
// state machine: the operation is exactly the transitions those events cause
// from RequiresState. Capabilities names the model or harness capabilities the
// operation depends on; an empty list means the harness itself owns it.
type Operation struct {
	ID            string           `json:"id"`
	Description   string           `json:"description"`
	Machine       string           `json:"machine"`
	Events        []string         `json:"events"`
	RequiresState []string         `json:"requires_state"`
	Effect        string           `json:"effect"`
	Capabilities  []string         `json:"capabilities,omitempty"`
	Destructive   bool             `json:"destructive,omitempty"`
	Transport     TransportBinding `json:"transport"`
}

// TransportConfig names the adapter and command that execute a supported
// control. Keeping it in the contract lets `apply` be a thin executor rather
// than a second, drifting description of the harness.
type TransportConfig struct {
	Description string   `json:"description"`
	Adapter     string   `json:"adapter"`
	Version     string   `json:"version"`
	Command     []string `json:"command"`
}

// TransportBinding maps one control to one HTTP operation. A control that is
// valid in the machine but unsupported by this harness version is declared as
// unsupported with a reason, never silently omitted.
type TransportBinding struct {
	Supported          bool                         `json:"supported"`
	Method             string                       `json:"method,omitempty"`
	Path               string                       `json:"path,omitempty"`
	Params             []string                     `json:"params,omitempty"`
	Body               map[string]TransportField    `json:"body,omitempty"`
	OptionalBody       []string                     `json:"optional_body,omitempty"`
	HasBody            bool                         `json:"has_body,omitempty"`
	EventInputs        map[string]map[string]string `json:"event_inputs,omitempty"`
	FollowUp           *TransportFollowUp           `json:"follow_up,omitempty"`
	CreateSession      bool                         `json:"create_session,omitempty"`
	CreatePath         string                       `json:"create_path,omitempty"`
	CreateBody         map[string]TransportField    `json:"create_body,omitempty"`
	CreateOptionalBody []string                     `json:"create_optional_body,omitempty"`
	Reason             string                       `json:"reason,omitempty"`
}

// TransportFollowUp chains a second control after a successful first one. It is
// how creating a subagent can also start it in one `apply` invocation.
type TransportFollowUp struct {
	Operation             string `json:"operation"`
	SessionIDFromResponse bool   `json:"session_id_from_response"`
	RequireInput          string `json:"require_input,omitempty"`
}

// TransportField copies one named input into a request body field.
type TransportField struct {
	From string `json:"from"`
	Type string `json:"type"`
}

// CoveragePolicy declares endpoints the contract intentionally does not model.
// An exclusion without a reason is rejected, so out-of-scope surfaces are a
// reviewed decision rather than an omission.
type CoveragePolicy struct {
	Description string              `json:"description"`
	Exclusions  []CoverageExclusion `json:"exclusions"`
}

type CoverageExclusion struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// ObservedValues is the closed-world vocabulary a harness reports in. Each map
// sends a raw value to the state a machine reaches; a value with no entry is an
// unmapped value, which measurement reports rather than silently discarding.
type ObservedValues struct {
	Description      string              `json:"description"`
	FinishReason     map[string][]string `json:"finish_reason"`
	ToolStatus       map[string][]string `json:"tool_status"`
	CompactionStatus map[string][]string `json:"compaction_status"`
}

// Observed value kinds and the machines they describe.
const (
	ObservedFinishReason     = "finish_reason"
	ObservedToolStatus       = "tool_status"
	ObservedCompactionStatus = "compaction_status"
)

// ObservedState resolves a raw harness value to the state it reaches. It returns
// false when the vocabulary does not declare the value.
func (c *Contract) ObservedState(kind, value string) (string, bool) {
	var mapping map[string][]string
	switch kind {
	case ObservedFinishReason:
		mapping = c.ObservedValues.FinishReason
	case ObservedToolStatus:
		mapping = c.ObservedValues.ToolStatus
	case ObservedCompactionStatus:
		mapping = c.ObservedValues.CompactionStatus
	default:
		return "", false
	}
	needle := normalizeObservedValue(value)
	for state, values := range mapping {
		for _, candidate := range values {
			if normalizeObservedValue(candidate) == needle {
				return state, true
			}
		}
	}
	return "", false
}

func normalizeObservedValue(value string) string {
	return strings.ToLower(strings.TrimSpace(value))
}

// Operation finds a control by id.
func (c *Contract) Operation(id string) (Operation, bool) {
	for _, operation := range c.Controls.Operations {
		if operation.ID == id {
			return operation, true
		}
	}
	return Operation{}, false
}

// MeasurementPolicy turns observed telemetry into a health verdict.
type MeasurementPolicy struct {
	Description              string  `json:"description"`
	MinTurns                 int     `json:"min_turns"`
	MinCompactions           int     `json:"min_compactions"`
	MaxEmptyCompletionRate   float64 `json:"max_empty_completion_rate"`
	MaxUnclassifiedErrorRate float64 `json:"max_unclassified_error_rate"`
	MaxCompactionFailureRate float64 `json:"max_compaction_failure_rate"`
	MaxUnmappedValueRate     float64 `json:"max_unmapped_value_rate"`
	MaxAvgTurnMS             int64   `json:"max_avg_turn_ms"`
	MaxAvgFirstTokenMS       int64   `json:"max_avg_first_token_ms"`
	MaxAvgGenerationMS       int64   `json:"max_avg_generation_ms"`
	MaxAvgToolMS             int64   `json:"max_avg_tool_ms"`
	MaxAvgSettlementMS       int64   `json:"max_avg_settlement_ms"`
	MaxTurnSampleMS          int64   `json:"max_turn_sample_ms"`
	MaxAgeDays               int     `json:"max_age_days"`
	MinCacheReadShare        float64 `json:"min_cache_read_share"`
}

// Taxonomy is the ordered error classifier. StructuredTypes maps a harness's
// own error type to a category; it is data so a new harness error type does not
// require a code change.
type Taxonomy struct {
	Description     string            `json:"description"`
	Default         string            `json:"default"`
	StructuredTypes map[string]string `json:"structured_types"`
	Categories      []Category        `json:"categories"`
}

// Category is one error class. Owner is the layer that must change.
type Category struct {
	ID          string   `json:"id"`
	Owner       string   `json:"owner"`
	Retryable   bool     `json:"retryable"`
	Signal      string   `json:"signal"`
	Remediation string   `json:"remediation"`
	Signals     []string `json:"signals"`
}

// Behavior is the context/cache/retry/compression model.
type Behavior struct {
	Description string           `json:"description"`
	Context     ContextModel     `json:"context"`
	Pricing     PricingModel     `json:"pricing"`
	Retry       RetryModel       `json:"retry"`
	Compression CompressionModel `json:"compression"`
}

// CompressionModel states how the harness reduces context. Higher layers need
// this because "compact" is not a single behavior: a summarizer can fail, drop
// raw tool output, and leave the run alive with unreduced context.
type CompressionModel struct {
	Technique   string   `json:"technique"`
	Description string   `json:"description"`
	Preserved   []string `json:"preserved"`
	Dropped     []string `json:"dropped"`
	FailureMode string   `json:"failure_mode"`
}

// ContextModel states the planning constants for a context window.
type ContextModel struct {
	DefaultToolSchemaTokens int     `json:"default_tool_schema_tokens"`
	ReserveOutputRatio      float64 `json:"reserve_output_ratio"`
	CompactionTriggerRatio  float64 `json:"compaction_trigger_ratio"`
	CompactionTargetRatio   float64 `json:"compaction_target_ratio"`
	CompactionOverheadRatio float64 `json:"compaction_overhead_ratio"`
}

// PricingModel states how a cached input token is priced relative to input.
type PricingModel struct {
	CacheReadMultiplier  float64 `json:"cache_read_multiplier"`
	CacheWriteMultiplier float64 `json:"cache_write_multiplier"`
}

// RetryModel states the retry budget overall and per error category.
type RetryModel struct {
	MaxAttempts           int            `json:"max_attempts"`
	MaxAttemptsByCategory map[string]int `json:"max_attempts_by_category"`
}

// Load reads a contract from path. An empty path reads the embedded contract.
// A file from ContractConfigEnv is used when path is empty and the variable is
// set, which lets an operator pin a reviewed contract without a rebuild.
func Load(path string) (*Contract, error) {
	data := embedded
	if path == "" {
		path = os.Getenv(ContractConfigEnv)
	}
	if path != "" {
		read, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read harness contract %s: %w", path, err)
		}
		data = read
	}
	var contract Contract
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&contract); err != nil {
		return nil, fmt.Errorf("parse harness contract: %w", err)
	}
	if err := contract.Validate(); err != nil {
		return nil, fmt.Errorf("invalid harness contract: %w", err)
	}
	return &contract, nil
}

// Embedded returns the bytes of the built-in contract. It is the schema source
// for the `schema` command and for drift tests.
func Embedded() []byte { return append([]byte(nil), embedded...) }

// loadStrictJSON reads a reviewed JSON artifact and rejects unknown fields, so a
// typo in an operator file fails loudly instead of silently dropping a setting.
func loadStrictJSON[T any](path, label string) (*T, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var value T
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("parse %s %s: %w", label, path, err)
	}
	return &value, nil
}

// Machine finds a state machine by name.
func (c *Contract) Machine(name string) (*Machine, bool) {
	machine, ok := c.Machines[name]
	return machine, ok
}

// Stage returns a ladder stage by id.
func (c *Contract) Stage(id string) (Stage, bool) {
	for _, stage := range c.CapabilityLadder.Stages {
		if stage.ID == id {
			return stage, true
		}
	}
	return Stage{}, false
}

// RequiredProbes returns the probe ids that gate admission.
func (c *Contract) RequiredProbes() []string {
	out := make([]string, 0, len(c.ProbeSuite.Probes))
	for _, probe := range c.ProbeSuite.Probes {
		if probe.Required {
			out = append(out, probe.ID)
		}
	}
	return out
}

// EvidenceAge is the admission ceiling.
func (c *Contract) EvidenceAge() time.Duration {
	days := c.Admission.MaxEvidenceAgeDays
	if days <= 0 {
		days = 30
	}
	return time.Duration(days) * 24 * time.Hour
}

// category returns one taxonomy category by id.
func (c *Contract) Category(id string) (Category, bool) {
	for _, category := range c.ErrorTaxonomy.Categories {
		if category.ID == id {
			return category, true
		}
	}
	return Category{}, false
}
