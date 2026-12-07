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
	Config   map[string]any
	Policy   *RunnerPolicy
	Evidence *Evidence
	Digests  map[string]string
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
		if local, ok := localModel(stringValue(topology.Config[key])); ok {
			verdict.admissionFinding(c, topology, now, key, "", local)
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
				if local, ok := localModel(candidate); ok {
					if seen[local] {
						continue
					}
					seen[local] = true
					verdict.admissionFinding(c, topology, now, "policy.roles", name, local)
				}
			}
		}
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

func (v *ConformanceVerdict) add(severity, code, role, model, message string) {
	v.Findings = append(v.Findings, Finding{Code: code, Severity: severity, Role: role, Model: model, Message: message})
}

func (v *ConformanceVerdict) admissionFinding(c *Contract, topology Topology, now time.Time, artifact, role, model string) {
	digest := ""
	if local, ok := localModel(model); ok {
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
	decision := c.Admit(Requirement{
		Role: role, Model: model, Capabilities: []string{c.Admission.ToolCapability}, Digest: digest,
	}, topology.Evidence.EvidenceFor(model), now)
	if decision.Admitted {
		return
	}
	target := artifact
	if role != "" {
		target = fmt.Sprintf("%s role %q", artifact, role)
	}
	v.add(SeverityError, "unmeasured_agent_model", role, model, fmt.Sprintf("%s exposes local model %q to agent selection but it is not admitted: %s (run: resource-ollama models probe-tools --model %s --write-evidence %s)", target, model, decision.Reason, model, DefaultEvidencePath()))
}

// matchesProfile reports whether an agent entry is exactly a declared profile.
// Model and description are dynamic; prompt, steps and tool map are the parts
// that would otherwise be an unmanaged patch.
func (c *Contract) matchesProfile(entry map[string]any) bool {
	prompt, _ := entry["prompt"].(string)
	steps, _ := entry["steps"].(float64)
	tools := object(entry["tools"])
	for _, profile := range c.AgentProfiles {
		if prompt != profile.Prompt || int(steps) != profile.Steps {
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

// localModel accepts both bare local ids (gemma4:12b) and explicit provider
// references (ollama/gemma4:12b). Hosted ids carry a provider namespace.
func localModel(value string) (string, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", false
	}
	if strings.HasPrefix(value, "ollama/") {
		return strings.TrimPrefix(value, "ollama/"), true
	}
	if strings.Contains(value, "/") {
		return "", false
	}
	return value, true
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
