package harnesscontract

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	repocontract "github.com/vrooli/repo-contract-go"
)

// Evidence is the durable result of running the probe suite against exact model
// identities. It is deliberately separate from policy: policy declares intent,
// evidence records measurement.
type Evidence struct {
	SchemaVersion string                   `json:"schema_version"`
	SuiteVersion  string                   `json:"suite_version"`
	Models        map[string]ModelEvidence `json:"models"`
}

// ProbeResult is one probe verdict. Pass is the only field admission reads;
// Detail is kept so a failure can be explained without re-running the model.
type ProbeResult struct {
	Pass   bool   `json:"pass"`
	Detail string `json:"detail,omitempty"`
}

// ModelEvidence is the measured record for one installed identity.
type ModelEvidence struct {
	Harness      string                 `json:"harness"`
	SuiteVersion string                 `json:"suite_version,omitempty"`
	Digest       string                 `json:"digest,omitempty"`
	ObservedAt   time.Time              `json:"observed_at"`
	Probes       map[string]ProbeResult `json:"probes"`
}

// LoadEvidence reads an evidence document. A missing file is not an error at
// load time; the caller decides whether absence means "not measured" or "no
// gate configured".
func LoadEvidence(path string) (*Evidence, error) {
	return loadStrictJSON[Evidence](path, "harness evidence")
}

// Requirement is what an agent role needs from a model.
type Requirement struct {
	Role                string
	Model               string
	Capabilities        []string
	ContextWindowTokens int
	Digest              string
}

// Decision is the admission verdict for one requirement.
type Decision struct {
	Admitted      bool     `json:"admitted"`
	Stage         string   `json:"stage"`
	Role          string   `json:"role"`
	Model         string   `json:"model"`
	RequiresTools bool     `json:"requires_tools"`
	Reason        string   `json:"reason"`
	Warning       string   `json:"warning,omitempty"`
	Missing       []string `json:"missing,omitempty"`
	Failed        []string `json:"failed,omitempty"`
}

// RequiresTools reports whether a requirement uses the tool capability.
func (c *Contract) RequiresTools(requirement Requirement) bool {
	needle := c.Admission.ToolCapability
	for _, capability := range requirement.Capabilities {
		if strings.EqualFold(strings.TrimSpace(capability), needle) {
			return true
		}
	}
	return false
}

// Admit decides whether a requirement may run at the requested ladder stage.
//
// For a chat-only requirement this returns admitted at "declared": a model does
// not need tool evidence to answer a message. For a tool requirement the model
// must carry a probe result for every required probe, on a matching harness,
// matching suite version, matching digest, and inside the evidence age budget.
func (c *Contract) Admit(requirement Requirement, evidence *ModelEvidence, now time.Time) Decision {
	requiresTools := c.RequiresTools(requirement)
	decision := Decision{
		Role:          requirement.Role,
		Model:         requirement.Model,
		RequiresTools: requiresTools,
		Stage:         "declared",
	}
	if !requiresTools || !c.Admission.RequireEvidenceForTools {
		decision.Admitted = true
		decision.Stage = "declared"
		decision.Reason = "role does not require measured tool capability"
		return decision
	}
	if evidence == nil {
		decision.Stage = "declared"
		decision.Reason = "no measured evidence for this model"
		decision.Missing = append(decision.Missing, "probe_suite")
		return decision
	}
	if evidence.Harness != "" && !strings.EqualFold(evidence.Harness, c.Harness.ID) {
		decision.Reason = fmt.Sprintf("evidence was measured on harness %q, not %q", evidence.Harness, c.Harness.ID)
		decision.Missing = append(decision.Missing, "harness")
		return decision
	}
	if evidence.SuiteVersion != c.ProbeSuite.Version {
		decision.Reason = fmt.Sprintf("evidence was measured with probe suite %q, not %q", evidence.SuiteVersion, c.ProbeSuite.Version)
		decision.Missing = append(decision.Missing, "suite_version")
		return decision
	}
	if c.Admission.RequireDigestMatch && strings.TrimSpace(requirement.Digest) != "" {
		if strings.TrimSpace(evidence.Digest) == "" || !strings.EqualFold(evidence.Digest, requirement.Digest) {
			decision.Reason = "evidence digest does not match the live model identity"
			decision.Missing = append(decision.Missing, "runtime_digest_matches")
			return decision
		}
	}
	if evidence.ObservedAt.IsZero() || now.Sub(evidence.ObservedAt) > c.EvidenceAge() {
		decision.Reason = fmt.Sprintf("evidence is older than %d days", c.Admission.MaxEvidenceAgeDays)
		decision.Missing = append(decision.Missing, "fresh_evidence")
		return decision
	}

	required := c.RequiredProbes()
	for _, probe := range required {
		result, ok := evidence.Probes[probe]
		if !ok {
			decision.Missing = append(decision.Missing, probe)
			continue
		}
		if !result.Pass {
			decision.Failed = append(decision.Failed, probe)
		}
	}
	sort.Strings(decision.Missing)
	sort.Strings(decision.Failed)
	if len(decision.Missing) > 0 || len(decision.Failed) > 0 {
		parts := make([]string, 0, 2)
		if len(decision.Missing) > 0 {
			parts = append(parts, "missing probes: "+strings.Join(decision.Missing, ", "))
		}
		if len(decision.Failed) > 0 {
			parts = append(parts, "failed probes: "+strings.Join(decision.Failed, ", "))
		}
		decision.Reason = strings.Join(parts, "; ")
		return decision
	}
	decision.Admitted = true
	decision.Stage = "measured"
	decision.Reason = "required probe suite passed on the recorded identity"
	return decision
}

