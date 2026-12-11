package shopping

import (
	"context"
	"errors"
	"fmt"
	"time"

	"nutrition-planner/internal/cost"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	planning "nutrition-planner/internal/planning"
	recipe "nutrition-planner/internal/recipe"
)

type Line struct {
	Pickup            *Pickup          `json:"-"`
	PickupMismatch    bool             `json:"pickupMismatch,omitempty"`
	RemainingToPickUp string           `json:"-"`
	PickupAmount      string           `json:"-"`
	StockConsidered   decimalx.Decimal `json:"-"`
	SelectedPackage   *cost.Package    `json:"-"`

	Manual          bool             `json:"manual,omitempty"`
	Aisle           string           `json:"aisle,omitempty"`
	ManualFulfilled string           `json:"manualFulfilled,omitempty"`
	ManualRemoved   bool             `json:"manualRemoved,omitempty"`
	Key             string           `json:"key"`
	Label           string           `json:"label"`
	Need            string           `json:"need"`
	Stock           string           `json:"stock"`
	AvailableStock  string           `json:"availableStock,omitempty"`
	Missing         string           `json:"missing"`
	PackageCount    string           `json:"packageCount"`
	Price           string           `json:"price"`
	PortionCost     string           `json:"portionCost,omitempty"`
	CheckoutTotal   string           `json:"checkoutTotal,omitempty"`
	ActualSpend     string           `json:"actualSpend,omitempty"`
	ItemID          string           `json:"-"`
	Unit            string           `json:"-"`
	Amount          decimalx.Decimal `json:"-"`
	SourceRecipes   []string         `json:"sourceRecipeIds,omitempty"`
	Checked         bool             `json:"checked"`
	HaveThis        bool             `json:"haveThis"`
	ActualQuantity  string           `json:"actualQuantity,omitempty"`
	ActualUnit      string           `json:"actualUnit,omitempty"`
	ActualPrice     string           `json:"actualPrice,omitempty"`
	PurchaseOmitted bool             `json:"purchaseOmitted,omitempty"`

	checkoutAmount   decimalx.Decimal
	checkoutCurrency string
}

func (line Line) CheckoutEstimate() decimalx.Decimal {
	return line.checkoutAmount
}

type Change struct {
	Key    string `json:"key"`
	Before *Line  `json:"before,omitempty"`
	After  *Line  `json:"after,omitempty"`
}

// Diff reports ingredient lines whose demand identity enters or leaves a plan.
// It carries each source line intact so unknown stock, package, and price data
// stay explicit in a review instead of being guessed from recipe names.
func Diff(before, after []Line) []Change {
	previous := make(map[string]Line, len(before))
	next := make(map[string]Line, len(after))
	for _, line := range before {
		previous[line.Key] = line
	}
	for _, line := range after {
		next[line.Key] = line
	}
	changes := make([]Change, 0)
	for key, line := range previous {
		if _, remains := next[key]; !remains {
			copy := line
			changes = append(changes, Change{Key: key, Before: &copy})
		}
	}
	for key, line := range next {
		old, existed := previous[key]
		if !existed {
			copy := line
			changes = append(changes, Change{Key: key, After: &copy})
		} else if !sameImpact(old, line) {
			beforeCopy, afterCopy := old, line
			changes = append(changes, Change{Key: key, Before: &beforeCopy, After: &afterCopy})
		}
	}
	for i := 0; i < len(changes); i++ {
		for j := i + 1; j < len(changes); j++ {
			if changes[j].Key < changes[i].Key {
				changes[i], changes[j] = changes[j], changes[i]
			}
		}
	}
	return changes
}

func sameImpact(a, b Line) bool {
	return a.Need == b.Need && a.Stock == b.Stock && a.AvailableStock == b.AvailableStock && a.Missing == b.Missing && a.PickupMismatch == b.PickupMismatch && a.PackageCount == b.PackageCount && a.Price == b.Price && a.PortionCost == b.PortionCost && a.CheckoutTotal == b.CheckoutTotal && a.ActualSpend == b.ActualSpend
}

