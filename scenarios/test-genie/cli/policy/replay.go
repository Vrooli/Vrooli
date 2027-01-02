package policy

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"test-genie/internal/orchestrator/phasepolicy"
)

// Receipt is an in-memory projection of Test Genie's existing RunInfo,
// descriptor snapshot, and canonical findings artifact. It is not authored or
// persisted as a second source of truth.
type Receipt struct {
	Identity         SourceIdentity   `json:"sourceIdentity"`
	FindingsArtifact ArtifactEvidence `json:"findingsArtifact"`
	Phases           []Phase          `json:"phases"`
}

type SourceIdentity struct {
	Scenario                  string   `json:"scenario"`
	RunID                     string   `json:"runId"`
	RunStatus                 string   `json:"runStatus"`
	StartedAt                 string   `json:"startedAt,omitempty"`
	CompletedAt               string   `json:"completedAt,omitempty"`
	GitSHA                    string   `json:"gitSha,omitempty"`
	GitBranch                 string   `json:"gitBranch,omitempty"`
	GitDirty                  bool     `json:"gitDirty"`
	TreeDigest                string   `json:"treeDigest,omitempty"`
	SourceScope               string   `json:"sourceScope,omitempty"`
	EvidenceTier              string   `json:"evidenceTier,omitempty"`
	SourceStable              bool     `json:"sourceStable"`
	Preset                    string   `json:"preset,omitempty"`
	CaptureProfile            string   `json:"captureProfile,omitempty"`
	GateQuality               bool     `json:"gateQuality"`
	PlannedPhases             []string `json:"plannedPhases"`
	PhaseSetDigest            string   `json:"phaseSetDigest,omitempty"`
	DescriptorSnapshotVersion int32    `json:"descriptorSnapshotVersion,omitempty"`
	DescriptorSnapshotDigest  string   `json:"descriptorSnapshotDigest,omitempty"`
	ConfigurationFingerprint  string   `json:"configurationFingerprint,omitempty"`
}

type ArtifactEvidence struct {
	State         string `json:"state"`
	Kind          string `json:"kind,omitempty"`
	CatalogDigest string `json:"catalogDigest,omitempty"`
	ArtifactID    string `json:"artifactId,omitempty"`
	Provenance    string `json:"provenance,omitempty"`
	SizeBytes     int64  `json:"sizeBytes,omitempty"`
	SHA256        string `json:"sha256,omitempty"`
	ReasonCode    string `json:"reasonCode,omitempty"`
}

type Phase struct {
	PhaseEvidence
	Findings []Finding `json:"findings,omitempty"`
}

type PhaseEvidence struct {
	CacheHit               bool        `json:"cacheHit,omitempty"`
	CacheSourceRunID       string      `json:"cacheSourceRunId,omitempty"`
	ProviderGateFindingIDs []string    `json:"providerGateFindingIds,omitempty"`
	ProviderGateApplied    *bool       `json:"providerGateApplied,omitempty"`
	Name                   string      `json:"name"`
	Status                 string      `json:"status"`
	Required               bool        `json:"required"`
	Optional               bool        `json:"optional"`
	PolicyKnown            bool        `json:"policyKnown"`
	Policy                 PhasePolicy `json:"policy"`
	DurationMS             int64       `json:"durationMs,omitempty"`
}

type PhasePolicy = phasepolicy.Policy

type Finding struct {
	RuleID   string           `json:"ruleId"`
	StableID string           `json:"stableId,omitempty"`
	Severity string           `json:"severity"`
	Gating   bool             `json:"gating"`
	Critical bool             `json:"critical,omitempty"`
	Viewport *FindingViewport `json:"viewport,omitempty"`
}

// FindingViewport describes the observed test conditions without binding the
// comparison to a particular capture attempt or screenshot.
type FindingViewport struct {
	Profile         string `json:"profile"`
	RequestedWidth  int32  `json:"requestedWidth"`
	RequestedHeight int32  `json:"requestedHeight"`
	ObservedWidth   int32  `json:"observedWidth,omitempty"`
	ObservedHeight  int32  `json:"observedHeight,omitempty"`
}

