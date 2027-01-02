package policy

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"time"
)

// pairAudit compares replay on a predetermined pair. Repeatability on retained
// artifacts cannot establish a miss rate between independently exposed builds.
type pairAudit struct {
	TreeDigest          string                    `json:"treeDigest"`
	RunIDs              []string                  `json:"runIds"`
	Status              string                    `json:"status"`
	Reason              string                    `json:"reason,omitempty"`
	ReasonDetail        string                    `json:"reasonDetail,omitempty"`
	Replays             []ReplayReport            `json:"replays,omitempty"`
	RetainedWallClock   []retainedDuration        `json:"retainedWallClock,omitempty"`
	PhaseDifferences    []pairedPhaseDifference   `json:"phaseDifferences,omitempty"`
	FindingsDifferences []pairedFindingDifference `json:"findingsDifferences,omitempty"`
}

type retainedDuration struct {
	RunID      string `json:"runId"`
	DurationMS *int64 `json:"durationMs"`
}

type pairedPhaseDifference struct {
	Phase       string `json:"phase"`
	LeftStatus  string `json:"leftStatus,omitempty"`
	RightStatus string `json:"rightStatus,omitempty"`
}

type pairedFindingDifference struct {
	Phase           string           `json:"phase"`
	RuleID          string           `json:"ruleId"`
	Severity        string           `json:"severity"`
	StableID        string           `json:"stableId,omitempty"`
	GateDisposition string           `json:"gateDisposition"`
	Viewport        *FindingViewport `json:"viewport,omitempty"`
	LeftCount       int              `json:"leftCount"`
	RightCount      int              `json:"rightCount"`
}

func auditCandidatePair(target string, group pairCandidate, proposal Proposal, now time.Time, load func(string) (Receipt, error)) pairAudit {
	audit := pairAudit{TreeDigest: group.TreeDigest, RunIDs: group.RunIDs[:2], Status: "incomplete"}
	receipts := make([]Receipt, 0, len(audit.RunIDs))
	for _, id := range audit.RunIDs {
		receipt, err := load(id)
		if err != nil {
			audit.Reason = "run_receipt_unavailable"
			if errors.Is(err, ErrInvalidInput) {
				audit.Reason = "invalid_run_receipt"
				audit.ReasonDetail = err.Error()
			}
			return audit
		}
		identity := receipt.Identity
		observed := pairSource{
			TreeDigest: identity.TreeDigest, CaptureProfile: identity.CaptureProfile, SourceScope: identity.SourceScope, PhaseSetDigest: identity.PhaseSetDigest,
			DescriptorSnapshotDigest: identity.DescriptorSnapshotDigest, ConfigurationFingerprint: identity.ConfigurationFingerprint,
			EvidenceTier: identity.EvidenceTier,
		}
		if identity.RunID != id || normalizeTarget(identity.Scenario) != normalizeTarget(target) || !identity.SourceStable || identity.CompletedAt == "" ||
			(identity.RunStatus != "passed" && identity.RunStatus != "failed") || observed != group.pairSource {
			audit.Reason = "run_identity_changed"
			return audit
		}
		if err := validateReceipt(receipt); err != nil {
			audit.Reason = "invalid_run_receipt"
			audit.ReasonDetail = err.Error()
			return audit
		}
		receipts = append(receipts, receipt)
		audit.RetainedWallClock = append(audit.RetainedWallClock, retainedRunDuration(identity))
	}
	rules := observedRules(receipts...)
	for _, receipt := range receipts {
		replay, err := replayWithRules(receipt, proposal, now, rules)
		if err != nil {
			audit.Reason = "invalid_proposal"
			audit.ReasonDetail = err.Error()
			return audit
		}
		audit.Replays = append(audit.Replays, replay)
	}
	for _, replay := range audit.Replays {
		if replay.FindingsArtifact.State != "available" || replay.Baseline.Verdict == "incomplete" ||
			replay.Baseline.EvidenceUnavailable || replay.Proposed.EvidenceUnavailable || !replay.Rollback.Verified {
			audit.Reason = "incomplete_replay_evidence"
			return audit
		}
	}
	for _, replay := range audit.Replays {
		for _, phase := range replay.Phases {
			if phase.CacheHit || phase.CacheSourceRunID != "" {
				audit.Reason = "reused_phase_evidence"
				audit.ReasonDetail = fmt.Sprintf("Run %s used cached evidence for phase %s", replay.SourceIdentity.RunID, phase.Name)
				if phase.CacheSourceRunID != "" {
					audit.ReasonDetail += " from run " + phase.CacheSourceRunID
				}
				return audit
			}
		}
	}
	left, right := audit.Replays[0], audit.Replays[1]
	audit.PhaseDifferences = comparePhaseStatuses(left.Phases, right.Phases)
	audit.FindingsDifferences = compareFindingReferences(left.Findings, right.Findings)
	if len(audit.PhaseDifferences) != 0 || len(audit.FindingsDifferences) != 0 ||
		!sameReplayOutcome(left.Baseline, right.Baseline) || !sameReplayOutcome(left.Proposed, right.Proposed) {
		audit.Status = "different"
		return audit
	}
	audit.Status = "same"
	return audit
}

