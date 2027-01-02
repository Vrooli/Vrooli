package authn

import (
	"context"
	"errors"
	"fmt"

	"github.com/vrooli/api-core/identity"
)

// DecisionClass groups requests by what must happen when an authorization
// dependency (identity verification or the decision itself) is unavailable.
type DecisionClass string

const (
	// ClassPublicRoute needs no verified identity (health, public docs). It
	// stays available when identity is unavailable, but gains no authority.
	ClassPublicRoute DecisionClass = "public_route"
	// ClassPassiveAttribution is the shared middleware: it labels the request
	// with a typed failure and lets the downstream gate decide. It never blocks
	// by itself, so it can neither create nor deny authority.
	ClassPassiveAttribution DecisionClass = "passive_attribution"
	// ClassProtectedOperation is a protected effect. When the decision cannot be
	// made the operation must not proceed, and the caller gets a typed
	// CannotDecide result distinct from a policy denial.
	ClassProtectedOperation DecisionClass = "protected_operation"
	// ClassBrightLine is spend, outside contact, secrets/credentials, or
	// irrecoverable deletion. No standing authority or outage rule substitutes
	// for the operator's exact decision, whether or not a dependency is up.
	ClassBrightLine DecisionClass = "bright_line"
	// ClassUIAvailabilityFallback is a scenario whose own interface must stay
	// usable when its optional identity provider or scope configuration fails
	// (authn.UIAvailabilityFallback). It is the one explicit place a synthetic
	// availability principal may be minted, and it is declared, never inferred
	// from tunnel reachability, loopback, or a caller's claim.
	ClassUIAvailabilityFallback DecisionClass = "ui_availability_fallback"
)

// UnavailableOutcome is the declared behavior when a dependency is unavailable.
type UnavailableOutcome string

const (
	OutcomePublicOnly           UnavailableOutcome = "public_only"
	OutcomeLabelAndContinue     UnavailableOutcome = "label_and_continue"
	OutcomeCannotDecide         UnavailableOutcome = "cannot_decide"
	OutcomeOperatorDecision     UnavailableOutcome = "operator_decision"
	OutcomeAvailabilityFallback UnavailableOutcome = "availability_fallback"
)

// failModePolicy is the ONE data-driven statement of the fleet's posture when
// an authorization dependency is unavailable. Layers read it instead of
// choosing silently. It encodes the workshop model's failure matrix
// (IDEAL-MODEL.md §15): invalid/forged/revoked identity is never an outage, and
// an identity outage cannot create a principal or anonymous protected-action
// authority (INV-1). The table does not weaken any invariant; it names the
// already-required outcomes in one place.
var failModePolicy = map[DecisionClass]UnavailableOutcome{
	ClassPublicRoute:            OutcomePublicOnly,
	ClassPassiveAttribution:     OutcomeLabelAndContinue,
	ClassProtectedOperation:     OutcomeCannotDecide,
	ClassBrightLine:             OutcomeOperatorDecision,
	ClassUIAvailabilityFallback: OutcomeAvailabilityFallback,
}

// UnavailableOutcomeFor returns the declared outcome for a decision class. An
// unknown class fails closed, because an unclassified request must not inherit
// availability.
func UnavailableOutcomeFor(class DecisionClass) UnavailableOutcome {
	if outcome, ok := failModePolicy[class]; ok {
		return outcome
	}
	return OutcomeCannotDecide
}

// FailModeTable is the queryable form of the declared posture: the outcome for
// every decision class, keyed by class name. Surfaces that show "what happens
// when a dependency is unavailable" read this instead of re-describing it.
func FailModeTable() map[string]string {
	table := make(map[string]string, len(failModePolicy))
	for class, outcome := range failModePolicy {
		table[string(class)] = string(outcome)
	}
	return table
}

// ErrCannotDecide is returned for a protected operation when the identity or
// decision dependency is unavailable: the system knows it cannot decide this
// request, which is distinct from a policy denial. It always wraps ErrCapability
// as well, so a caller that only distinguishes "refused" still refuses, while a
// caller that wants the typed reason can test errors.Is(err, ErrCannotDecide).
var ErrCannotDecide = errors.New("authorization cannot be decided: identity or decision dependency unavailable")

// cannotDecideError joins the typed CannotDecide reason with the historical
// refusal sentinel so both errors.Is(err, ErrCannotDecide) and
// errors.Is(err, ErrCapability) hold.
func cannotDecideError() error {
	return fmt.Errorf("%w: %w", ErrCannotDecide, ErrCapability)
}

// AvailabilityFallbackPermitted reports whether the declared posture allows the
// UI availability fallback (authn.UIAvailabilityFallback) to mint a synthetic
// principal when a scenario's optional identity configuration fails. It is the
// one declared switch for the `ui_fail_open` choice; a middleware must consult
// it instead of injecting the fallback unconditionally.
func AvailabilityFallbackPermitted() bool {
	return UnavailableOutcomeFor(ClassUIAvailabilityFallback) == OutcomeAvailabilityFallback
}

// identityUnavailable reports whether the shared middleware recorded that the
// identity verifier or provider was unavailable, as opposed to no credential
// being offered (a signed-out request, not an outage). The posture for that
// class is read from failModePolicy by the shared decision.
func identityUnavailable(ctx context.Context) bool {
	status, ok := identity.StatusFromContext(ctx)
	return ok && status.FailureClass == identity.FailureUnavailable
}
