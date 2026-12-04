package components

import (
	"context"
	"fmt"
	"strings"
)

// A release is published with the browser evidence of the exact bytes it
// froze. The draft's component test cannot stand in for the release's: a
// report is keyed by the version's source revision, and publishing changes
// that revision (the manifest, the version stamp in the source header and the
// stylesheet key all differ), so a copied report would claim a measurement of
// bytes that were never rendered. Publishing therefore proves the draft before
// it freezes it, and proves the release after, with the same prover.

// VersionProof is the outcome of component-testing one version.
type VersionProof struct {
	// Passed is true only for a report with every result passed; a failed or
	// blocked (unmeasured) report is not evidence.
	Passed   bool
	ReportID string
	// Reused reports that a current persisted report answered, with no run.
	Reused bool
	// VerifyCurrent rechecks the measured inputs immediately before freezing the draft.
	VerifyCurrent func(context.Context) error
	// Failures names each result that did not pass, as "stage subject: message".
	Failures []string
}

// VersionProver runs (or reuses) the component test for one version of an
// asset, in a real browser, and records its evidence.
type VersionProver interface {
	ProveVersion(ctx context.Context, libraryID, version string) (VersionProof, error)
}

// ErrDraftProofFailed refuses a publish whose draft does not pass its own
// component test. Authored stories that fail in the browser are caught here,
// before the release freezes them.
type ErrDraftProofFailed struct {
	LibraryID string
	Version   string
	ReportID  string
	Failures  []string
}

func (e ErrDraftProofFailed) Error() string {
	const shown = 8
	failures := e.Failures
	more := ""
	if len(failures) > shown {
		more = fmt.Sprintf(" (and %d more)", len(failures)-shown)
		failures = failures[:shown]
	}
	return fmt.Sprintf("component test of %s@%s did not pass (report %s): %s%s; fix the draft and publish again",
		e.LibraryID, e.Version, e.ReportID, strings.Join(failures, "; "), more)
}
