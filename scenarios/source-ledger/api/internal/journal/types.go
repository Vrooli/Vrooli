package journal

import (
	"time"

	"source-ledger/internal/sourcepolicy"

	sharedv1 "github.com/vrooli/vrooli/packages/proto/gen/go/source-ledger/v1/shared"
)

const UnclassifiedFacet = "unclassified"

type (
	Entry struct {
		ID, Scope, Body, FacetID, Kind, ImportKey string
		Evidence, RoutingHint                     string
		ExpectedLatest                            *string
		RequestKey                                string
		Existing                                  bool
		Attribution                               Attribution
		Source                                    sourcepolicy.Reference
		Submitter                                 sourcepolicy.Submitter
		Trust                                     sharedv1.TrustState
		Import                                    ImportProvenance
		Correlation                               Correlation
		FacetTexts                                []FacetText
		CreatedAt                                 time.Time
		initialFacetActor                         string
	}
	RetryItem struct {
		ID, Reason string
		// Attempts is how many times this job has been deferred. It bounds the
		// number of retries so a job the classifier can never place is retired
		// instead of being retried forever.
		Attempts int
		Entry    Entry
	}
	RetryResult struct {
		Processed, Deferred, AlreadyResolved, Retired int
	}
	Attribution      struct{ ActorID, ActorKind, SourceRuntime, VerificationStatus, HarnessSessionID, HarnessKind string }
	ImportProvenance struct {
		Harness, Path string
		ImportedAt    time.Time
	}
	Correlation struct{ RunID, WorkflowExecutionID, ActorKind string }
	FacetText   struct {
		ID, Kind, Text, EmbeddingRef string
		Vector                       []float64
	}
)

func (e Entry) matchesReplay(existing Entry) bool {
	if e.isDenominatorReviewReceipt() && (e.Attribution.ActorID != existing.Attribution.ActorID ||
		e.Attribution.ActorKind != existing.Attribution.ActorKind || e.Attribution.VerificationStatus != existing.Attribution.VerificationStatus) {
		return false
	}
	return e.Body == existing.Body && e.Kind == existing.Kind &&
		e.Evidence == existing.Evidence && e.RoutingHint == existing.RoutingHint && e.Source == existing.Source
}