type Repository interface {
	AddManualItem(context.Context, string, ManualItem) error
	SetManualItemRemoved(context.Context, string, string, bool) error
	SetAisles(context.Context, string, []string, string, string) error
	ManualList(context.Context, string) (ManualList, error)
	Checked(context.Context, string) (map[string]bool, error)
	PendingPickups(context.Context, string) ([]Pickup, error)
	SetPickup(context.Context, string, string, Pickup, Line) (*Pickup, error)
	SetPickupAtRevision(context.Context, string, string, Pickup, Line, int64) (*Pickup, error)
	SetChecked(context.Context, string, string, bool) error
	SetCheckedAtRevision(context.Context, string, string, bool, int64) error
	HaveThis(context.Context, string) (map[string]bool, error)
	SetHaveThis(context.Context, string, string, bool) error
	ConfirmPurchases(context.Context, string, string, []PurchaseLine) error
	LatestPurchaseReview(context.Context, string) (*RecordedReview, error)
	PurchaseReview(context.Context, string, string) (*RecordedReview, error)
	PurchaseHistory(context.Context, string, string) (PurchaseHistoryPage, error)
	PurchaseSpend(context.Context, string, time.Time, time.Time) (PurchaseSpend, error)
	PreviewPurchaseCorrection(context.Context, string, string, []PurchaseLine) (PurchaseCorrection, error)
	RecoverPurchase(context.Context, string, string, string, []PurchaseLine, string) error
}

type PurchaseHistoryPage struct {
	Reviews            []RecordedReview
	NextBeforeReviewID string
	Stock              []inventory.Event
}

// RecordedReview retains a confirmation's original details after correction or undo.
type RecordedReview struct {
	ID, CreatedAt                    string
	RecoveredAt, ReplacementReviewID string
	Lines                            []PurchaseLine
	RecoveryAvailable                bool
}

// PurchaseLine is the user's reviewed actual for one grocery row.
// Omitted rows are retained with Omitted=true and never create stock events.
type PurchaseLine struct {
	Key, ItemID, Label string
	PickupID           string
	PurchaseOnly       bool
	Amount             decimalx.Decimal
	Unit, Price        string
	Omitted            bool
}

// PersistedState is the user-authored portion of the shopping domain that is
// safe to include in a workspace backup. It deliberately excludes inventory.
type PersistedState struct {
	ManualItems []ManualItem      `json:"manualItems,omitempty"`
	Aisles      Aisles            `json:"aisles,omitzero"`
	Checks      map[string]bool   `json:"checks"`
	HaveThis    map[string]bool   `json:"haveThis"`
	Reviews     []PersistedReview `json:"reviews"`
	Pickups     []Pickup          `json:"pickups,omitempty"`
}

type PersistedReview struct {
	ID                  string          `json:"id"`
	PayloadHash         string          `json:"payloadHash"`
	CreatedAt           string          `json:"createdAt"`
	RecoveredAt         string          `json:"recoveredAt,omitempty"`
	ReplacementReviewID string          `json:"replacementReviewId,omitempty"`
	Lines               []PersistedLine `json:"lines"`
}

type PersistedLine struct {
	PickupID     string `json:"pickupId,omitempty"`
	PurchaseOnly bool   `json:"purchaseOnly,omitempty"`
	Label        string `json:"label,omitempty"`
	Key          string `json:"key"`
	ItemID       string `json:"itemId"`
	Amount       string `json:"amount"`
	Unit         string `json:"unit"`
	Price        string `json:"price"`
	Omitted      bool   `json:"omitted"`
}

type PortableRepository interface {
	Repository
	PersistedState(context.Context, string) (PersistedState, error)
}

type Evidence struct {
	Inventory inventory.Repository
	Costs     cost.Repository
	Now       func() time.Time
}

