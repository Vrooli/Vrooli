package planning

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"

	"connectrpc.com/connect"
	"nutrition-planner/internal/decimalx"
	internal "nutrition-planner/internal/planning"
	"nutrition-planner/internal/shopping"
)

var budgetCurrency = regexp.MustCompile(`^[A-Z]{3}$`)

func checkoutBudgetAmount(amount, currency string) (decimalx.Decimal, error) {
	if !budgetCurrency.MatchString(currency) || len(amount) > 32 {
		return decimalx.Unknown, errors.New("Enter a budget amount and a three-letter currency code.")
	}
	value, _ := decimalx.Parse(amount)
	sign, err := decimalx.Compare(value, decimalx.KnownInt(0))
	if err != nil || sign < 0 {
		return decimalx.Unknown, errors.New("Enter a checkout budget of zero or more.")
	}
	return value, nil
}

func (h *connectHandler) assessCheckoutBudget(ctx context.Context, workspaceID string, before, proposed internal.Draft, budget internal.CheckoutBudgetReview) (internal.CheckoutBudgetReview, error) {
	cap, err := checkoutBudgetAmount(budget.Amount, budget.Currency)
	if err != nil {
		return budget, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if _, err := parseLocalDate(budget.FromDate); err != nil {
		return budget, connect.NewError(connect.CodeInvalidArgument, err)
	}
	if _, err := parseLocalDate(budget.ToDate); err != nil || budget.FromDate > budget.ToDate {
		return budget, connect.NewError(connect.CodeInvalidArgument, errors.New("Invalid checkout budget dates."))
	}
	inPeriod := func(date string) bool {
		return date >= budget.FromDate && date <= budget.ToDate
	}
	unknownSlots := map[internal.MealSlotKey]bool{}
	for _, row := range proposed.Unresolved {
		if !inPeriod(row.Date) {
			return budget, connect.NewError(connect.CodeInvalidArgument, errors.New("The draft has meals outside its checkout budget dates."))
		}
		unknownSlots[(internal.Occurrence{Date: row.Date, SlotName: row.SlotName}).Key()] = true
	}
	for _, meal := range proposed.Occurrences {
		if !inPeriod(meal.Date) {
			return budget, connect.NewError(connect.CodeInvalidArgument, errors.New("The draft has meals outside its checkout budget dates."))
		}
	}
	merged := internal.Draft{Occurrences: internal.MergeOccurrences(before, proposed)}
	for _, meal := range merged.Occurrences {
		if inPeriod(meal.Date) && meal.RecipeID == "" {
			unknownSlots[meal.Key()] = true
		}
	}
	lines, err := h.deriveShoppingLines(ctx, workspaceID, merged, nil, budget.FromDate, budget.ToDate)
	if err != nil {
		return budget, err
	}
	subtotal, unknownItems, knownLines := shopping.CheckoutSubtotal(lines, budget.Currency)
	budget.UnknownItems = unknownItems
	budget.UnknownSlots = len(unknownSlots)
	budget.KnownAmount = ""
	cmp, _ := decimalx.Compare(subtotal, cap)
	switch {
	case cmp > 0:
		budget.Status = internal.CheckoutBudgetOver
	case len(unknownItems) > 0 || len(unknownSlots) > 0 || len(proposed.Occurrences) == 0:
		budget.Status = internal.CheckoutBudgetIncomplete
	default:
		budget.Status = internal.CheckoutBudgetWithin
	}
	if knownLines > 0 || budget.Status == internal.CheckoutBudgetWithin {
		budget.KnownAmount = subtotal.String()
	}
	return budget, nil
}

func newCheckoutBudget(amount, currency string, slots []internal.Slot) (*internal.CheckoutBudgetReview, error) {
	value, err := checkoutBudgetAmount(amount, strings.ToUpper(strings.TrimSpace(currency)))
	if err != nil {
		return nil, err
	}
	if len(slots) == 0 {
		return nil, errors.New("Choose meal dates for the checkout budget.")
	}
	budget := &internal.CheckoutBudgetReview{Amount: value.String(), Currency: strings.ToUpper(strings.TrimSpace(currency)), FromDate: slots[0].Date, ToDate: slots[0].Date}
	for _, slot := range slots[1:] {
		budget.FromDate = min(budget.FromDate, slot.Date)
		budget.ToDate = max(budget.ToDate, slot.Date)
	}
	return budget, nil
}

func (h *connectHandler) validateCheckoutBudget(ctx context.Context, workspaceID string, before, proposed internal.Draft) error {
	review := proposed.CheckoutBudget
	if review == nil {
		return nil
	}
	actual, err := h.assessCheckoutBudget(ctx, workspaceID, before, proposed, *review)
	if err != nil {
		return err
	}
	if actual.Status != review.Status || actual.KnownAmount != review.KnownAmount ||
		actual.UnknownSlots != review.UnknownSlots || !slices.Equal(actual.UnknownItems, review.UnknownItems) {
		return connect.NewError(connect.CodeAborted, errors.New("Checkout evidence changed. Draft the week again to review the required budget."))
	}
	switch actual.Status {
	case internal.CheckoutBudgetWithin:
		return nil
	case internal.CheckoutBudgetOver:
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("Estimated checkout is above the required budget."))
	default:
		return connect.NewError(connect.CodeFailedPrecondition, errors.New("The required checkout budget cannot be verified with incomplete evidence."))
	}
}
