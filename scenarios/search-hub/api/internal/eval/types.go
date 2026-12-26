// Package eval is the domain-scoped home for the search-hub baseline eval
// harness — provider-owned golden suites and the immutable, tagged runs taken
// against them.
//
// Layering mirrors the registry domain:
//
//	Connect handler → Store (validates via Validate, persists)
//	                → Runner (calls a provider, labels cases) → Store.AppendRun
//	                     ↑
//	                     fakes (handler/runner tests) / real SQLite (store tests)
//
// Like the registry, eval does not re-model its proto contract as a separate
// domain struct: an EvalSuite/EvalRun is pure wire data, so the store persists
// the generated proto message directly (a protojson blob plus projected filter
// columns). Validation/normalization (validate.go) and the soft outcome-labeling
// math (runner.go) are the only domain logic.
//
// This domain is a SIBLING of the registry, not a fork of it: a suite references
// a registry provider_id and the runner reuses that provider's Endpoint +
// ResultMapping, so there is zero provider-specific code here either.
package eval

import (
	"context"
	"fmt"
	"time"

	evalv1 "github.com/vrooli/vrooli/packages/proto/gen/go/search-hub/v1/eval"
)

// ListSuitesFilter narrows ListSuites. A zero value means "no filter".
type ListSuitesFilter struct {
	ProviderID string // empty = no filter
}

// ListRunsFilter narrows ListRuns for the history view. SuiteID is required by
// the handler; Tag and Limit are optional. Limit <= 0 means "all".
type ListRunsFilter struct {
	OmitCaseDetails bool // Retain aggregate, config and comparison identity for routing.
	SuiteID         string
	Tag             string // empty = all tags
	Tier            string // empty = all tiers
	Limit           int    // <= 0 = all
}

// CorpusValidationRecord is a durable label-freshness observation retained
// independently of graded runs.
type CorpusValidationRecord struct {
	CreatedAt time.Time
	Result    *evalv1.ValidateCorpusResponse
}

// CorpusValidationReader is optional so existing in-memory Store fakes remain
// source-compatible while production can consume scheduled validation data.
type CorpusValidationReader interface {
	LatestCorpusValidation(context.Context, string) (*CorpusValidationRecord, error)
}

// FixedDenominatorStore persists an independently reviewed exact query/label
// snapshot. Re-freezing is an explicit review operation; suite updates alone
// never shrink or replace the acceptance set.
type FixedDenominatorStore interface {
	FreezeFixedDenominator(context.Context, *evalv1.EvalSuite, string, string) (*evalv1.FixedDenominatorSnapshot, error)
	GetFixedDenominator(context.Context, string) (*evalv1.FixedDenominatorSnapshot, error)
}

// IndependentDenominatorReviewVerifier establishes that a source-owner's
// immutable review receipt is authentic and binds the exact current suite.
// Production freeze operations require this seam; receipt URI shape alone is
// never evidence of review.
type IndependentDenominatorReviewVerifier interface {
	VerifyIndependentDenominatorReview(context.Context, *evalv1.EvalSuite, string, string) error
}

// FixedDenominatorReader is consumed by production eval runners. Test runners
// may omit it to exercise isolated grading behavior without a persistence layer.
type FixedDenominatorReader interface {
	GetFixedDenominator(context.Context, string) (*evalv1.FixedDenominatorSnapshot, error)
}

// RerankCorpusOwnerReceiptVerifier must establish that the receipt came from
// the provider-owned corpus source, not merely that its self-hash is valid.
// Implementations bind the receipt and exact suite bytes to the provider id.
type RerankCorpusOwnerReceiptVerifier interface {
	VerifyRerankCorpusOwnerReceipt(context.Context, *evalv1.EvalSuite, string) error
}

type RerankCorpusOwnerReceiptVerifierFunc func(context.Context, *evalv1.EvalSuite, string) error

func (f RerankCorpusOwnerReceiptVerifierFunc) VerifyRerankCorpusOwnerReceipt(ctx context.Context, suite *evalv1.EvalSuite, receiptSHA256 string) error {
	return f(ctx, suite, receiptSHA256)
}

// VerifiedRerankCorpusOwnerReceipt is minted only after the configured owner
// source verifier accepts the exact receipt digest. Its fields stay private so
// an API caller cannot manufacture qualification evidence from receipt JSON.
type VerifiedRerankCorpusOwnerReceipt struct {
	receiptSHA256 string
	verified      bool
}

// ErrInvalidSuite is the typed sentinel returned by Validate (and propagated by
// Store.UpsertSuite) when a suite fails validation. Handlers translate via
// errors.As into a 400 carrying connect.CodeInvalidArgument with message
// "<field>: <reason>".
type ErrInvalidSuite struct {
	Field  string
	Reason string
}

func (e ErrInvalidSuite) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Reason)
}

// ErrSuiteNotFound is the typed sentinel returned by Store.GetSuite and the
// runner when no suite matches the given suite_id. Handlers translate via
// errors.As into a 404 carrying connect.CodeNotFound.
type ErrSuiteNotFound struct {
	SuiteID string
}

func (e ErrSuiteNotFound) Error() string {
	return fmt.Sprintf("eval suite %q not found", e.SuiteID)
}

// ErrRunNotFound is the typed sentinel returned by Store.GetRun when no row
// matches the given run_id.
type ErrRunNotFound struct {
	RunID string
}

func (e ErrRunNotFound) Error() string {
	return fmt.Sprintf("eval run %q not found", e.RunID)
}
