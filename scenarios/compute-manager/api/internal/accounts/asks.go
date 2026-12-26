package accounts

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/vrooli/api-core/operatordecision"
)

const (
	decisionKind = "provider-setup"
	stepAccount  = "account"
	stepPayment  = "payment"
	stepKey      = "token"

	pending, complete, closed, needsAction = "pending", "complete", "closed", "needs_action"
)

// askPayment asks on the phone whether the provider has a way to be paid. Only
// the person can know, and nothing about the payment itself is asked.
func (s *Service) askPayment(ctx context.Context, p Provider) error {
	prior, err := s.Repo.Step(ctx, p.ID, stepPayment)
	if err != nil || prior.State == complete || s.Publisher == nil {
		return err
	}
	if prior.State != pending {
		raw := make([]byte, 16)
		if _, err := rand.Read(raw); err != nil {
			return err
		}
		now := s.now()
		prior, err = s.Repo.StartStep(ctx, Step{ProviderID: p.ID, StepID: stepPayment, AskID: hex.EncodeToString(raw), EventTime: now, State: pending, UpdatedAt: now})
		if err != nil {
			return err
		}
	}
	facts := operatordecision.Facts{
		Subject:          p.Name + " needs a way to be paid",
		Question:         fmt.Sprintf("Does your %s account have a payment method that works?", p.Name),
		Options:          []operatordecision.Option{{Key: complete, Label: "Yes, it does"}, {Key: "not_yet", Label: "Not yet"}},
		Urgency:          "normal",
		BigPicture:       fmt.Sprintf("You allowed Compute Manager to rent computers at %s. The provider refuses a rental from an account that has no payment method.", p.Name),
		TechnicalDetails: "Check it at " + p.PaymentURL + ". Compute Manager never sees payment details. This answer rents nothing.",
		ContextURL:       "/embedded/compute-manager/accounts",
		SubjectKey:       "compute-manager:provider-setup:" + p.ID + ":" + stepPayment,
		Correlation:      map[string]string{"provider_id": p.ID, "step_id": stepPayment},
	}
	return s.Publisher.PublishDomainEvent(ctx, operatordecision.BuildEvent("compute-manager", decisionKind, prior.EventTime, facts))
}

// remind never fails the change that led to it. Connecting does not depend on
// Notification Hub, and the step stays on the screen.
func (s *Service) remind(ctx context.Context, p Provider) {
	if err := s.askPayment(ctx, p); err != nil {
		slog.Warn("payment question was not delivered", "provider", p.ID, "error", err)
	}
}

// ResolutionEffect records only the Hub's read-back-confirmed menu answer.
// Free-form notes never enter an account's state.
type ResolutionEffect struct {
	Repo Repository
	Now  func() time.Time
}

var _ operatordecision.DomainEffect = ResolutionEffect{}

func (r ResolutionEffect) Handles(event string) bool {
	return event == operatordecision.DecisionRequestedEventType("compute-manager", decisionKind)
}

func (r ResolutionEffect) Apply(ctx context.Context, res operatordecision.DecisionResolution) (bool, error) {
	providerID, stepID := res.Correlation["provider_id"], res.Correlation["step_id"]
	if providerID == "" || stepID == "" {
		return false, nil
	}
	step, err := r.Repo.Step(ctx, providerID, stepID)
	if err != nil {
		return true, err
	}
	// A question that expired can still be answered once from the phone. That
	// late answer counts like one in time. Any other closed or finished step
	// ignores an answer.
	late := step.State == closed && res.State == operatordecision.StateAnswered && res.Late
	if step.AskID == "" || (step.State != pending && !late) {
		return true, nil
	}
	from, answer := step.State, strings.TrimSpace(res.Answer)
	switch {
	case (res.State == operatordecision.StateAnswered || res.State == operatordecision.StateDefaulted) && answer == complete:
		step.State = complete
	case res.State == operatordecision.StateWithdrawn || res.State == operatordecision.StateDismissed || res.State == operatordecision.StateExpired:
		step.State = closed
	default:
		step.State = needsAction
	}
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	step.Answer, step.UpdatedAt = answer, now().UTC()
	return true, errors.Join(r.Repo.ResolveStep(ctx, step, from))
}
