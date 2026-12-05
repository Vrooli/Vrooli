package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/vrooli/packages/credential-authority-go/hubidentity"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/hostmaintenance"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/incidents"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/remediation"
)

// DecisionEventWebhookPath is the notification-hub ask.resolved webhook route
// autoheal mounts to receive operator answers to its remediation decisions.
const DecisionEventWebhookPath = "/api/v1/events/notification-hub"

// DecisionResolvedWebhook receives notification-hub's
// notification_hub.ask.resolved.v1 through the signed vrooli-events webhook and
// applies it via the shared operatordecision.Webhook. The substrate verifies the
// HMAC signature, decodes the envelope, gates on the ask-resolved event type,
// confirms the answer with the Hub as autoheal's own ask-reader, and fans the resolution to the effect that owns its producer event type: the remediation
// effect for generated fixes, and the host-maintenance effect for the kernel-slab
// reboot authorisation. This closes the loop the
// manual /approve REST route opened: an approve on a LOW-RISK candidate
// auto-executes server-side; a high-risk approve records the approval and leaves
// the explicit manual apply step to the operator; a reject/no-answer records a
// declined outcome and executes nothing.
func DecisionResolvedWebhook(h *Handlers, secret string) http.Handler {
	return operatordecision.NewWebhook(hubidentity.WebhookConfig(operatordecision.WebhookConfig{
		Secret: operatordecision.StaticSecret(secret), Source: incidents.RemediationDecisionSource,
		Effects: []operatordecision.DomainEffect{
			remediationDecisionEffect{handlers: h},
			hostMaintenanceDecisionEffect{handlers: h},
		},
	}))
}

// remediationDecisionEffect reconstructs the apply call from a resolved
// remediation decision. It owns ONLY autoheal's remediation decision event type,
// so a resolution for any other producer falls through (handled=false) and the
// webhook returns its ignored response.
type remediationDecisionEffect struct{ handlers *Handlers }

func (remediationDecisionEffect) Handles(sourceEventType string) bool {
	return sourceEventType == incidents.RemediationDecisionEventType
}

func (e remediationDecisionEffect) Apply(ctx context.Context, res operatordecision.DecisionResolution) (bool, error) {
	if e.handlers == nil {
		return false, nil
	}
	// The correlation map is the only trustworthy carrier of which incident and
	// candidate the operator answered about; the webhook never trusts a
	// caller-asserted approval, and the service method re-verifies the ask and
	// re-matches the fingerprint against the live incident.
	incidentID := res.Correlation["incident_id"]
	candidateID := res.Correlation["candidate_id"]
	fingerprint := res.Correlation["incident_fingerprint"]
	digest := res.Correlation["candidate_digest"]
	generation, generationErr := strconv.Atoi(res.Correlation["generation"])
	if incidentID == "" || candidateID == "" || digest == "" || generationErr != nil || generation < 1 || res.RequesterRef == "" {
		// A resolution without the keys we need is not ours to act on; ack it as a
		// benign no-op so vrooli-events does not retry a poison message.
		return true, nil
	}

	// A withdrawn decision means autoheal itself closed the request because the
	// incident no longer needs the operator (or the request was replaced). It is
	// no answer: never an approval and not a decline of the remediation.
	if res.State == operatordecision.StateWithdrawn {
		return true, nil
	}

	// Only an explicit approve crosses into the apply path. A reject, a default,
	// an expiry, or any non-approve answer records a declined outcome and
	// executes nothing.
	if res.State != operatordecision.StateAnswered || !remediation.ApprovedAsk(remediation.AskApproval{Answer: res.Answer}) {
		reason := "operator declined remediation (" + res.State + "/" + res.Answer + ")"
		applied, err := e.handlers.recordDeclinedRemediation(ctx, incidentID, candidateID, res.AskID, fingerprint, res.RequesterRef, digest, generation, reason)
		if err != nil {
			return true, err
		}
		_ = applied // A stale answer is a benign acknowledged no-op.
		return true, nil
	}

	outcome, err := e.handlers.ApproveRemediationFromDecision(ctx, remediationApprovalInput{
		IncidentID:          incidentID,
		CandidateID:         candidateID,
		AskID:               res.AskID,
		IncidentFingerprint: fingerprint,
		RequesterRef:        res.RequesterRef,
		Generation:          generation,
		CandidateDigest:     digest,
		// The event consumer is the auto-apply path: it risk-gates so only a
		// low-risk candidate executes on approve.
		RiskGated: true,
	})
	if err != nil {
		// An already-consumed authorisation (a replayed/again-claimed resolution)
		// is a benign duplicate: ack it rather than letting vrooli-events retry a
		// poison message forever.
		if errors.Is(err, ErrRemediationAlreadyApplied) {
			return true, nil
		}
		return true, err
	}
	_ = outcome
	return true, nil
}

// hostMaintenanceDecisionEffect owns ONLY the kernel-slab maintenance decision
// type. It records a grant or a suppression from the verified answer and never
// executes a reboot; every other producer's event type falls through to the
// effect that owns it.
type hostMaintenanceDecisionEffect struct{ handlers *Handlers }

func (hostMaintenanceDecisionEffect) Handles(sourceEventType string) bool {
	return sourceEventType == hostmaintenance.DecisionEventType
}

func (e hostMaintenanceDecisionEffect) Apply(ctx context.Context, res operatordecision.DecisionResolution) (bool, error) {
	if e.handlers == nil || e.handlers.hostMaintenance == nil {
		// No durable store for the feature: acknowledge without writing so the
		// bus does not retry a decision this build cannot record.
		return true, nil
	}
	_, err := e.handlers.hostMaintenance.HandleResolution(ctx, res)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, hostmaintenance.ErrStaleResolution), errors.Is(err, hostmaintenance.ErrDecisionExhausted):
		// A replayed or stale answer is a benign no-op. Acknowledging it is what
		// stops vrooli-events retrying something that can never apply.
		return true, nil
	default:
		return true, err
	}
}
