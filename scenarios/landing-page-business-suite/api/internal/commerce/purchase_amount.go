package commerce

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	shared "github.com/vrooli/vrooli/packages/proto/gen/go/landing-page-business-suite/v1/shared"
)

// ErrInvalidPurchaseAmount marks a customer-supplied amount the catalog does
// not accept. Transport layers map it to an invalid-argument response.
var ErrInvalidPurchaseAmount = errors.New("invalid purchase amount")

// variablePlanKeyPattern bounds the catalog key of a server-priced plan. Such a
// plan has no provider price object, so its key must never look like one.
var variablePlanKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{2,63}$`)

// ValidateAmountRange checks a catalog amount range is internally consistent.
func ValidateAmountRange(r *shared.AmountRange) error {
	if r == nil {
		return fmt.Errorf("variable_amount range is required for variable-amount plans")
	}
	if r.MinCents <= 0 || r.MaxCents < r.MinCents || r.StepCents <= 0 {
		return fmt.Errorf("variable_amount requires 0 < min_cents <= max_cents and step_cents > 0")
	}
	if (r.MaxCents-r.MinCents)%r.StepCents != 0 {
		return fmt.Errorf("variable_amount max_cents must be min_cents plus a whole number of steps")
	}
	if !amountInRange(r, r.DefaultCents) {
		return fmt.Errorf("variable_amount default_cents must be within the range and on a step")
	}
	return nil
}

func amountInRange(r *shared.AmountRange, cents int64) bool {
	return r != nil && r.StepCents > 0 && cents >= r.MinCents && cents <= r.MaxCents && (cents-r.MinCents)%r.StepCents == 0
}

// ValidatePlanAmount reports whether the catalog accepts cents as the charge
// for plan: a fixed plan accepts exactly its catalog amount; a variable plan
// accepts any amount within its range that lands on a step.
func ValidatePlanAmount(plan *PlanOption, cents int64) error {
	if plan == nil {
		return fmt.Errorf("%w: plan is required", ErrInvalidPurchaseAmount)
	}
	if plan.IsVariableAmount {
		r := plan.GetVariableAmount()
		if r == nil {
			return fmt.Errorf("%w: plan %s has no amount range", ErrInvalidPurchaseAmount, plan.StripePriceId)
		}
		if cents < r.MinCents || cents > r.MaxCents {
			return fmt.Errorf("%w: amount %d cents is outside %d-%d", ErrInvalidPurchaseAmount, cents, r.MinCents, r.MaxCents)
		}
		if (cents-r.MinCents)%r.StepCents != 0 {
			return fmt.Errorf("%w: amount %d cents is not a multiple of %d cents from %d", ErrInvalidPurchaseAmount, cents, r.StepCents, r.MinCents)
		}
		return nil
	}
	if plan.AmountCents <= 0 || cents != plan.AmountCents {
		return fmt.Errorf("%w: amount %d cents does not match catalog price %d cents", ErrInvalidPurchaseAmount, cents, plan.AmountCents)
	}
	return nil
}

// ResolveCheckoutAmount returns the amount a checkout for plan charges. A
// variable plan requires the customer's chosen amount; a fixed plan rejects
// any customer-supplied amount because the catalog price is authoritative.
func ResolveCheckoutAmount(plan *PlanOption, requestedCents int64) (int64, error) {
	if plan == nil {
		return 0, fmt.Errorf("%w: plan is required", ErrInvalidPurchaseAmount)
	}
	if !plan.IsVariableAmount {
		if requestedCents != 0 {
			return 0, fmt.Errorf("%w: plan %s has a fixed price; amount_cents must be omitted", ErrInvalidPurchaseAmount, plan.StripePriceId)
		}
		return plan.AmountCents, nil
	}
	if requestedCents == 0 {
		return 0, fmt.Errorf("%w: amount_cents is required for plan %s", ErrInvalidPurchaseAmount, plan.StripePriceId)
	}
	if err := ValidatePlanAmount(plan, requestedCents); err != nil {
		return 0, err
	}
	return requestedCents, nil
}

// validateVariablePlan enforces the catalog shape of a server-priced plan.
// Only credit top-ups are server-priced; the range is the single source of
// accepted amounts, so the plan carries no list amount of its own.
func validateVariablePlan(plan *shared.PlanOption) error {
	if !plan.IsVariableAmount {
		if plan.VariableAmount != nil {
			return fmt.Errorf("variable_amount is only allowed on variable-amount plans")
		}
		return nil
	}
	if plan.PlanTier != "credits" {
		return fmt.Errorf("variable-amount plans are only supported for credit top-ups")
	}
	if plan.AmountCents != 0 {
		return fmt.Errorf("variable-amount plans must set amount_cents to 0; variable_amount defines accepted amounts")
	}
	if !variablePlanKeyPattern.MatchString(plan.StripePriceId) || strings.HasPrefix(plan.StripePriceId, "price_") {
		return fmt.Errorf("variable-amount plan key %q must be a lowercase catalog key, not a provider price ID", plan.StripePriceId)
	}
	return ValidateAmountRange(plan.VariableAmount)
}
