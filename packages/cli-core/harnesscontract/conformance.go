package harnesscontract

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// RunnerPolicy is the runner-owned role catalog the conformance check needs.
// It intentionally models only the fields the contract reasons about, so a
// runner can add role metadata without changing this package.
type RunnerPolicy struct {
	SchemaVersion       string                `json:"schema_version"`
	Runner              string                `json:"runner"`
	Provenance          RunnerProvenance      `json:"provenance"`
	StalenessBudgetDays int                   `json:"staleness_budget_days,omitempty"`
	Roles               map[string]RunnerRole `json:"roles"`
}

// RunnerProvenance is when the runner's model list was last observed.
type RunnerProvenance struct {
	ObservedAt string `json:"observed_at"`
}

// RunnerRole is one coding role.
type RunnerRole struct {
	Model        string          `json:"model"`
	Fallbacks    []string        `json:"fallbacks,omitempty"`
	Capabilities []string        `json:"capabilities"`
	Models       []RunnerRoleRef `json:"models,omitempty"`
}

// RunnerRoleRef is one ordered model preference for a role.
type RunnerRoleRef struct {
	Model  string `json:"model"`
	Source string `json:"source,omitempty"`
}

// Finding is one conformance violation or advisory.
type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Role     string `json:"role,omitempty"`
	Model    string `json:"model,omitempty"`
	Message  string `json:"message"`
}

const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Topology is the observed state conformance evaluates against the contract.
// Digests maps a local model identity to its bound runtime digest; an empty or
// absent entry means the identity has not been bound, which the admission gate
// treats as a defect for a tool-requiring local model.
type Topology struct {
	Config       map[string]any
	Policy       *RunnerPolicy
	Evidence     *Evidence
	Measurements *MeasurementEvidence
	Digests      map[string]string
	// LocalIDs names identities that are local by projection (for example the
	// models inside an `ollama` provider block) even when no digest is bound.
	// A missing digest is then reported as unbound rather than mistaken for a
	// hosted model.
	LocalIDs map[string]bool
	Now      time.Time
}

// ConformanceVerdict is the complete answer.
type ConformanceVerdict struct {
	Pass     bool      `json:"pass"`
	Findings []Finding `json:"findings"`
	Errors   int       `json:"errors"`
	Warnings int       `json:"warnings"`
}

