// Package doccontract defines the shared phase remediation document structure.
package doccontract

// RequiredDocHeadings is the fixed remediation-doc skeleton every phase's
// docs.path target must contain (Phase Capability Contract). The headings are
// the remediation question-space an agent walks when a finding fires; keeping
// them uniform lets a doc-search topic resolve to the exact section with no
// per-phase glue. See scenarios/test-genie/docs/concepts/phase-capability-contract.md.
var RequiredDocHeadings = []string{
	"North Star",
	"The rungs and their gates",
	"What each finding means",
	"The canonical fix",
	"How to verify",
}