func (v FindingViewport) valid() bool {
	return (v.Profile == "desktop" || v.Profile == "mobile") &&
		v.RequestedWidth > 0 && v.RequestedHeight > 0 && v.ObservedWidth >= 0 && v.ObservedHeight >= 0
}

func (v *FindingViewport) label() string {
	if v == nil {
		return ""
	}
	width, height := "?", "?"
	if v.ObservedWidth > 0 {
		width = strconv.Itoa(int(v.ObservedWidth))
	}
	if v.ObservedHeight > 0 {
		height = strconv.Itoa(int(v.ObservedHeight))
	}
	return fmt.Sprintf("%s requested %d×%d, observed %s×%s", v.Profile, v.RequestedWidth, v.RequestedHeight, width, height)
}

type Proposal struct {
	Revision   string      `json:"revision"`
	PhaseRules []PhaseRule `json:"phaseRules,omitempty"`
	RuleGroups []RuleGroup `json:"ruleGroups,omitempty"`
}

type PhaseRule struct {
	Phase     string    `json:"phase"`
	Enabled   bool      `json:"enabled"`
	Reason    string    `json:"reason"`
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type RuleGroup struct {
	Name      string    `json:"name"`
	RuleIDs   []string  `json:"ruleIds"`
	Reason    string    `json:"reason"`
	Owner     string    `json:"owner"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type ReplayReport struct {
	SourceIdentity   SourceIdentity     `json:"sourceIdentity"`
	FindingsArtifact ArtifactEvidence   `json:"findingsArtifact"`
	Findings         []FindingReference `json:"findings,omitempty"`
	Phases           []PhaseEvidence    `json:"phases"`
	Baseline         Evaluation         `json:"baseline"`
	Proposed         Evaluation         `json:"proposed"`
	Rollback         RollbackCheck      `json:"rollback"`
	Proposal         ProposalSummary    `json:"proposal"`
}

type FindingReference struct {
	Phase           string           `json:"phase"`
	RuleID          string           `json:"ruleId"`
	StableIDs       []string         `json:"stableIds,omitempty"`
	Severity        string           `json:"severity"`
	GateDisposition string           `json:"gateDisposition"`
	Viewport        *FindingViewport `json:"viewport,omitempty"`
}

type Evaluation struct {
	PolicyRevision                  string   `json:"policyRevision"`
	PolicyDigest                    string   `json:"policyDigest"`
	Verdict                         string   `json:"verdict"`
	SelectedPhases                  []string `json:"selectedPhases"`
	DisabledOptional                []string `json:"disabledOptionalPhases,omitempty"`
	MissingRequired                 []string `json:"missingRequiredPhases,omitempty"`
	FailedRequired                  []string `json:"failedRequiredPhases,omitempty"`
	UnknownPolicyPhases             []string `json:"unknownPolicyPhases,omitempty"`
	EvidenceUnavailable             bool     `json:"evidenceUnavailable,omitempty"`
	EvidenceGaps                    []string `json:"evidenceGaps,omitempty"`
	SuppressedRuleIDs               []string `json:"suppressedRuleIds,omitempty"`
	OmittedAdvisoryIDs              []string `json:"omittedAdvisoryRuleIds,omitempty"`
	OmittedBlockingIDs              []string `json:"omittedPhaseBlockingRuleIds,omitempty"`
	BlockingRuleIDs                 []string `json:"blockingRuleIds,omitempty"`
	OmittedPhaseDurationMS          int64    `json:"omittedPhaseDurationMs,omitempty"`
	OmittedPhaseDurationUnavailable []string `json:"omittedPhaseDurationUnavailable,omitempty"`
}

type RollbackCheck struct {
	Verified bool   `json:"verified"`
	Verdict  string `json:"verdict"`
	Digest   string `json:"policyDigest"`
}

type ProposalSummary struct {
	Proposal
	EvaluatedAt time.Time `json:"evaluatedAt"`
	Active      []string  `json:"activeDispositions,omitempty"`
	Expired     []string  `json:"expiredDispositions,omitempty"`
}

var ErrInvalidInput = errors.New("invalid policy replay input")

// Replay evaluates a proposal against one immutable run receipt. It is a
// shadow operation: it never writes policy or changes the receipt.
func Replay(receipt Receipt, proposal Proposal, now time.Time) (ReplayReport, error) {
	return replayWithRules(receipt, proposal, now, observedRules(receipt))
}

func replayWithRules(receipt Receipt, proposal Proposal, now time.Time, rules map[string]bool) (ReplayReport, error) {
	if err := validateReceipt(receipt); err != nil {
		return ReplayReport{}, err
	}
	if strings.TrimSpace(proposal.Revision) == "" {
		return ReplayReport{}, invalid("proposal revision is required")
	}
	base := evaluate(receipt, nil, "baseline")
	proposed, active, expired, err := evaluateProposal(receipt, proposal, now, rules)
	if err != nil {
		return ReplayReport{}, err
	}
	rollback := evaluate(receipt, nil, "baseline")
	phases := make([]PhaseEvidence, 0, len(receipt.Phases))
	for _, phase := range receipt.Phases {
		phases = append(phases, phase.PhaseEvidence)
	}
	return ReplayReport{
		SourceIdentity: receipt.Identity, FindingsArtifact: receipt.FindingsArtifact,
		Findings: findingReferences(receipt), Phases: phases,
		Baseline: base, Proposed: proposed,
		Rollback: RollbackCheck{Verified: base.PolicyDigest == rollback.PolicyDigest && base.Verdict == rollback.Verdict, Verdict: rollback.Verdict, Digest: rollback.PolicyDigest},
		Proposal: ProposalSummary{Proposal: proposal, EvaluatedAt: now.UTC(), Active: active, Expired: expired},
	}, nil
}

func findingReferences(receipt Receipt) []FindingReference {
	var out []FindingReference
	for _, phase := range receipt.Phases {
		for _, finding := range phase.Findings {
			disposition := "advisory"
			switch {
			case finding.Gating || finding.Critical:
				disposition = "blocking"
			case findingGatingUnknown(phase, finding):
				disposition = "unverified"
			}
			ref := FindingReference{Phase: phase.Name, RuleID: finding.RuleID, Severity: finding.Severity, GateDisposition: disposition, Viewport: finding.Viewport}
			if finding.StableID != "" {
				ref.StableIDs = []string{finding.StableID}
			}
			out = append(out, ref)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return slices.Compare([]string{a.Phase, a.RuleID, a.Severity, strings.Join(a.StableIDs, ","), a.GateDisposition, a.Viewport.label()},
			[]string{b.Phase, b.RuleID, b.Severity, strings.Join(b.StableIDs, ","), b.GateDisposition, b.Viewport.label()}) < 0
	})
	return out
}

func evaluateProposal(receipt Receipt, proposal Proposal, now time.Time, rules map[string]bool) (Evaluation, []string, []string, error) {
	disabled := map[string]bool{}
	suppressed := map[string]bool{}
	seenRuleGroups := map[string]bool{}
	active, expired := []string{}, []string{}
	phaseByName := make(map[string]Phase, len(receipt.Phases))
	for _, phase := range receipt.Phases {
		phaseByName[normalize(phase.Name)] = phase
	}
	for _, rule := range proposal.PhaseRules {
		name := normalize(rule.Phase)
		phase, ok := phaseByName[name]
		if !ok || name == "" || rule.Enabled {
			return Evaluation{}, nil, nil, invalid("phase rule must name a recorded phase and disable it")
		}
		if !phase.PolicyKnown || phase.Required || !phase.Optional {
			return Evaluation{}, nil, nil, invalid("phase %q is required by the frozen receipt", phase.Name)
		}
		if err := validateDisposition(rule.Reason, rule.Owner, rule.ExpiresAt); err != nil {
			return Evaluation{}, nil, nil, err
		}
		key := "phase:" + name
		if !rule.ExpiresAt.After(now) {
			expired = append(expired, key)
			continue
		}
		if disabled[name] {
			return Evaluation{}, nil, nil, invalid("phase %q has more than one active disposition", rule.Phase)
		}
		disabled[name] = true
		active = append(active, key)
	}
	for _, group := range proposal.RuleGroups {
		if strings.TrimSpace(group.Name) == "" || len(group.RuleIDs) == 0 {
			return Evaluation{}, nil, nil, invalid("rule group name and exact ruleIds are required")
		}
		groupName := strings.ToLower(strings.TrimSpace(group.Name))
		if seenRuleGroups[groupName] {
			return Evaluation{}, nil, nil, invalid("rule group %q has more than one proposed disposition", group.Name)
		}
		seenRuleGroups[groupName] = true
		if err := validateDisposition(group.Reason, group.Owner, group.ExpiresAt); err != nil {
			return Evaluation{}, nil, nil, err
		}
		ids := uniqueIDs(group.RuleIDs)
		if len(ids) != len(group.RuleIDs) {
			return Evaluation{}, nil, nil, invalid("rule group %q contains duplicate rule IDs", group.Name)
		}
		for _, id := range ids {
			protected, found := rules[id]
			if !found {
				return Evaluation{}, nil, nil, invalid("rule group %q names unknown rule ID %q", group.Name, id)
			}
			if protected {
				return Evaluation{}, nil, nil, invalid("rule %q is a critical or potentially gating finding and cannot be suppressed", id)
			}
		}
		key := "rule-group:" + strings.TrimSpace(group.Name)
		if !group.ExpiresAt.After(now) {
			expired = append(expired, key)
			continue
		}
		for _, id := range ids {
			if suppressed[id] {
				return Evaluation{}, nil, nil, invalid("rule %q appears in more than one active group", id)
			}
			suppressed[id] = true
		}
		active = append(active, key)
	}
	result := evaluate(receipt, &decision{disabled: disabled, suppressed: suppressed}, proposal.Revision)
	sort.Strings(active)
	sort.Strings(expired)
	return result, active, expired, nil
}

// observedRules indexes exact rule IDs and marks each rule protected if any
// compared receipt contains a blocking or potentially blocking occurrence.
func observedRules(receipts ...Receipt) map[string]bool {
	rules := map[string]bool{}
	for _, receipt := range receipts {
		for _, phase := range receipt.Phases {
			for _, finding := range phase.Findings {
				id := finding.RuleID
				rules[id] = rules[id] || finding.Gating || finding.Critical || findingGatingUnknown(phase, finding)
			}
		}
	}
	return rules
}

// A phase-level decision that the provider gate did not apply is enough to
// rule out high-confidence gating. An applied gate only resolves individual
// findings when the artifact carries its complete occurrence attribution.
func findingGatingUnknown(phase Phase, finding Finding) bool {
	return !finding.Gating && finding.Severity == "error" &&
		(!phase.PolicyKnown ||
			phase.Policy.ResultGating == "high_confidence_gating" &&
				(phase.ProviderGateApplied == nil || *phase.ProviderGateApplied && len(phase.ProviderGateFindingIDs) == 0))
}

type decision struct {
	disabled   map[string]bool
	suppressed map[string]bool
}

func evaluate(receipt Receipt, change *decision, revision string) Evaluation {
	result := Evaluation{PolicyRevision: revision, Verdict: "pass"}
	if change == nil {
		change = &decision{}
	}
	for _, gap := range []struct {
		missing bool
		code    string
	}{
		{receipt.FindingsArtifact.State != "available", "findings artifact unavailable"},
		{!receipt.Identity.SourceStable, "source stability unverified"},
		{receipt.Identity.EvidenceTier == "degraded", "evidence tier degraded"},
		{receipt.Identity.TreeDigest == "", "tree digest missing"},
		{receipt.Identity.PhaseSetDigest == "", "phase-set digest missing"},
		{receipt.Identity.DescriptorSnapshotDigest == "", "descriptor snapshot digest missing"},
	} {
		if gap.missing {
			result.EvidenceGaps = append(result.EvidenceGaps, gap.code)
		}
	}
	type resolvedPhase struct {
		Name                                     string
		Required, Optional, PolicyKnown, Omitted bool
		Policy                                   PhasePolicy
	}
	policy := struct {
		Version           int
		DescriptorDigest  string
		Phases            []resolvedPhase
		SuppressedRuleIDs []string
	}{Version: 2, DescriptorDigest: receipt.Identity.DescriptorSnapshotDigest, SuppressedRuleIDs: sortedKeys(change.suppressed)}
	phaseOutcomeFailed := false
	for _, phase := range receipt.Phases {
		name := normalize(phase.Name)
		status := normalize(phase.Status)
		if status == phasepolicy.StatusMissing {
			result.EvidenceGaps = append(result.EvidenceGaps, "planned phase result missing: "+name)
		}
		policy.Phases = append(policy.Phases, resolvedPhase{
			Name: name, Required: phase.Required, Optional: phase.Optional,
			PolicyKnown: phase.PolicyKnown, Omitted: change.disabled[name], Policy: phase.Policy,
		})
		for _, finding := range phase.Findings {
			if findingGatingUnknown(phase, finding) {
				result.EvidenceGaps = append(result.EvidenceGaps, "finding gating unverified: "+name)
				break
			}
		}
		if change.disabled[name] {
			result.DisabledOptional = append(result.DisabledOptional, phase.Name)
			executed := (status == "passed" || status == "failed") && !phase.CacheHit && phase.CacheSourceRunID == ""
			if !executed && status != "missing" {
				result.EvidenceGaps = append(result.EvidenceGaps, "omitted phase has no fresh execution: "+name)
			}
			if executed && receipt.FindingsArtifact.State == "available" && phase.DurationMS > 0 {
				result.OmittedPhaseDurationMS += phase.DurationMS
			} else {
				result.OmittedPhaseDurationUnavailable = append(result.OmittedPhaseDurationUnavailable, phase.Name)
			}
			for _, finding := range phase.Findings {
				if finding.Gating || finding.Critical {
					result.OmittedBlockingIDs = append(result.OmittedBlockingIDs, finding.RuleID)
					result.BlockingRuleIDs = append(result.BlockingRuleIDs, finding.RuleID)
				} else {
					result.OmittedAdvisoryIDs = append(result.OmittedAdvisoryIDs, finding.RuleID)
				}
			}
			continue
		}
		result.SelectedPhases = append(result.SelectedPhases, phase.Name)
		phaseVerdict := phasepolicy.SuiteVerdictForExecution([]phasepolicy.ExecutionInput{{
			Phase: name, Status: status, Policy: phase.Policy,
		}})
		switch phaseVerdict {
		case phasepolicy.SuiteVerdictFail:
			phaseOutcomeFailed = true
			if phase.Required {
				result.FailedRequired = append(result.FailedRequired, phase.Name)
			}
		case phasepolicy.SuiteVerdictPartial, phasepolicy.SuiteVerdictNotEvaluated:
			if phase.Required {
				result.MissingRequired = append(result.MissingRequired, phase.Name)
				if status != phasepolicy.StatusMissing {
					result.EvidenceGaps = append(result.EvidenceGaps, "required phase outcome unavailable: "+name)
				}
			} else if status != phasepolicy.StatusMissing {
				result.EvidenceGaps = append(result.EvidenceGaps, "optional phase outcome unavailable: "+name)
			}
		}
		if !phase.PolicyKnown {
			result.UnknownPolicyPhases = append(result.UnknownPolicyPhases, phase.Name)
			result.EvidenceGaps = append(result.EvidenceGaps, "phase policy unknown: "+name)
		}
		for _, finding := range phase.Findings {
			if change.suppressed[finding.RuleID] {
				result.SuppressedRuleIDs = append(result.SuppressedRuleIDs, finding.RuleID)
				continue
			}
			if finding.Gating || finding.Critical {
				result.BlockingRuleIDs = append(result.BlockingRuleIDs, finding.RuleID)
			}
		}
	}
	result.EvidenceUnavailable = len(result.EvidenceGaps) > 0
	sort.Strings(result.FailedRequired)
	sort.Strings(result.SelectedPhases)
	sort.Strings(result.DisabledOptional)
	sort.Strings(result.MissingRequired)
	result.SuppressedRuleIDs = uniqueSorted(result.SuppressedRuleIDs)
	result.OmittedAdvisoryIDs = uniqueSorted(result.OmittedAdvisoryIDs)
	result.OmittedBlockingIDs = uniqueSorted(result.OmittedBlockingIDs)
	result.BlockingRuleIDs = uniqueSorted(result.BlockingRuleIDs)
	if len(result.BlockingRuleIDs) > 0 || len(result.FailedRequired) > 0 || phaseOutcomeFailed {
		result.Verdict = "fail"
	} else if strings.EqualFold(receipt.Identity.RunStatus, "failed") {
		result.Verdict = "fail"
	} else if len(result.MissingRequired) > 0 || len(result.DisabledOptional) > 0 || len(result.UnknownPolicyPhases) > 0 || result.EvidenceUnavailable || !strings.EqualFold(receipt.Identity.RunStatus, "passed") {
		result.Verdict = "incomplete"
	}
	// The digest binds policy inputs, without run outcomes, timings, or the
	// proposal name. JSON frames arbitrary IDs without delimiter ambiguity.
	policyMaterial, _ := json.Marshal(policy)
	digest := sha256.Sum256(policyMaterial)
	result.PolicyDigest = "sha256:" + hex.EncodeToString(digest[:])
	return result
}

func validateReceipt(receipt Receipt) error {
	if strings.TrimSpace(receipt.Identity.Scenario) == "" || strings.TrimSpace(receipt.Identity.RunID) == "" || len(receipt.Identity.PlannedPhases) == 0 || len(receipt.Phases) == 0 {
		return invalid("owning run receipt requires scenario, runId, planned phases, and phase projections")
	}
	if len(receipt.Phases) != len(receipt.Identity.PlannedPhases) {
		return invalid("phase projections must cover the frozen plan exactly")
	}
	seen := map[string]bool{}
	for i, phase := range receipt.Phases {
		name := normalize(phase.Name)
		if name == "" || seen[name] {
			return invalid("phase names must be non-empty and unique")
		}
		if name != normalize(receipt.Identity.PlannedPhases[i]) {
			return invalid("phase projection %q does not match frozen plan entry %q at position %d", phase.Name, receipt.Identity.PlannedPhases[i], i+1)
		}
		seen[name] = true
		if phase.PolicyKnown && phase.Required && phase.Optional {
			return invalid("phase %q cannot be both required and optional", phase.Name)
		}
		if phase.DurationMS < 0 {
			return invalid("phase %q has negative duration", phase.Name)
		}
		if phase.Status == "" {
			return invalid("phase %q has no status", phase.Name)
		}
		if !phasepolicy.IsKnownExecutionStatus(phase.Status) {
			return invalid("phase %q has unknown status %q", phase.Name, phase.Status)
		}
		for _, finding := range phase.Findings {
			if strings.TrimSpace(finding.RuleID) == "" {
				return invalid("phase %q contains a finding without a stable ruleId", phase.Name)
			}
			if finding.Viewport != nil && !finding.Viewport.valid() {
				return invalid("phase %q contains an invalid finding viewport", phase.Name)
			}
		}
	}
	return nil
}

func validateDisposition(reason, owner string, expires time.Time) error {
	if strings.TrimSpace(reason) == "" || strings.TrimSpace(owner) == "" || expires.IsZero() {
		return invalid("each disposition requires a reason, owner, and expiry")
	}
	return nil
}

func uniqueIDs(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	return out
}

func uniqueSorted(values []string) []string {
	out := uniqueIDs(values)
	sort.Strings(out)
	return out
}

func sortedKeys(values map[string]bool) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func normalize(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalidInput, fmt.Sprintf(format, args...))
}

func Decode[T any](raw []byte) (T, error) {
	var value T
	if err := json.Unmarshal(raw, &value); err != nil {
		return value, fmt.Errorf("decode policy replay input: %w", err)
	}
	return value, nil
}
