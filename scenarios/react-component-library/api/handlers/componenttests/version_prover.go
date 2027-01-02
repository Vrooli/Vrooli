package componenttests

import (
	"context"
	"fmt"
	"strings"

	"react-component-library/internal/catalogcoverage"
	"react-component-library/internal/components"
	domain "react-component-library/internal/componenttests"
)

// VersionProver is the publish path's seam to the component-test service. It
// runs the same runner and report repository as the RunComponentTest RPC, so
// a proof made at publish is the report the evidence gates later read.
type VersionProver struct{ handler *connectHandler }

// NewVersionProver builds a prover over the production browser executor.
func NewVersionProver(db sqlExecutor, assets components.Service, sourceRoot string) *VersionProver {
	return NewVersionProverWithExecutor(db, assets, sourceRoot, domain.NewBASCaptureExecutor())
}

// NewVersionProverWithExecutor keeps the browser boundary explicit for tests.
func NewVersionProverWithExecutor(db sqlExecutor, assets components.Service, sourceRoot string, executor domain.StoryExecutor) *VersionProver {
	return &VersionProver{handler: &connectHandler{
		service:    newDomainService(db, assets, sourceRoot, executor),
		assets:     assets,
		evidence:   catalogcoverage.NewEvidenceStore(db),
		sourceRoot: sourceRoot,
	}}
}

// ProveVersion component-tests one version. Release evidence is recorded in
// the catalog evidence store; a prerelease draft's is not, because a draft is
// not a catalog release and must not certify one.
func (p *VersionProver) ProveVersion(ctx context.Context, libraryID, version string) (components.VersionProof, error) {
	componentID, err := p.handler.resolveComponentID(ctx, libraryID)
	if err != nil {
		return components.VersionProof{}, err
	}
	report, reused, err := p.handler.service.RunWithReuse(ctx, domain.Request{ComponentID: componentID, Version: version})
	if err != nil {
		return components.VersionProof{}, err
	}
	if !strings.Contains(version, "-") {
		if err := p.handler.recordContractEvidence(ctx, report); err != nil {
			return components.VersionProof{}, err
		}
	}
	proof := components.VersionProof{Passed: report.Verdict == domain.VerdictPassed, ReportID: report.ID, Reused: reused}
	proof.VerifyCurrent = func(ctx context.Context) error {
		if p.handler.service.Currency(ctx)(report).Current {
			return nil
		}
		return components.ErrDraftProofFailed{
			LibraryID: libraryID, Version: version, ReportID: report.ID,
			Failures: []string{"draft or browser validation inputs changed before publication"},
		}
	}
	for _, result := range report.Results {
		if result.Verdict == domain.VerdictPassed {
			continue
		}
		subject := string(result.Stage)
		if result.Subject != "" {
			subject += " " + result.Subject
		}
		proof.Failures = append(proof.Failures, fmt.Sprintf("%s: %s", subject, strings.TrimSpace(result.Message)))
	}
	return proof, nil
}

var _ components.VersionProver = (*VersionProver)(nil)
