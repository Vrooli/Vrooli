package wire

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/vrooli/api-core/authn"
	"github.com/vrooli/api-core/identity"
	"github.com/vrooli/api-core/provenance"

	"research-desk/internal/authority"
	"research-desk/internal/home"
)

// OperatorAction is the refusal's instruction to an agent.
const OperatorAction = "this is the operator's action; write a needs-you item instead"

// ErrNotOperator is returned when a caller that proved it is an agent or a
// service calls a procedure that acts for the operator.
var ErrNotOperator = errors.New(OperatorAction)

// ErrNotSteward is returned when an unverified caller attempts to use the
// attributed, lower-priority steward channel.
var ErrNotSteward = errors.New("a steward finding requires a verified agent run")

// VerifiedAgent reports whether the request carries a trusted agent run.
func VerifiedAgent(ctx context.Context) bool { return provenance.FromContext(ctx).IsVerifiedAgent() }

// wholeCommissioningEnabled is a seam over the Desk's data-driven commissioning
// policy, so tests can exercise both states without editing the embedded file.
var wholeCommissioningEnabled = authority.WholeCommissioningEnabled

// ResearchOperation preserves local operator access while routing delegated
// launch/control through the shared, live operation-grant evaluator. Agent
// attribution must never fall back to an ambient human availability principal.
func ResearchOperation(ctx context.Context, operation, id string) error {
	if operation == "research.launch" {
		_, _, err := admitCommissionOperation(ctx, id)
		return err
	}
	_, _, err := admitResearchOperation(ctx, operation, "research-desk:commission/"+id)
	return err
}

// AdmitResearchEffect checks the same commission operation as ResearchOperation
// and returns only the fields safe to retain with its effect.
func AdmitResearchEffect(ctx context.Context, operation, id string, now func() time.Time) (*home.EffectAuthority, error) {
	target := "research-desk:commission/" + id
	var (
		p     identity.Principal
		grant *identity.OperationGrant
		err   error
	)
	if operation == "research.launch" {
		// A whole-commission grant admits the launch, but the retained effect
		// still names the exact operation and target, so a landing receipt is
		// unchanged whether the caller held an exact or a whole grant.
		p, grant, err = admitCommissionOperation(ctx, id)
	} else {
		p, grant, err = admitResearchOperation(ctx, operation, target)
	}
	if err != nil {
		return nil, err
	}
	return researchEffect(ctx, p, grant, operation, target, now().UTC()), nil
}

// admitCommissionOperation admits an exact research.launch grant on one
// commission, or, when the operator's data-driven policy enables it, the
// whole-commission research.commission authority (research-desk:commission/*).
// When a whole grant covers the launch but the policy is off, it refuses with a
// distinct cause so the caller can see the authority exists and is deliberately
// paused, not missing.
func admitCommissionOperation(ctx context.Context, id string) (identity.Principal, *identity.OperationGrant, error) {
	exact := "research-desk:commission/" + id
	p, grant, err := admitResearchOperation(ctx, "research.launch", exact)
	if err == nil {
		return p, grant, nil
	}
	wholeP, wholeGrant, wholeErr := admitResearchOperation(ctx, "research.commission", "research-desk:commission/*")
	if wholeErr != nil {
		// No exact grant and no whole grant: keep the exact refusal, whose
		// request command names the one commission the caller asked for.
		return identity.Principal{}, nil, err
	}
	if !wholeCommissioningEnabled() {
		return identity.Principal{}, nil, operationFailure(CommissioningDisabled, "research.commission", "research-desk:commission/*", wholeCommissioningPaused())
	}
	return wholeP, wholeGrant, nil
}

// wholeCommissioningPaused explains a whole-commission grant the Desk will not
// honour yet. It names the operator's reason and review date when the policy
// provides them.
func wholeCommissioningPaused() error {
	message := "commissioning as a whole is off by the operator's policy"
	if after := authority.WholeCommissioningReviewAfter(); after != "" {
		message += " (review after " + after + ")"
	}
	message += "; approve the exact commission instead, or wait for the policy review"
	return errors.New(message)
}