func Derive(draft planning.Draft, recipes []recipe.Recipe, checked map[string]bool) []Line {
	byID := make(map[string]recipe.Recipe, len(recipes))
	for _, item := range recipes {
		byID[recipeRevisionKey(item.ID, item.Revision)] = item
	}
	lines := make(map[string]*Line)
	uncertain := make(map[string]bool)
	for _, occurrence := range draft.Occurrences {
		// Open, skipped, and social slots without a selected recipe are agenda
		// state, not ingredient demand. Keep them out of the grocery checklist.
		if occurrence.RecipeID == "" {
			continue
		}
		item, ok := byID[recipeRevisionKey(occurrence.RecipeID, occurrence.RecipeRevision)]
		if !ok {
			key := "recipe:" + occurrence.RecipeID
			if lines[key] == nil {
				lines[key] = &Line{Key: key, Label: "Ingredients for " + occurrence.RecipeName, Need: "unknown", Stock: "unknown", Missing: "unknown", PackageCount: "unknown", Price: "unknown", PortionCost: "unknown", CheckoutTotal: "unknown", ActualSpend: "unknown", Amount: decimalx.Unknown}
			}
			lines[key].SourceRecipes = appendUnique(lines[key].SourceRecipes, occurrence.RecipeID)
			continue
		}
		inputs := make(map[string]bool)
		outputs := make(map[string]bool)
		ingredients := make(map[string]recipe.Ingredient)
		for _, ingredient := range item.Ingredients {
			id := ingredient.ID
			if id == "" {
				id = ingredient.Name
			}
			if id != "" {
				ingredients[id] = ingredient
			}
			if ingredient.Name != "" {
				ingredients[ingredient.Name] = ingredient
			}
		}
		for _, method := range item.Methods {
			for _, step := range method.Steps {
				for _, output := range step.Outputs {
					outputs[output] = true
				}
				for _, input := range step.Inputs {
					if input != "" {
						inputs[input] = true
					}
				}
			}
		}
		for output := range outputs {
			if _, isIngredient := ingredients[output]; !isIngredient {
				delete(inputs, output)
			}
		}
		fallbackInput := ""
		if len(inputs) == 0 {
			fallbackInput = "recipe:" + item.ID
			inputs[fallbackInput] = true
		}
		for input := range inputs {
			key := "ingredient:" + input
			if lines[key] == nil {
				label := input
				if input == fallbackInput {
					label = "Ingredients for " + item.Name
				}
				lines[key] = &Line{Key: key, Label: label, Need: "unknown", Stock: "unknown", Missing: "unknown", PackageCount: "unknown", Price: "unknown", PortionCost: "unknown", CheckoutTotal: "unknown", ActualSpend: "unknown", ItemID: input, Amount: decimalx.Unknown}
			}
			if ingredient, found := ingredients[input]; found {
				if lines[key].Label == input && ingredient.Name != "" {
					lines[key].Label = ingredient.Name
				}
				amount, amountErr := decimalx.Parse(ingredient.Amount)
				yield, yieldErr := decimalx.Parse(item.CanonicalYield)
				quantity, quantityErr := decimalx.Parse(occurrence.PrepQuantity())
				if amountErr == nil && yieldErr == nil && quantityErr == nil && !yield.IsZero() && ingredient.Unit != "" {
					scaled, _ := decimalx.Mul(amount, quantity)
					scaled, _ = decimalx.Div(scaled, yield)
					line := lines[key]
					if line.Unit == "" {
						line.Unit = ingredient.Unit
						line.Amount = scaled
					} else if line.Unit == ingredient.Unit && !line.Amount.IsUnknown() {
						line.Amount, _ = decimalx.Add(line.Amount, scaled)
					} else {
						line.Amount = decimalx.Unknown
					}
					if !line.Amount.IsUnknown() {
						line.Need = line.Amount.String() + " " + line.Unit
					}
				} else {
					uncertain[key] = true
				}
			} else {
				uncertain[key] = true
			}
			lines[key].SourceRecipes = appendUnique(lines[key].SourceRecipes, item.ID)
		}
	}
	out := make([]Line, 0, len(lines))
	for _, line := range lines {
		if uncertain[line.Key] || line.Amount.IsUnknown() {
			line.Amount, line.Need = decimalx.Unknown, "unknown"
		}
		line.Checked = checked[line.Key]
		if line.PortionCost == "" {
			line.PortionCost = "unknown"
		}
		if line.CheckoutTotal == "" {
			line.CheckoutTotal = "unknown"
		}
		if line.ActualSpend == "" {
			line.ActualSpend = "unknown"
		}
		out = append(out, *line)
	}
	for i := 0; i < len(out); i++ {
		for j := i + 1; j < len(out); j++ {
			if out[j].Key < out[i].Key {
				out[i], out[j] = out[j], out[i]
			}
		}
	}
	return out
}

func LoadSelectedRecipes(ctx context.Context, recipes recipe.Service, workspaceID string, draft planning.Draft) ([]recipe.Recipe, error) {
	selected := make(map[string]recipe.Recipe)
	for _, occurrence := range draft.Occurrences {
		if occurrence.RecipeID == "" || occurrence.RecipeRevision <= 0 {
			continue
		}
		key := recipeRevisionKey(occurrence.RecipeID, occurrence.RecipeRevision)
		if _, exists := selected[key]; exists {
			continue
		}
		item, err := recipes.GetRevision(ctx, occurrence.RecipeID, workspaceID, occurrence.RecipeRevision)
		if err != nil {
			var missing recipe.ErrNotFound
			if errors.As(err, &missing) {
				continue
			}
			return nil, err
		}
		selected[key] = item
	}
	out := make([]recipe.Recipe, 0, len(selected))
	for _, item := range selected {
		out = append(out, item)
	}
	return out, nil
}

