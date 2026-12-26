package readiness

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"time"
)

type RampEvidence struct {
	Target      string
	Platform    string
	OS          string
	Ramp        string
	Disposition string
	RunID       string
	Reference   string
}

type RampEvidenceResolver interface {
	ListRampEvidence(context.Context, string, string) ([]RampEvidence, error)
}

type RampEvidenceProducer struct {
	Resolver RampEvidenceResolver
	Now      func() time.Time
}

func (p RampEvidenceProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "ramp-evidence-complete" || criterion.ProducerBinding() != "deployment-manager.evidence.coverage" {
		return EvidenceItem{}, fmt.Errorf("ramp evidence producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("ramp evidence resolver is not configured")
	}
	rows, err := p.Resolver.ListRampEvidence(ctx, identity.ProfileID, identity.CandidateCommit)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("list target evidence: %w", err)
	}
	usable := make([]RampEvidence, 0, len(rows))
	for _, row := range rows {
		if strings.TrimSpace(row.RunID) == "" {
			continue
		}
		usable = append(usable, row)
	}
	missing := make([]string, 0)
	failed := make([]string, 0)
	runs := make([]string, 0, len(identity.Targets))
	usedRows := make(map[int]struct{}, len(identity.Targets))
	for _, target := range identity.Targets {
		row, rowIndex, ok := matchingRampEvidence(usable, target, usedRows)
		if !ok {
			missing = append(missing, target)
			continue
		}
		usedRows[rowIndex] = struct{}{}
		if strings.ToLower(strings.TrimSpace(row.Disposition)) != "passed" {
			failed = append(failed, target)
			continue
		}
		runs = append(runs, row.RunID)
	}
	observedAt := time.Now().UTC()
	if p.Now != nil {
		observedAt = p.Now().UTC()
	}
	status := SignalPassed
	detail := fmt.Sprintf("current target evidence covers %d declared target(s)", len(identity.Targets))
	if len(missing) > 0 || len(failed) > 0 {
		status = SignalFailed
		parts := make([]string, 0, 2)
		if len(missing) > 0 {
			parts = append(parts, "missing="+strings.Join(missing, ","))
		}
		if len(failed) > 0 {
			parts = append(parts, "failed="+strings.Join(failed, ","))
		}
		detail = "target evidence coverage is incomplete: " + strings.Join(parts, "; ")
	}
	return EvidenceItem{
		CriterionID: criterion.ID, Status: status, Applicability: "applicable",
		Producer: "deployment-manager", ProducerVersion: "ramp-evidence-v1",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest,
		Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt,
		Reference: "evidence:" + identity.ProfileID + ":" + identity.CandidateCommit + ":" + strings.Join(runs, ","), Detail: detail,
	}, nil
}

func matchingRampEvidence(rows []RampEvidence, declared string, used map[int]struct{}) (RampEvidence, int, bool) {
	declared = strings.ToLower(strings.TrimSpace(declared))
	for index, row := range rows {
		if _, alreadyUsed := used[index]; alreadyUsed {
			continue
		}
		for _, candidate := range []string{row.Target, row.Platform, row.OS, row.Ramp} {
			candidate = strings.ToLower(strings.TrimSpace(candidate))
			if candidate != "" && (declared == candidate || strings.HasPrefix(declared, candidate+"-")) {
				return row, index, true
			}
		}
	}
	return RampEvidence{}, -1, false
}