// Conformance checks that a projected harness config expresses the contract
// instead of hiding a capability gap in a hand-written patch. Every finding
// names a concrete artifact, so the remedy is a projection change rather than
// another prompt.
func (c *Contract) Conformance(topology Topology) ConformanceVerdict {
	now := topology.Now
	if now.IsZero() {
		now = time.Now()
	}
	topology.LocalIDs = mergeLocalIDs(topology.LocalIDs, configLocalIDs(topology.Config))
	verdict := ConformanceVerdict{Pass: true}

	// 1. Hand-written agents are patches. An agent may be derived, but its
	// prompt, tool map and system text belong to the harness, not this repo.
	agents := object(topology.Config["agent"])
	for name, raw := range agents {
		entry := object(raw)
		if c.matchesProfile(entry) {
			continue
		}
		patchFields := make([]string, 0, 3)
		for _, field := range []string{"prompt", "system", "tools"} {
			if _, ok := entry[field]; ok {
				patchFields = append(patchFields, field)
			}
		}
		if len(patchFields) > 0 {
			verdict.add(SeverityError, "patch_agent", name, "", fmt.Sprintf("agent %q carries hand-written %s; derive the profile from the contract instead", name, strings.Join(patchFields, ", ")))
		}
	}
	defaultAgent := strings.TrimSpace(stringValue(topology.Config["default_agent"]))
	if defaultAgent != "" {
		if entry, ok := agents[defaultAgent]; ok {
			concrete := object(entry)
			if !c.matchesProfile(concrete) && hasAnyField(concrete, "prompt", "system", "tools") {
				verdict.add(SeverityError, "default_agent_is_patch", "", defaultAgent, fmt.Sprintf("default_agent %q resolves to a hand-written patch agent", defaultAgent))
			}
		}
	}

	// 2. A local model in the active or picker configuration is selectable by
	// the coding agent. If it has not passed the tool suite, the gate is open.
	for _, key := range []string{"model", "small_model"} {
		if local, ok := LocalModelIdentity(stringValue(topology.Config[key]), topology.localIDs()); ok {
			verdict.admissionFinding(c, topology, now, key, "", local)
		}
	}
	// 2b. A local model is only safe under an agent whose declared profile
	// matches the tool surface the probe suite measured. OpenCode's built-in
	// `build` agent exposes execute, experimental_image_generate and the rest;
	// a model measured on six tools then invents calls for the others. If any
	// local identity is selectable, the default agent must resolve to a declared
	// compact profile.
	if local := sortedLocalIDs(topology.LocalIDs); len(local) > 0 {
		defaultAgent := strings.TrimSpace(stringValue(topology.Config["default_agent"]))
		entry := object(agents[defaultAgent])
		if defaultAgent == "" || !c.matchesProfile(entry) {
			verdict.add(SeverityError, "local_model_exposed_to_unsafe_agent", "", local[0], fmt.Sprintf(
				"local model(s) %s are selectable but default_agent %q is not a declared compact agent profile; selecting a local model would run it with an unmeasured tool surface",
				strings.Join(local, ", "), defaultAgent))
		}
	}
	providerModels := object(object(object(topology.Config["provider"])["ollama"])["models"])
	for name := range providerModels {
		verdict.admissionFinding(c, topology, now, "provider.ollama.models", "", name)
	}
	// Any other local provider is equally selectable by the coding agent, so
	// the same admission rule applies. A hosted provider is outside this check.
	providers := object(topology.Config["provider"])
	for id, raw := range providers {
		if id == "ollama" {
			continue
		}
		provider := object(raw)
		if !localProvider(provider) {
			continue
		}
		for name := range object(provider["models"]) {
			verdict.admissionFinding(c, topology, now, "provider."+id+".models", "", name)
		}
	}

	// 3. Every role that requires tools must resolve locally to measured
	// evidence. A hosted role is outside this check; it is gated by its own
	// provider contract.
	if topology.Policy != nil {
		verdict.freshnessFinding(topology.Policy, now)

		roleNames := make([]string, 0, len(topology.Policy.Roles))
		for name := range topology.Policy.Roles {
			roleNames = append(roleNames, name)
		}
		sort.Strings(roleNames)
		seen := map[string]bool{}
		for _, name := range roleNames {
			role := topology.Policy.Roles[name]
			if !containsFold(role.Capabilities, c.Admission.ToolCapability) {
				continue
			}
			for _, candidate := range roleModels(role) {
				if local, ok := LocalModelIdentity(candidate, topology.localIDs()); ok {
					if seen[local] {
						continue
					}
					seen[local] = true
					verdict.admissionFinding(c, topology, now, "policy.roles", name, local)
				}
			}
		}
	}

	// Measured harness health is advisory in conformance: conformance is the
	// topology gate, while `harness audit`/`measure` make a calibration error a
	// hard failure. A compaction regression must be visible here without
	// disguising a topology pass as a topology failure.
	for _, finding := range c.MeasurementStatusFindings(topology.Measurements, now) {
		if finding.Severity == SeverityError {
			finding.Severity = SeverityWarning
		}
		verdict.Findings = append(verdict.Findings, finding)
	}

	verdict.Errors = 0
	verdict.Warnings = 0
	for _, finding := range verdict.Findings {
		switch finding.Severity {
		case SeverityError:
			verdict.Errors++
		default:
			verdict.Warnings++
		}
	}
	verdict.Pass = verdict.Errors == 0
	return verdict
}

// localIDs merges the bound digests with explicit local projection ids. A
// local model with no digest is still local: admission must report the missing
// binding rather than silently treating the model as hosted.
func (t Topology) localIDs() map[string]bool {
	out := make(map[string]bool, len(t.LocalIDs)+len(t.Digests))
	for id := range t.LocalIDs {
		out[id] = true
	}
	for id := range t.Digests {
		out[id] = true
	}
	return out
}

