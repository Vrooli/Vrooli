// Package timerequests is the contract between Personal Planner and any
// scenario that asks for some of the owner's time: "45 minutes of meal prep
// by Friday, ideally in the evening". The app says what it needs; Planner
// fits it into the owner's free time, reminds the owner when it is placed,
// and answers where it went. Planner never calls the app back: the app reads
// its requests' state with Get or List.
//
// A scenario requests time through an operator-issued scenario-authenticator
// service principal named "<app>-time-requests". Planner reads the app id off
// the name, so a request can only ever be the calling app's own; the app must
// also be registered in Planner's app registry (its kinds and default
// lengths). See docs/operations/TIME-REQUESTS.md.
//
// The few lines an app needs:
//
//	planner := timerequests.NewClient("nutrition-planner", credential)
//	view, err := planner.Upsert(ctx, timerequests.Request{
//		ExternalID: "prep-2026-12-21", SourceRevision: plan.Revision,
//		Title: "Meal prep for the week", Kind: "meal_prep", DueDate: "2026-12-21",
//		Preferred: []timerequests.Window{{StartMinute: 17 * 60, EndMinute: 20 * 60, Strength: 0.6}},
//	})
//	if !timerequests.PlannerReminds(view, err) {
//		// Planner is unavailable or did not take it: remind the owner yourself.
//	}
package timerequests

import (
	"context"
	"net/http"

	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/principalrole"
	"github.com/vrooli/api-core/servicetoken"
)

const (
	// Audience is the exclusive audience of a time-request token. The token
	// carries only Scope.
	Audience = "scenario-authenticator:personal-planner-time-requests"
	// Scope is the one scope a time-request token carries: file, withdraw and
	// read the app's own requests.
	Scope = "personal-planner:time-requests"
	// Resource is the resource name scenario-authenticator maps to Audience
	// and the second segment of the credential's address.
	Resource = "personal-planner-time-requests"
	// Suffix ends the name of every requesting principal.
	// nutrition-planner-time-requests requests time as nutrition-planner.
	Suffix = "-time-requests"
	// CredentialField is the field of the credential entry.
	CredentialField = "credential"
	// Scenario is Planner's scenario name, which discovery resolves.
	Scenario = "personal-planner"
)

// Role is the requesting-app role.
var Role = principalrole.NewRole(Audience, Scope, Resource, Suffix, "time requests")

// Principal is the service-principal name that requests time as app.
func Principal(app string) string { return Role.Principal(app) }

// SourceOf is the app a principal requests time as, and false for a subject
// that is not a time-request principal name.
func SourceOf(subject string) (string, bool) { return Role.SourceOf(subject) }

// CredentialIdentity is where the credential authority stores the credential
// scenario-authenticator issues for app's principal.
func CredentialIdentity(app string) string { return Role.CredentialIdentity(app) }

// NewVerifier verifies time-request tokens at Planner.
func NewVerifier() authn.TokenVerifier { return Role.NewVerifier() }

// VerifiedApp is the app a request's bearer token requests time as.
func VerifiedApp(ctx context.Context, verifier authn.TokenVerifier, headers http.Header) (string, error) {
	return Role.VerifiedSource(ctx, verifier, headers)
}

// NewTokens builds the token client for the app requesting time.
func NewTokens(app string, credential servicetoken.CredentialSource, options ...servicetoken.Option) *servicetoken.Tokens {
	return Role.NewTokens(app, credential, options...)
}
