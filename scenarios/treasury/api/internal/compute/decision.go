package compute

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"treasury/internal/approval"

	"github.com/vrooli/api-core/operatordecision"
	"github.com/vrooli/api-core/provenance"
	"github.com/vrooli/api-core/schedule"
)

const correlationKey = "compute_spend_id"

// Decisions raises an ask on Treasury's approval notification and applies the
// person's answer there. It shares the source, kind and store of the other
// approvals, and is told apart by what its correlation names.
type Decisions struct {
	store  approval.DecisionAskStore
	raiser operatordecision.Raiser
	spends *Service
}

func NewDecisions(store approval.DecisionAskStore, publisher operatordecision.Publisher, clock schedule.Clock, spends *Service) *Decisions {
	return &Decisions{store: store, spends: spends, raiser: operatordecision.Raiser{
		Source: approval.DecisionSource, Kind: approval.DecisionKind, Store: store, Publisher: publisher, Clock: clock, Window: AnswerWindow,
	}}
}

func askID(spendID string) string { return operatordecision.CorrelationID("treasury-compute", spendID) }

func (d *Decisions) Raise(ctx context.Context, spend Spend, allowance Allowance) error {
	amount := fmt.Sprintf("%s %d.%02d", spend.Currency, spend.AmountMinor/100, spend.AmountMinor%100)
	what := spend.Summary
	if what == "" {
		what = "a computer at " + spend.Provider
	}
	why := "This agent has no allowance."
	if allowance.Enabled {
		why = "It is over what this agent may spend without asking."
	}
	deadline := spend.ExpiresAt
	who := provenance.AgentName(spend.Profile)
	if who == spend.Profile {
		who = "the agent " + who
	}
	_, err := d.raiser.Raise(ctx, operatordecision.PendingAsk{ID: askID(spend.ID), Subject: spend.Profile, Extra: map[string]string{correlationKey: spend.ID}}, operatordecision.Facts{
		Subject:  fmt.Sprintf("Let %s spend up to %s?", provenance.AgentName(spend.Profile), amount),
		Question: fmt.Sprintf("Let %s rent for at most %s? %s", who, amount, why),
		Options: []operatordecision.Option{
			{Key: "approve", Label: fmt.Sprintf("Yes, this once, at most %s", amount)},
			{Key: "decline", Label: "No"},
		},
		Urgency:      "high",
		AnswerWindow: operatordecision.AnswerWindowDeadline,
		SubjectKey:   "treasury-compute:" + operatordecision.CorrelationID("", spend.ID),
		BigPicture: fmt.Sprintf("A request from %s: spend at most %s on %s.\n\n%s Yes covers this one request only. It changes no allowance. With no answer by %s, nothing is spent.",
			who, amount, what, why, deadline.Format("15:04 MST on 2 Jan")),
		TechnicalDetails: fmt.Sprintf("Spend: %s. Provider: %s. Run: %s. Review: %s.", spend.ID, spend.Provider, spend.RunID, spend.ReviewDigest),
		Deadline:         deadline,
		Correlation:      map[string]string{correlationKey: spend.ID, "agent_profile": spend.Profile, "amount_minor": fmt.Sprint(spend.AmountMinor), "currency": spend.Currency},
	})
	return err
}

// RetryWaiting sends again the notices of asks that are still open.
func (d *Decisions) RetryWaiting(ctx context.Context) error {
	waiting, err := d.spends.Waiting(ctx)
	if err != nil {
		return err
	}
	var failures []error
	for _, spend := range waiting {
		allowance, err := d.spends.allowance(ctx, spend.Profile)
		if err == nil {
			err = d.Raise(ctx, spend, allowance)
		}
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func (d *Decisions) Handles(sourceEventType string) bool {
	return sourceEventType == operatordecision.DecisionRequestedEventType(approval.DecisionSource, approval.DecisionKind)
}

// Apply takes an answer a verified person gave to this exact ask.
func (d *Decisions) Apply(ctx context.Context, resolution operatordecision.DecisionResolution) (bool, error) {
	id := strings.TrimSpace(resolution.Correlation[correlationKey])
	if id == "" {
		return false, nil
	}
	ask, err := d.store.Get(ctx, askID(id))
	if err != nil {
		return true, err
	}
	if ask == nil || ask.EventID == "" || resolution.RequesterRef != ask.EventID || resolution.State != operatordecision.StateAnswered ||
		resolution.ByDefault || resolution.Late || !strings.EqualFold(resolution.AnsweredByIdentityKind, "verified_human") ||
		resolution.AnsweredBy == "" || resolution.AnsweredByIdentitySource == "" ||
		resolution.Answer != "approve" && resolution.Answer != "decline" {
		return true, nil
	}
	spend, err := d.spends.spend(ctx, id)
	if errors.Is(err, ErrNotFound) || err == nil && resolution.Correlation["amount_minor"] != fmt.Sprint(spend.AmountMinor) {
		return true, nil
	}
	if err != nil {
		return true, err
	}
	_, err = d.spends.Resolve(ctx, id, resolution.Answer == "approve", resolution.AnsweredBy)
	var refusal *Refusal
	if errors.As(err, &refusal) {
		return true, nil
	}
	return true, err
}