// Measurement modes from admission.measurement_mode. They govern what a
// probe-admitted model's observed production behavior does to admission.
const (
	MeasurementModeOff     = "off"
	MeasurementModeWarn    = "warn"
	MeasurementModeEnforce = "enforce"
)

// AdmitMeasured is the single capability decision. It keeps the deterministic
// probe gate (Admit) and applies the model's durable production measurement to
// it. Before this existed, config projection and conformance each reimplemented
// the measurement rule, so a probe-passing model could be refused by one caller
// and projected by another.
//
// A chat-only requirement is unaffected. A probe failure is never overridden by
// good measurement: deterministic evidence is the floor, not a suggestion. A
// measured regression either warns (the default) or refuses, according to the
// contract's declared mode.
func (c *Contract) AdmitMeasured(requirement Requirement, evidence *ModelEvidence, measurement *ModelMeasurement, now time.Time) Decision {
	decision := c.Admit(requirement, evidence, now)
	if !decision.Admitted || measurement == nil || !measurement.Judged || measurement.Pass {
		return decision
	}
	mode := strings.ToLower(strings.TrimSpace(c.Admission.MeasurementMode))
	if mode == "" {
		mode = MeasurementModeWarn
	}
	if mode == MeasurementModeOff {
		return decision
	}
	reason := fmt.Sprintf("measured %d turns are outside the contract thresholds (empty %.1f%%, unclassified %.1f%%)",
		measurement.Turns, measurement.EmptyCompletionRate*100, measurement.UnclassifiedErrorRate*100)
	if mode == MeasurementModeEnforce {
		decision.Admitted = false
		decision.Reason = "measured regression: " + reason
		decision.Failed = append(decision.Failed, "measurement")
		return decision
	}
	decision.Warning = "measured regression: " + reason
	return decision
}

// DefaultEvidencePath is the durable operator evidence record.
func DefaultEvidencePath() string { return EvidencePath(nil) }

// EvidencePath resolves the durable evidence record. A caller-supplied lookup
// is an override seam; when it is absent, or does not name a path, the process
// environment is the next authority. The home fallback is last so a command
// still works before an operator has configured anything.
func EvidencePath(getenv func(string) string) string {
	return harnessStatePath(getenv, EvidenceConfigEnv, "evidence.json")
}

// harnessStatePath resolves one durable harness artifact: caller override, then
// process environment, then the contract's state directory. If the canonical
// runtime-home authority is unavailable, no guessed home path is returned.
func harnessStatePath(getenv func(string) string, env, filename string) string {
	for _, lookup := range []func(string) string{getenv, os.Getenv} {
		if lookup == nil {
			continue
		}
		if path := strings.TrimSpace(lookup(env)); path != "" {
			return path
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	stateDir, err := repocontract.RuntimeHomeEntryPath(home, repocontract.HomeKeyState)
	if err != nil {
		return ""
	}
	return filepath.Join(stateDir, "harness", filename)
}

// EvidenceFor finds the record for a model, if any.
func (e *Evidence) EvidenceFor(model string) *ModelEvidence {
	if e == nil {
		return nil
	}
	record, ok := e.Models[model]
	if !ok {
		return nil
	}
	return &record
}

// Record stores a model result. It is how a probe command persists measurement.
func (e *Evidence) Record(suiteVersion, model string, record ModelEvidence) {
	if e.SchemaVersion == "" {
		e.SchemaVersion = SchemaVersion
	}
	e.SuiteVersion = suiteVersion
	if e.Models == nil {
		e.Models = map[string]ModelEvidence{}
	}
	if record.SuiteVersion == "" {
		record.SuiteVersion = suiteVersion
	}
	e.Models[model] = record
}
