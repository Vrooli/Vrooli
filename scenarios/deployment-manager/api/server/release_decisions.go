package server

import (
	"context"
	"strings"
	"time"

	"deployment-manager/codesigning"
	"deployment-manager/deployments"
	"deployment-manager/releases"

	_ "modernc.org/sqlite"
)

// releaseDecisionReconcileInterval is how often open release decisions are
// checked for a lapsed window, a review approved elsewhere, or a newer release.
const releaseDecisionReconcileInterval = 10 * time.Minute

// systemDecisionClock is the wall-clock the release-decision Raiser uses. A
// dedicated type keeps the operatordecision.Clock dependency explicit at the
// wiring site.
type systemDecisionClock struct{}

func (systemDecisionClock) Now() time.Time { return time.Now() }

// releaseGateLookup adapts the approvals repository's CheckReleaseGate into the
// releases.ReleaseGateLookup closure, flattening the per-target gate status into
// the string-map shape the operator Ask note renders. A lookup error is returned
// so the handler notes the gate as unavailable rather than silently recommending.
func releaseGateLookup(repo deployments.ApprovalsRepository) releases.ReleaseGateLookup {
	return func(ctx context.Context, profileID, commit string) (bool, string, []map[string]string, error) {
		gate, err := repo.CheckReleaseGate(ctx, profileID, commit)
		if err != nil {
			return false, "", nil, err
		}
		if gate == nil {
			return false, "no release gate status is available for this commit", nil, nil
		}
		perTarget := make([]map[string]string, 0, len(gate.Targets))
		for _, t := range gate.Targets {
			perTarget = append(perTarget, map[string]string{
				"target":               t.Target.Ramp,
				"delivery_target":      t.Target.DeliveryTargetID,
				"architecture":         t.Target.Architecture,
				"format":               t.Target.Format,
				"installation_scope":   t.Target.InstallationScope,
				"validation_id":        t.ExpectedValidationID,
				"run_id":               t.EvidenceRunID,
				"reason":               t.Reason,
				"evidence_disposition": t.EvidenceDisposition,
				"approval_status":      t.ApprovalStatus,
			})
		}
		return gate.Ready, gate.Reason, perTarget, nil
	}
}

type signingExpiryLookup struct {
	repo *codesigning.ProxyRepository
}

func (l signingExpiryLookup) LookupSigningExpiry(ctx context.Context, _ string, platform string) (*releases.SigningExpiry, error) {
	if l.repo == nil {
		return nil, nil
	}

	platform = signingPlatform(platform)
	if platform == "" {
		return nil, nil
	}
	certificates, err := l.repo.DiscoverCertificates(ctx, platform)
	if err != nil {
		return nil, err
	}
	earliest := earliestSigningExpiry(certificates)
	if earliest.IsZero() {
		return nil, nil
	}
	return &releases.SigningExpiry{Platform: platform, ExpiresAt: earliest.UTC()}, nil
}

func signingPlatform(platform string) string {
	platform = strings.ToLower(strings.TrimSpace(platform))
	switch {
	case strings.HasPrefix(platform, "win"):
		return codesigning.PlatformWindows
	case strings.HasPrefix(platform, "darwin") || strings.HasPrefix(platform, "mac") || strings.HasPrefix(platform, "osx"):
		return codesigning.PlatformMacOS
	case strings.HasPrefix(platform, "linux"):
		return codesigning.PlatformLinux
	default:
		return ""
	}
}

func earliestSigningExpiry(certificates []codesigning.DiscoveredCertificate) time.Time {
	var earliest time.Time
	for _, certificate := range certificates {
		if !certificate.IsCodeSign || strings.TrimSpace(certificate.ExpiresAt) == "" {
			continue
		}
		expiresAt, parseErr := time.Parse(time.RFC3339, certificate.ExpiresAt)
		if parseErr != nil {
			continue
		}
		if earliest.IsZero() || expiresAt.Before(earliest) {
			earliest = expiresAt
		}
	}
	return earliest
}
