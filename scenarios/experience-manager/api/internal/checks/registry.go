package checks

import (
	"time"

	"experience-manager/internal/attestation"
	"experience-manager/internal/reconcile"
)

// RegistryDeps wires runtime seams needed by checks.
type RegistryDeps struct {
	RepoRoot               string
	EvidenceRepository     reconcile.EvidenceRepository
	Capturer               reconcile.Capturer
	GeometryEvaluator      reconcile.GeometryEvaluator
	AttestationRepository  attestation.Repository
	AttestationCurrentTime func() time.Time
}

// Registry returns the registered experience checks in run order.
func Registry(deps ...RegistryDeps) []Check {
	var d RegistryDeps
	if len(deps) > 0 {
		d = deps[0]
	}
	return []Check{
		BASReferenceCheck{},
		StateCoverageCheck{},
		OracleCoverageCheck{},
		attestation.Check{Repository: d.AttestationRepository, Now: d.AttestationCurrentTime},
		reconcile.Check{RepoRoot: d.RepoRoot, Capturer: d.Capturer, Repository: d.EvidenceRepository, GeometryEvaluator: d.GeometryEvaluator},
	}
}