func researchEffect(ctx context.Context, p identity.Principal, grant *identity.OperationGrant, operation, target string, checked time.Time) *home.EffectAuthority {
	out := &home.EffectAuthority{Source: "local_operator_access", Operation: operation, Target: target, CheckedAt: checked}
	if p.IsVerified() && p.Source != identity.SourceUIFailOpen {
		out.Source, out.ActorKind, out.ActorID = string(p.Source), string(p.Kind), p.Subject
		if out.Source == "" {
			out.Source = string(identity.SourceUnknown)
		}
		if actor := provenance.FromContext(ctx); p.Kind == identity.ActorAgent && actor.IsVerifiedAgent() {
			out.ActorID = actor.RunID
		}
	}
	if grant != nil {
		out.GrantID = grant.ID
	} else if p.Kind == identity.ActorAgent {
		out.ApprovalPolicy = "owner-delegation/v1"
		if p.Owner == "" {
			out.ApprovalPolicy = "desk-window/v1"
		}
	}
	return out
}

// AdmitManagedResearchLaunch requires durable attribution and a bounded owner
// window for the managed run. Legacy local access has neither.
func AdmitManagedResearchLaunch(ctx context.Context, id string, now func() time.Time) (*home.EffectAuthority, string, time.Time, error) {
	const operation = "research.launch"
	target := "research-desk:commission/" + id
	p, grant, err := admitCommissionOperation(ctx, id)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	checked := now().UTC()
	effect := researchEffect(ctx, p, grant, operation, target, checked)
	owner, expires := "", p.ExpiresAt
	if effect.ActorKind == string(identity.ActorHuman) && grant == nil {
		owner = p.Subject
	} else if effect.ApprovalPolicy == "desk-window/v1" {
		// This is a commission-specific service namespace. No account is borrowed.
		if end, ok := authority.DeskWindow(operation, checked); ok && p.ExpiresAt.After(checked) {
			owner = target
			expires = end
		}
	} else if effect.ActorKind == string(identity.ActorAgent) && effect.ApprovalPolicy != "" {
		owner = p.Owner
	} else if effect.ActorKind == string(identity.ActorAgent) && grant != nil {
		owner = grant.Approver
		if grant.ExpiresAt.Before(expires) {
			expires = grant.ExpiresAt
		}
	}
	if owner == "" || effect.ActorID == "" || !expires.After(checked) {
		return nil, "", time.Time{}, operationFailure(OutsideScope, operation, target, ErrNotOperator)
	}
	return effect, owner, expires.UTC(), nil
}

// ResearchOperationWithDelegation preserves the approving run's attribution
// for a commission operation that writes an operator-facing record.
func ResearchOperationWithDelegation(ctx context.Context, operation, id string) (string, error) {
	return researchOperation(ctx, operation, "research-desk:commission/"+id)
}

// DecisionTarget is the grant target of one needs-you item: its owner as
// needs-you lists it (a commission, topic:<slug> or supervisor) and its ID.
// A research-decisions grant on research-desk:decision/* covers every item.
func DecisionTarget(owner, item string) string {
	return "research-desk:decision/" + owner + "/" + item
}

// ResearchDecision admits the operator, or an agent whose operator-approved
// research-decisions grant covers the item. For an agent it returns who
// answered and under which grant, which the desk writes into the entry so a
// delegated answer is never mistaken for one the operator typed.
func ResearchDecision(ctx context.Context, owner, item string) (delegation string, err error) {
	return researchOperation(ctx, "research.answer", DecisionTarget(owner, item))
}

func researchOperation(ctx context.Context, operation, target string) (string, error) {
	p, grant, err := admitResearchOperation(ctx, operation, target)
	if err != nil || p.IsHuman() || !p.IsVerified() {
		return "", err
	}
	return delegation(provenance.FromContext(ctx), p, grant), nil
}