func sameReplayOutcome(a, b Evaluation) bool {
	return a.Verdict == b.Verdict && a.PolicyDigest == b.PolicyDigest &&
		slices.Equal(a.BlockingRuleIDs, b.BlockingRuleIDs) &&
		slices.Equal(a.OmittedBlockingIDs, b.OmittedBlockingIDs) &&
		slices.Equal(a.OmittedAdvisoryIDs, b.OmittedAdvisoryIDs) &&
		slices.Equal(a.SuppressedRuleIDs, b.SuppressedRuleIDs) &&
		slices.Equal(a.FailedRequired, b.FailedRequired)
}

func retainedRunDuration(identity SourceIdentity) retainedDuration {
	duration := retainedDuration{RunID: identity.RunID}
	start, errStart := time.Parse(time.RFC3339Nano, identity.StartedAt)
	end, errEnd := time.Parse(time.RFC3339Nano, identity.CompletedAt)
	if errStart == nil && errEnd == nil && !end.Before(start) {
		ms := end.Sub(start).Milliseconds()
		duration.DurationMS = &ms
	}
	return duration
}

func comparePhaseStatuses(left, right []PhaseEvidence) []pairedPhaseDifference {
	byPhase := map[string]pairedPhaseDifference{}
	for _, phase := range left {
		byPhase[phase.Name] = pairedPhaseDifference{Phase: phase.Name, LeftStatus: phase.Status}
	}
	for _, phase := range right {
		diff := byPhase[phase.Name]
		diff.Phase, diff.RightStatus = phase.Name, phase.Status
		byPhase[phase.Name] = diff
	}
	var differences []pairedPhaseDifference
	for _, difference := range byPhase {
		if difference.LeftStatus != difference.RightStatus {
			differences = append(differences, difference)
		}
	}
	sort.Slice(differences, func(i, j int) bool { return differences[i].Phase < differences[j].Phase })
	return differences
}

func compareFindingReferences(left, right []FindingReference) []pairedFindingDifference {
	type findingIdentity struct {
		phase, rule, severity, stableID, gateDisposition string
		viewport                                         FindingViewport
	}
	index := func(findings []FindingReference) map[findingIdentity]int {
		counts := map[findingIdentity]int{}
		for _, finding := range findings {
			ids := finding.StableIDs
			if len(ids) == 0 {
				ids = []string{""}
			}
			for _, id := range ids {
				identity := findingIdentity{phase: finding.Phase, rule: finding.RuleID, severity: finding.Severity, stableID: id, gateDisposition: finding.GateDisposition}
				if finding.Viewport != nil {
					identity.viewport = *finding.Viewport
				}
				counts[identity]++
			}
		}
		return counts
	}
	difference := func(key findingIdentity, left, right int) pairedFindingDifference {
		diff := pairedFindingDifference{Phase: key.phase, RuleID: key.rule, Severity: key.severity, StableID: key.stableID,
			GateDisposition: key.gateDisposition, LeftCount: left, RightCount: right}
		if key.viewport.Profile != "" {
			diff.Viewport = &key.viewport
		}
		return diff
	}
	oldCounts, newCounts := index(left), index(right)
	var differences []pairedFindingDifference
	for key, previous := range oldCounts {
		current := newCounts[key]
		if previous != current {
			differences = append(differences, difference(key, previous, current))
		}
		delete(newCounts, key)
	}
	for key, current := range newCounts {
		differences = append(differences, difference(key, 0, current))
	}
	sort.Slice(differences, func(i, j int) bool {
		a, b := differences[i], differences[j]
		return slices.Compare([]string{a.Phase, a.RuleID, a.Severity, a.StableID, a.GateDisposition, a.Viewport.label()}, []string{b.Phase, b.RuleID, b.Severity, b.StableID, b.GateDisposition, b.Viewport.label()}) < 0
	})
	return differences
}