// Enrich uses current inventory and price evidence. Other active demand can
// reduce stock available to this scope without changing the on-hand balance.
func Enrich(ctx context.Context, workspaceID string, lines, competing []Line, inventoryRepo inventory.Repository, costRepo cost.Repository, now time.Time) ([]Line, error) {
	events, err := inventoryRepo.List(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	items := make(map[string]bool, len(lines))
	for _, line := range lines {
		items[line.ItemID] = true
	}
	rawStock := inventory.ProjectRawStock(events, items, false)
	reservations := make(map[string]Line, len(competing))
	for _, line := range competing {
		if line.ItemID != "" {
			prior, exists := reservations[line.ItemID]
			if !exists {
				reservations[line.ItemID] = line
				continue
			}
			if prior.Unit != line.Unit || prior.Amount.IsUnknown() || line.Amount.IsUnknown() {
				prior.Amount = decimalx.Unknown
			} else {
				prior.Amount, _ = decimalx.Add(prior.Amount, line.Amount)
			}
			reservations[line.ItemID] = prior
		}
	}
	for i := range lines {
		line := &lines[i]
		if line.Amount.IsUnknown() || line.Unit == "" || line.ItemID == "" {
			continue
		}
		amount := rawStock.Amount(line.ItemID, line.Unit)
		if !amount.IsUnknown() {
			line.Stock = amount.String() + " " + line.Unit
		}
		available := amount
		if reservation, reserved := reservations[line.ItemID]; reserved && !reservation.Amount.IsZero() {
			available = unreservedStock(amount, reservation, line.Unit)
			line.AvailableStock = "unknown"
			if !available.IsUnknown() {
				line.AvailableStock = available.String() + " " + line.Unit
			}
		}
		observations, err := costRepo.List(ctx, workspaceID, line.ItemID)
		if err != nil {
			return nil, err
		}
		offers, currencies := currentPriceOffers(line.Unit, observations, now)
		if len(currencies) > 1 {
			offers = nil
		}
		stock := cost.Stock{Amount: available, Unit: line.Unit}
		result, err := cost.Calculate(cost.Requirement{ItemID: line.ItemID, Amount: line.Amount, Unit: line.Unit}, stock, offers)
		if err != nil {
			return nil, err
		}
		line.StockConsidered = result.Available
		line.SelectedPackage = result.SelectedPackage
		if !result.Missing.IsUnknown() {
			line.PickupAmount = result.Missing.String()
			line.Missing = result.Missing.String() + " " + line.Unit
		}
		if !result.PackagesToBuy.IsUnknown() {
			line.PackageCount = result.PackagesToBuy.String()
		}
		if selected := result.SelectedPackage; selected != nil {
			line.Price = selected.Price.String() + " / " + selected.Amount.String() + " " + selected.Unit
		}
		line.PortionCost = formatMinor(result.AllocatedMinorCost, result.Currency, offers)
		line.CheckoutTotal = formatMinor(result.CheckoutMinorCost, result.Currency, offers)
		if result.Missing.IsZero() {
			line.checkoutAmount = decimalx.KnownInt(0)
		} else if !result.CheckoutMinorCost.IsUnknown() {
			line.checkoutCurrency = result.Currency
			line.checkoutAmount = majorPrice(result.CheckoutMinorCost, result.SelectedPackage.Price.Exponent)
		}
	}
	return lines, nil
}

func unreservedStock(onHand decimalx.Decimal, reservation Line, unit string) decimalx.Decimal {
	if reservation.Unit != unit || reservation.Amount.IsUnknown() || onHand.IsUnknown() {
		return decimalx.Unknown
	}
	if order, _ := decimalx.Compare(reservation.Amount, onHand); order >= 0 {
		return decimalx.KnownInt(0)
	}
	available, _ := decimalx.Sub(onHand, reservation.Amount)
	return available
}

func formatMinor(value decimalx.Decimal, currency string, offers []cost.Package) string {
	exponent := 0
	for _, offer := range offers {
		if offer.Price.Currency == currency {
			exponent = offer.Price.Exponent
			break
		}
	}
	return formatPriceMinor(value, PriceCurrency{Code: currency, Exponent: exponent})
}

func formatPriceMinor(value decimalx.Decimal, currency PriceCurrency) string {
	if value.IsUnknown() || currency.Code == "" {
		return "unknown"
	}
	return majorPrice(value, currency.Exponent).String() + " " + currency.Code
}

func majorPrice(value decimalx.Decimal, exponent int) decimalx.Decimal {
	denominator := int64(1)
	for i := 0; i < exponent; i++ {
		denominator *= 10
	}
	major, _ := decimalx.Div(value, decimalx.KnownInt(denominator))
	return major
}

func recipeRevisionKey(id string, revision int64) string {
	return id + "@" + fmt.Sprint(revision)
}

func appendUnique(values []string, value string) []string {
	for _, item := range values {
		if item == value {
			return values
		}
	}
	return append(values, value)
}