func admitResearchOperation(ctx context.Context, operation, target string) (identity.Principal, *identity.OperationGrant, error) {
	attribution := provenance.FromContext(ctx)
	switch attribution.VerificationStatus {
	case provenance.VerificationInvalid:
		return identity.Principal{}, nil, operationFailure(OutsideScope, operation, target, ErrNotOperator)
	case provenance.VerificationUnavailable:
		return identity.Principal{}, nil, operationFailure(AuthorityUnavailable, operation, target, identity.NewFailure(identity.FailureUnavailable, identity.SourceAgentProvenance))
	}
	p, ok := identity.PrincipalFromContext(ctx)
	if err := Caller(ctx); err == nil {
		return p, nil, nil
	}
	if !ok || !p.IsVerified() || p.IsHuman() {
		return identity.Principal{}, nil, operationFailure(OutsideScope, operation, target, authn.NewOperationRefusal(operation, target))
	}
	// Restricted credentials and paired proofs retain their own exact limits.
	if p.Kind == identity.ActorAgent && p.Source == identity.SourceAgentProvenance && attribution.IsVerifiedAgent() &&
		p.Subject != "" && p.Subject == attribution.RunID && p.Owner == attribution.Subject &&
		p.Grant == nil && !provenance.OperationProofOffered(ctx) && p.ExpiresAt.After(time.Now()) &&
		authority.AllowsBaseline(operation, time.Now()) {
		if _, custom := authn.RequestOperationAuthorityFromContext(ctx); !custom {
			if _, window := authority.DeskWindow(operation, time.Now()); window && p.Owner == "" && len(p.Scopes) == 0 {
				return p, nil, nil
			}
			if _, err := authn.RequireCapability(ctx, "research-desk:write"); err == nil && strings.TrimSpace(p.Owner) != "" {
				return p, nil, nil
			}
		}
	}
	admitted, grant, err := authn.AdmitOperation(ctx, "research-desk:write", operation, target)
	if err != nil {
		reason := OutsideScope
		var refusal *authn.OperationRefusal
		failure, _ := identity.FailureFromError(err)
		switch {
		case failure.Class == identity.FailureUnavailable:
			reason = AuthorityUnavailable
		case errors.As(err, &refusal) && refusal.OperatorDecisionWhere != "":
			reason = OperatorDecision
		case p.Kind == identity.ActorAgent && errors.As(err, &refusal) && len(refusal.Policies) > 0 && p.Grant == nil && !provenance.OperationProofOffered(ctx):
			reason = GrantRequired
		}
		return identity.Principal{}, nil, operationFailure(reason, operation, target, err)
	}
	return admitted, grant, nil
}

// delegation names the agent, the grant that admitted it (in its token or a
// paired operation proof) and the person who approved that grant.
func delegation(a provenance.Provenance, p identity.Principal, grant *identity.OperationGrant) string {
	who := a.RunID
	if who == "" {
		who = p.Subject
	}
	if grant == nil {
		if p.Owner == "" {
			return "agent run " + who + " under temporary Desk commissioning policy"
		}
		return "agent run " + who + " under owner delegation"
	}
	text := "agent run " + who + " under the operator's operation grant"
	if grant != nil && grant.ID != "" {
		text += " " + grant.ID
		if grant.Approver != "" {
			text += ", approved by " + grant.Approver
		}
	}
	return text
}

// Caller is nil when the request may act for the operator: it carries no
// verified agent or service identity and no agent identity that failed
// verification. A local caller with no token is indistinguishable from the
// operator's shell (SYSTEM.md §10); the desk keeps a verified caller's own
// identity and never replaces it with a broader one.
func Caller(ctx context.Context) error {
	agent := provenance.FromContext(ctx)
	switch {
	case agent.IsVerifiedAgent():
		return operationFailure(OperatorDecision, "", "", fmt.Errorf("%w (caller: agent run %s)", ErrNotOperator, agent.RunID))
	case agent.VerificationStatus == provenance.VerificationInvalid:
		return operationFailure(OutsideScope, "", "", fmt.Errorf("%w (caller offered an agent identity that is %s)", ErrNotOperator, agent.VerificationStatus))
	case agent.VerificationStatus == provenance.VerificationUnavailable:
		return operationFailure(AuthorityUnavailable, "", "", fmt.Errorf("%w (agent identity verification unavailable)", ErrNotOperator))
	}
	if principal, ok := identity.PrincipalFromContext(ctx); ok && principal.IsVerified() {
		switch principal.Kind {
		case identity.ActorAgent, identity.ActorService:
			return operationFailure(OperatorDecision, "", "", fmt.Errorf("%w (caller: %s %s)", ErrNotOperator, principal.Kind, principal.Subject))
		}
	}
	return nil
}

// OperatorOnly checks the named procedures using the same failure contract
// as effect-boundary authorization.
func OperatorOnly(procedures ...string) connect.HandlerOption {
	only := make(map[string]bool, len(procedures))
	for _, p := range procedures {
		only[p] = true
	}
	return connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if only[req.Spec().Procedure] {
				if err := Caller(ctx); err != nil {
					return nil, Error(nil, req.Spec().Procedure, err)
				}
			}
			return next(ctx, req)
		}
	}))
}