// configLocalIDs collects every model the config exposes through a local
// provider. A model name inside `provider.ollama.models` is local even when it
// contains a slash (Ollama names often do).
func configLocalIDs(config map[string]any) map[string]bool {
	out := map[string]bool{}
	providers := object(config["provider"])
	for id, raw := range providers {
		provider := object(raw)
		if id != "ollama" && !localProvider(provider) {
			continue
		}
		for name := range object(provider["models"]) {
			if name = strings.TrimSpace(name); name != "" {
				out[name] = true
			}
		}
	}
	for _, key := range []string{"model", "small_model"} {
		if local, ok := IsLocalModel(stringValue(config[key])); ok {
			out[local] = true
		}
	}
	return out
}

func mergeLocalIDs(base, extra map[string]bool) map[string]bool {
	if len(extra) == 0 {
		return base
	}
	out := make(map[string]bool, len(base)+len(extra))
	for id := range base {
		out[id] = true
	}
	for id := range extra {
		out[id] = true
	}
	return out
}

func sortedLocalIDs(ids map[string]bool) []string {
	out := make([]string, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (v *ConformanceVerdict) add(severity, code, role, model, message string) {
	v.Findings = append(v.Findings, Finding{Code: code, Severity: severity, Role: role, Model: model, Message: message})
}

func (v *ConformanceVerdict) admissionFinding(c *Contract, topology Topology, now time.Time, artifact, role, model string) {
	digest := ""
	if local, ok := LocalModelIdentity(model, topology.localIDs()); ok {
		digest = strings.TrimSpace(topology.Digests[local])
		if c.Admission.RequireDigestMatch && digest == "" {
			target := artifact
			if role != "" {
				target = fmt.Sprintf("%s role %q", artifact, role)
			}
			v.add(SeverityError, "unbound_runtime_digest", role, model, fmt.Sprintf("%s exposes local model %q without a bound runtime digest; run the model binding step before it can be admitted", target, model))
			return
		}
	}
	decision := c.AdmitMeasured(Requirement{
		Role: role, Model: model, Capabilities: []string{c.Admission.ToolCapability}, Digest: digest,
	}, topology.Evidence.EvidenceFor(model), measurementFor(topology.Measurements, model), now)
	if decision.Admitted {
		if decision.Warning != "" {
			target := artifact
			if role != "" {
				target = fmt.Sprintf("%s role %q", artifact, role)
			}
			v.add(SeverityWarning, "measured_regression", role, model, fmt.Sprintf("%s exposes local model %q, which is probe-admitted but %s", target, model, decision.Warning))
		}
		return
	}
	target := artifact
	if role != "" {
		target = fmt.Sprintf("%s role %q", artifact, role)
	}
	remediation := fmt.Sprintf("run: resource-ollama models probe-tools --model %s --write-evidence %s", model, DefaultEvidencePath())
	if containsFold(decision.Failed, "measurement") {
		remediation = fmt.Sprintf("run: resource-opencode harness measure --since 30d --write, then inspect `harness evaluate --role %s --model %s`; admission.measurement_mode=enforce refuses a measured regression", role, model)
	}
	v.add(SeverityError, "unmeasured_agent_model", role, model, fmt.Sprintf("%s exposes local model %q to agent selection but it is not admitted: %s (%s)", target, model, decision.Reason, remediation))
}

// measurementFor resolves a model's durable measurement. It is a small helper
// so every admission path joins probe evidence and production evidence the same
// way, using the evidence record's own identity matching.
func measurementFor(evidence *MeasurementEvidence, model string) *ModelMeasurement {
	measurement, ok := evidence.ModelFor(model)
	if !ok {
		return nil
	}
	return measurement
}

// matchesProfile reports whether an agent entry is exactly a declared profile.
// Model and description are dynamic; prompt, steps and tool map are the parts
// that would otherwise be an unmanaged patch.
func (c *Contract) matchesProfile(entry map[string]any) bool {
	prompt, _ := entry["prompt"].(string)
	rawSteps, hasSteps := entry["steps"]
	steps, validSteps := rawSteps.(float64)
	_, hasMaxSteps := entry["maxSteps"]
	tools := object(entry["tools"])
	for _, profile := range c.AgentProfiles {
		if prompt != profile.Prompt || hasMaxSteps || (profile.Steps == 0 && hasSteps) || (profile.Steps > 0 && (!hasSteps || !validSteps || steps != float64(profile.Steps))) {
			continue
		}
		if toolsMatch(tools, profile.Tools) {
			return true
		}
	}
	return false
}

func toolsMatch(got map[string]any, want map[string]bool) bool {
	if len(got) != len(want) {
		return false
	}
	for name, value := range want {
		actual, ok := got[name].(bool)
		if !ok || actual != value {
			return false
		}
	}
	return true
}

func (v *ConformanceVerdict) freshnessFinding(policy *RunnerPolicy, now time.Time) {
	observed := strings.TrimSpace(policy.Provenance.ObservedAt)
	if observed == "" {
		v.add(SeverityWarning, "policy_provenance_missing", "", "", "runner policy has no provenance.observed_at; model list freshness cannot be judged")
		return
	}
	parsed, err := parseDate(observed)
	if err != nil {
		v.add(SeverityWarning, "policy_provenance_invalid", "", "", "runner policy provenance.observed_at is not YYYY-MM-DD or RFC3339: "+err.Error())
		return
	}
	budget := policy.StalenessBudgetDays
	if budget <= 0 {
		budget = 14
	}
	age := int(now.Sub(parsed).Hours() / 24)
	if age > budget {
		v.add(SeverityWarning, "policy_stale", "", "", fmt.Sprintf("runner model list is %d days old; budget is %d days (refresh the policy)", age, budget))
	}
}

func parseDate(value string) (time.Time, error) {
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.UTC(), nil
	}
	parsed, err := time.Parse("2006-01-02", value)
	if err != nil {
		return time.Time{}, err
	}
	return parsed.UTC(), nil
}

// localProvider reports whether a provider block points at this host. The
// checker treats loopback as local because those models bypass provider
// capacity and are selectable by the same coding agent.
func localProvider(provider map[string]any) bool {
	candidates := []string{stringValue(provider["baseURL"])}
	if options := object(provider["options"]); options != nil {
		candidates = append(candidates, stringValue(options["baseURL"]))
	}
	for _, candidate := range candidates {
		lower := strings.ToLower(strings.TrimSpace(candidate))
		if strings.HasPrefix(lower, "http://127.0.0.1") || strings.HasPrefix(lower, "https://127.0.0.1") ||
			strings.HasPrefix(lower, "http://localhost") || strings.HasPrefix(lower, "https://localhost") ||
			strings.HasPrefix(lower, "http://[::1]") || strings.HasPrefix(lower, "https://[::1]") {
			return true
		}
	}
	return false
}

func roleModels(role RunnerRole) []string {
	out := make([]string, 0, len(role.Models)+len(role.Fallbacks)+1)
	if strings.TrimSpace(role.Model) != "" {
		out = append(out, role.Model)
	}
	for _, ref := range role.Models {
		if trimmed := strings.TrimSpace(ref.Model); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	for _, fallback := range role.Fallbacks {
		if trimmed := strings.TrimSpace(fallback); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return dedupe(out)
}

func object(raw any) map[string]any {
	if raw == nil {
		return map[string]any{}
	}
	if typed, ok := raw.(map[string]any); ok {
		return typed
	}
	return map[string]any{}
}

func stringValue(raw any) string {
	value, _ := raw.(string)
	return value
}

func hasAnyField(entry map[string]any, fields ...string) bool {
	for _, field := range fields {
		if _, ok := entry[field]; ok {
			return true
		}
	}
	return false
}

func containsFold(values []string, needle string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), needle) {
			return true
		}
	}
	return false
}

func dedupe(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}
