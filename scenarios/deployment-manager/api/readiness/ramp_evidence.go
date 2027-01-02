package readiness

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/vrooli/api-core/targetmodel"
	deliveryramp "github.com/vrooli/vrooli/packages/delivery-ramp-go"
)

const (
	RampCoverageBinding      = "deployment-manager.evidence.coverage"
	DesktopDeliveryCriterion = "platform-delivery-proven"
	DesktopDeliveryBinding   = "scenario-to-desktop.evidence.readiness"
)

func WindowsDeliveryRequired(id ReviewIdentity) bool {
	for _, target := range id.Targets {
		if platform, _, _ := targetmodel.ProjectDesktopPlatform(target); platform == "windows" {
			return true
		}
	}
	return false
}

// RampEvidence is one target observation resolved against the requested
// candidate. Windows scopes contribute independent run IDs to that target.
type RampEvidence struct {
	Target                 string
	Disposition            string
	Reason                 string
	RunID                  string
	RunIDs                 []string
	CandidateID            string
	ArtifactManifestDigest string
	ObservedAt             time.Time
}

type RampEvidenceResolver interface {
	ListRampEvidence(context.Context, ReviewIdentity) ([]RampEvidence, error)
}

type RampEvidenceProducer struct {
	Resolver RampEvidenceResolver
	Now      func() time.Time
}

func (p RampEvidenceProducer) Collect(ctx context.Context, identity ReviewIdentity, criterion Item) (EvidenceItem, error) {
	if criterion.ID != "ramp-evidence-complete" || criterion.ProducerBinding() != RampCoverageBinding {
		return EvidenceItem{}, fmt.Errorf("ramp evidence producer cannot collect criterion %q", criterion.ID)
	}
	if p.Resolver == nil {
		return EvidenceItem{}, fmt.Errorf("ramp evidence resolver is not configured")
	}
	rows, err := p.Resolver.ListRampEvidence(ctx, identity)
	if err != nil {
		return EvidenceItem{}, fmt.Errorf("list target evidence: %w", err)
	}
	// The resolver returns newest first. Match only the complete delivery ID.
	// A newer failure cannot be skipped in favour of an earlier pass.
	current := make(map[string]RampEvidence, len(rows))
	for _, row := range rows {
		if _, seen := current[row.Target]; !seen && row.Target != "" {
			current[row.Target] = row
		}
	}
	var runs, missing, failed []string
	var observedAt time.Time
	seen := make(map[string]bool)
	for _, id := range identity.Targets {
		row, ok := current[id]
		if !ok || seen[id] || strings.TrimSpace(id) == "" {
			missing = append(missing, id)
			continue
		}
		seen[id] = true
		if !row.ObservedAt.IsZero() && (observedAt.IsZero() || row.ObservedAt.Before(observedAt)) {
			observedAt = row.ObservedAt
		}
		ids := row.RunIDs
		if len(ids) == 0 && row.RunID != "" {
			ids = []string{row.RunID}
		}
		for _, runID := range ids {
			if strings.TrimSpace(runID) == "" {
				row.Reason = "missing_run"
				continue
			}
			runs = append(runs, url.QueryEscape(runID))
		}
		if len(ids) == 0 && row.Reason == "" {
			row.Reason = "missing_run"
		}
		if identity.CandidateID != "" && row.Reason == "" {
			if row.CandidateID != identity.CandidateID || row.ArtifactManifestDigest != identity.ArtifactDigest {
				row.Reason = "candidate_identity_mismatch"
			}
			if row.ObservedAt.IsZero() {
				row.Reason = "missing_observation_time"
			}
		}
		if row.Reason != "" {
			failed = append(failed, id+" ("+row.Reason+")")
		} else if row.Disposition != "passed" {
			failed = append(failed, id)
		}
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
		if p.Now != nil {
			observedAt = p.Now().UTC()
		}
	}
	status := SignalPassed
	detail := fmt.Sprintf("current target evidence covers %d declared target(s)", len(identity.Targets))
	if len(identity.Targets) == 0 {
		status, detail = SignalFailed, "no release targets were declared"
	} else if len(missing) > 0 || len(failed) > 0 {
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
		CriterionID: criterion.ID, Status: status, Applicability: "applicable", Producer: "deployment-manager", ProducerVersion: "ramp-evidence-v2",
		CandidateCommit: identity.CandidateCommit, ArtifactDigest: identity.ArtifactDigest, Target: strings.Join(identity.Targets, ","), Environment: identity.Channel,
		PolicyVersion: identity.PolicyVersion, ObservedAt: observedAt.UTC(),
		Reference: "evidence:" + url.QueryEscape(identity.ProfileID) + ":" + url.QueryEscape(identity.CandidateCommit) + ":" + strings.Join(runs, ","), Detail: detail,
	}, nil
}

// RecheckRampEvidence protects the interval between preparation, the human
// decision and promotion. A new measurement requires its own review.
func RecheckRampEvidence(ctx context.Context, producer EvidenceProducer, policy Checklist, review Review, retained []EvidenceItem) error {
	return recheckMeasurement(ctx, producer, policy, review, retained, "ramp-evidence-complete")
}

func recheckCurrentEvidence(ctx context.Context, producers map[string]EvidenceProducer, policy Checklist, review Review, retained []EvidenceItem) error {
	if err := RecheckRampEvidence(ctx, producers[RampCoverageBinding], policy, review, retained); err != nil {
		return err
	}
	if WindowsDeliveryRequired(review.Identity) {
		if err := recheckMeasurement(ctx, producers[DesktopDeliveryBinding], policy, review, retained, DesktopDeliveryCriterion); err != nil {
			return err
		}
	}
	return recheckMeasurement(ctx, producers[deliveryramp.DesktopQualificationBinding], policy, review, retained, deliveryramp.DesktopQualificationCriterion)
}

func recheckMeasurement(ctx context.Context, producer EvidenceProducer, policy Checklist, review Review, retained []EvidenceItem, id string) error {
	criterion, ok := policy.ByID()[id]
	if !ok || review.Identity.CandidateID == "" {
		return nil
	}
	for _, prior := range retained {
		if prior.CriterionID != criterion.ID {
			continue
		}
		if criterion.Applicability == "packaged_platform" && !WindowsDeliveryRequired(review.Identity) && prior.Status == SignalNotApplicable && prior.Applicability == "not_applicable" {
			return nil
		}
		if prior.Status != SignalPassed {
			return fmt.Errorf("release target evidence has not passed")
		}
		if producer == nil {
			return fmt.Errorf("current target evidence is unavailable")
		}
		current, err := producer.Collect(ctx, review.Identity, criterion)
		if err != nil {
			return err
		}
		if current.Status != SignalPassed {
			return fmt.Errorf("release target evidence is blocked: %s", current.Detail)
		}
		if current.Reference != prior.Reference || current.ArtifactDigest != prior.ArtifactDigest || !current.ObservedAt.Equal(prior.ObservedAt) {
			return fmt.Errorf("release target evidence has changed since review. Prepare the current observations")
		}
		return nil
	}
	return fmt.Errorf("release target evidence is missing")
}
