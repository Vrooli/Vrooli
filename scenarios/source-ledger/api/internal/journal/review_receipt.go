package journal

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"
)

const denominatorReviewScope = "local-model-performance-denominator-review"
const denominatorReviewKind = "lm2-independent-denominator-review-v1"

var ErrIndependentReviewerRequired = errors.New("denominator review receipts require a directly authenticated human reviewer")
var ErrReviewReceiptImport = errors.New("denominator review receipts cannot use import provenance")

func (e Entry) isDenominatorReviewReceipt() bool {
	return e.Scope == denominatorReviewScope && e.Kind == denominatorReviewKind
}

func stampIndependentReviewer(ctx context.Context, entry *Entry) error {
	principal, err := authn.RequireIndependentHuman(ctx)
	if err != nil || provenance.OperationProofOffered(ctx) ||
		(!principal.ExpiresAt.IsZero() && !time.Now().Before(principal.ExpiresAt)) {
		return ErrIndependentReviewerRequired
	}
	// Scenario Authenticator signs the method only on direct account sign-in
	// for this audience. Renewed, delegated and machine-issued sessions lack it.
	if principal.Source != identity.SourceScenarioAuthenticator ||
		principal.Audience != "scenario-authenticator:source-ledger" ||
		!slices.Contains(principal.AuthenticationMethods, "pwd") {
		return ErrIndependentReviewerRequired
	}
	if entry.ImportKey != "" {
		return ErrReviewReceiptImport
	}
	entry.Attribution = Attribution{
		ActorID: principal.Subject, ActorKind: string(identity.ActorHuman),
		SourceRuntime: string(principal.Source), VerificationStatus: provenance.VerificationVerified,
	}
	entry.Correlation = Correlation{}
	return nil
}
