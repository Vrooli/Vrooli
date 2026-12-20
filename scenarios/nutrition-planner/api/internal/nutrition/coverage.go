package nutrition

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/schedule"

	"nutrition-planner/internal/catalog"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/inventory"
	"nutrition-planner/internal/nutrients"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/routine"
	"nutrition-planner/internal/supplement"
	"nutrition-planner/internal/units"
)

const LocalDateLayout = "2006-01-02"

type CoverageService struct {
	Activities        *ActivityStore
	Recipes           recipe.Service
	Catalog           catalog.Repository
	Targets           TargetRepository
	Intakes           IntakeRepository
	MealIntakes       MealIntakeRepository
	PreparedIntakes   inventory.PreparedIntakes
	Routines          routine.Repository
	Supplements       supplement.Repository
	SupplementIntakes *supplement.IntakeRepository
	// TargetSearchClock defaults to the monotonic system clock.
	TargetSearchClock schedule.NowSource
}

func NewSQLiteCoverageService(db database.SQLTxExecutor, clock schedule.Clock, recipes recipe.Service) *CoverageService {
	intakes := supplement.NewIntakeRepository(db)
	return &CoverageService{
		Activities: NewActivityStore(db),
		Recipes:    recipes, Catalog: catalog.NewSQLiteRepository(db, clock),
		Targets: NewSQLiteTargetRepository(db, clock), Intakes: NewSQLiteIntakeRepository(db, clock),
		MealIntakes:     NewMealIntakeRepository(db),
		PreparedIntakes: inventory.NewPreparedIntakes(db),
		Routines:        routine.NewSQLiteRepository(db, clock), Supplements: supplement.NewSQLiteRepository(db, clock),
		SupplementIntakes: &intakes,
	}
}

type CoverageSource struct {
	Label     string `json:"label"`
	Reference string `json:"reference"`
	Kind      string `json:"kind"`
}

type CoverageTarget struct {
	Lower       string           `json:"lower"`
	Upper       string           `json:"upper"`
	Status      EvaluationStatus `json:"status"`
	Reason      string           `json:"reason"`
	Provenance  string           `json:"provenance"`
	Enforcement string           `json:"enforcement"`
}

type CoverageNutrient struct {
	NutrientID string           `json:"nutrientId"`
	Known      string           `json:"known"`
	Unit       string           `json:"unit"`
	Complete   bool             `json:"complete"`
	Unresolved []string         `json:"unresolved"`
	Sources    []CoverageSource `json:"sources"`
	Targets    []CoverageTarget `json:"targets"`
}

type CoverageSlice struct {
	Nutrients          []CoverageNutrient  `json:"nutrients"`
	Unresolved         []string            `json:"unresolved"`
	Contributions      []string            `json:"contributions"`
	SupplementOverlaps []SupplementOverlap `json:"supplementOverlaps,omitempty"`
}

type DailyCoverage struct {
	Date            string            `json:"date"`
	Planned         CoverageSlice     `json:"planned"`
	Recorded        CoverageSlice     `json:"recorded"`
	Expected        CoverageSlice     `json:"expected"`
	MealIntakes     []MealIntake      `json:"mealIntakes"`
	PreparedIntakes []inventory.Event `json:"preparedIntakes"`
}

var standardNutrients = []string{
	"energy_kcal", "protein", "carbohydrate", "fat", "fiber",
	"calcium", "iron", "magnesium", "potassium", "sodium",
	"vitamin_a", "vitamin_c", "vitamin_d", "vitamin_b12", "folate_equivalents",
	"vitamin_e", "vitamin_k", "thiamin", "riboflavin", "niacin_equivalents", "vitamin_b6",
	"choline", "iodine", "phosphorus", "zinc", "selenium", "copper", "manganese", "omega3_ala", "omega3_epa", "omega3_dha", "omega6_la",
}

type measuredNutrient struct {
	unit   string
	amount decimalx.Decimal
	source CoverageSource
}

type contributor struct {
	label   string
	gap     string
	values  map[string]measuredNutrient
	limited bool
	ignored map[string]bool
	product *coverageProduct
}

type coverageRead struct {
	CoverageService
	ctx       context.Context
	workspace string
	recipes   map[string]recipe.Recipe
	catalog   map[string]catalog.Revision
	rawBasis  map[string][]inventory.Event
}

func (s CoverageService) read(ctx context.Context, workspace string) *coverageRead {
	return &coverageRead{CoverageService: s, ctx: ctx, workspace: workspace, recipes: map[string]recipe.Recipe{}, catalog: map[string]catalog.Revision{}, rawBasis: map[string][]inventory.Event{}}
}

func (s CoverageService) RecipeCoverage(ctx context.Context, workspace, id string, rev int64, quantity decimalx.Decimal) (CoverageSlice, error) {
	read := s.read(ctx, workspace)
	facts, err := read.meal(id, rev, "Selected recipe", quantity)
	if err != nil {
		return CoverageSlice{}, err
	}
	return summarize(facts, nil, "", time.Time{}), nil
}

func (s CoverageService) Analyze(ctx context.Context, workspace string, draft planning.Draft, from, to, localDate time.Time) ([]DailyCoverage, error) {
	return s.AnalyzeAt(ctx, workspace, draft, from, to, localDate, "")
}

func (s CoverageService) AnalyzeAt(ctx context.Context, workspace string, draft planning.Draft, from, to, localDate time.Time, localTime string) ([]DailyCoverage, error) {
	targets, err := s.Targets.List(ctx, workspace)
	if err != nil {
		return nil, err
	}
	fromDate, toDate := from.Format(LocalDateLayout), to.Format(LocalDateLayout)
	events, err := s.Intakes.ListRange(ctx, workspace, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	logged, err := s.MealIntakes.List(ctx, workspace, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	var prepared []inventory.Event
	if s.PreparedIntakes.Available() {
		prepared, err = s.PreparedIntakes.List(ctx, workspace, fromDate, toDate)
		if err != nil {
			return nil, err
		}
	}
	templates, err := s.Routines.List(ctx, workspace)
	if err != nil {
		return nil, err
	}
	projection, err := routine.Generate(templates, fromDate, toDate)
	if err != nil {
		return nil, err
	}
	schedules, err := s.Supplements.List(ctx, workspace)
	if err != nil {
		return nil, err
	}
	supplementIntakes, err := s.activeSupplementIntakes(ctx, workspace, fromDate, toDate)
	if err != nil {
		return nil, err
	}

	read := s.read(ctx, workspace)
	current := localDate.Format(LocalDateLayout)
	activeEvents := currentIntakes(events)
	activePrepared := inventory.ActivePrepared(prepared)
	var days []DailyCoverage
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		date := day.Format(LocalDateLayout)
		daySlots := make(map[string]planning.Occurrence)
		partialGaps := make(map[string]bool)
		for _, item := range draft.Occurrences {
			if item.Date == date {
				daySlots[slotKey(item.SlotName)] = item
			}
		}
		for _, item := range draft.Unresolved {
			if item.Date == date {
				key := slotKey(item.SlotName)
				if _, exists := daySlots[key]; !exists {
					daySlots[key] = planning.Occurrence{Date: date, SlotName: key, Reason: item.Message}
				} else if item.Code == planning.PreparedShortfallGap && item.Quantity != "0" {
					partialGaps[key] = true
				}
			}
		}
		if err := read.completeDaySlots(date, daySlots, projection); err != nil {
			return nil, err
		}

		bySlot := map[string]MealIntake{}
		var dayLogs []MealIntake
		for _, item := range logged {
			if item.Date == date {
				bySlot[slotKey(item.SlotName)] = item
				dayLogs = append(dayLogs, item)
				if _, exists := daySlots[slotKey(item.SlotName)]; !exists {
					daySlots[slotKey(item.SlotName)] = planning.Occurrence{Date: date, SlotName: item.SlotName}
				}
			}
		}
		preparedBySlot := activePreparedBySlot(activePrepared, date)
		var dayPrepared []inventory.Event
		for _, event := range prepared {
			if event.Intake.Date == date {
				dayPrepared = append(dayPrepared, event)
			}
		}
		for key := range preparedBySlot {
			if _, exists := daySlots[key]; !exists {
				daySlots[key] = planning.Occurrence{Date: date, SlotName: key}
			}
		}

		manualBySlot := map[string][]IntakeEvent{}
		var manualStandalone []contributor
		for _, event := range activeEvents {
			if event.Date != date {
				continue
			}
			matches := slotsForIntake(event, daySlots, bySlot, preparedBySlot)
			switch len(matches) {
			case 0:
				manualStandalone = append(manualStandalone, recordedValue(event))
			case 1:
				manualBySlot[matches[0]] = append(manualBySlot[matches[0]], event)
			default:
				manualStandalone = append(manualStandalone, recordedValue(event))
				for _, key := range matches {
					if len(manualBySlot[key]) == 0 {
						manualBySlot[key] = nil
					}
				}
			}
		}
		recorded := slices.Clone(manualStandalone)
		expected := slices.Clone(manualStandalone)
		var planned []contributor
		keys := make([]string, 0, len(daySlots))
		for key := range daySlots {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			item := daySlots[key]
			label := mealLabel(item)
			meals, err := read.plannedMeal(item)
			if err != nil {
				return nil, err
			}
			planned = append(planned, meals...)
			if partialGaps[key] {
				gap := contributor{label: key, gap: "a planned portion has no meal assigned"}
				planned = append(planned, gap)
				expected = append(expected, gap)
			}

			actual, consumed := bySlot[key]
			manual, manuallyLinked := manualBySlot[key]
			overrides := map[string]bool{}
			for _, event := range manual {
				overrides[event.NutrientID] = true
			}
			if linked := preparedBySlot[key]; len(linked) > 0 {
				remaining, _ := decimalx.Parse(item.Quantity)
				for _, portion := range linked {
					eaten, err := read.preparedMeal(portion, key+" · recorded prepared portion")
					if err != nil {
						return nil, err
					}
					for i := range eaten {
						eaten[i].ignored = overrides
					}
					recorded = append(recorded, eaten...)
					expected = append(expected, eaten...)
					if portion.RecipeID == item.RecipeID && portion.Intake.RecipeRevision == item.RecipeRevision {
						remaining, _ = decimalx.Sub(remaining, portion.Amount)
					}
				}
				if date >= current && isPositive(remaining) {
					facts, err := read.meal(item.RecipeID, item.RecipeRevision, label+" · remaining", remaining)
					if err != nil {
						return nil, err
					}
					expected = append(expected, facts...)
				} else if date < current && isPositive(remaining) {
					expected = append(expected, contributor{label: key, gap: "remaining portions were never recorded"})
				}
			} else if consumed {
				eaten, err := read.meal(actual.RecipeID, actual.RecipeRevision, key+" · recorded meal", actual.Quantity)
				if err != nil {
					return nil, err
				}
				for i := range eaten {
					eaten[i].ignored = overrides
				}
				recorded = append(recorded, eaten...)
				expected = append(expected, eaten...)
				if date >= current && actual.RecipeID == item.RecipeID && actual.RecipeRevision == item.RecipeRevision && isPositive(actual.RemainingQuantity) {
					remaining, err := read.meal(item.RecipeID, item.RecipeRevision, label+" · remaining", actual.RemainingQuantity)
					if err != nil {
						return nil, err
					}
					expected = append(expected, remaining...)
				} else if date < current && isPositive(actual.RemainingQuantity) {
					expected = append(expected, contributor{label: key, gap: "remaining portions were never recorded"})
				}
			} else if manuallyLinked {
				// These nutrient records establish a known subtotal but do not
				// establish a full portion or authorize using the full plan.
				recorded = append(recorded, contributor{label: key, gap: "a full meal portion has not been recorded"})
				expected = append(expected, contributor{label: key, gap: "remaining portions are unknown"})
			} else {
				unlogged := contributor{label: key, gap: "intake not recorded"}
				recorded = append(recorded, unlogged)
				if date < current {
					expected = append(expected, unlogged)
				} else {
					expected = append(expected, meals...)
				}
			}
			for _, event := range manual {
				value := recordedValue(event)
				recorded = append(recorded, value)
				expected = append(expected, value)
			}
		}
		supplementPlanned, supplementRecorded, supplementExpected, err := read.supplementCoverage(day, current, localTime, schedules, supplementIntakes[date])
		if err != nil {
			return nil, err
		}
		days = append(days, DailyCoverage{Date: date,
			Planned:  summarizeDay(planned, supplementPlanned, targets, "planned_day", day),
			Recorded: summarizeDay(recorded, supplementRecorded, targets, "recorded_so_far", day),
			Expected: summarizeDay(expected, supplementExpected, targets, "expected_day", day), MealIntakes: dayLogs, PreparedIntakes: dayPrepared})
	}
	return days, nil
}

func (r *coverageRead) completeDaySlots(date string, daySlots map[string]planning.Occurrence, projection []routine.Occurrence) error {
	routineBySlot := map[string][]routine.Occurrence{}
	for _, item := range projection {
		if item.Date == date {
			key := slotKey(item.SlotName)
			if _, planned := daySlots[key]; !planned {
				routineBySlot[key] = append(routineBySlot[key], item)
			}
		}
	}
	for key, matches := range routineBySlot {
		item := matches[0]
		occurrence := planning.Occurrence{Date: date, SlotName: key, Mode: item.Mode, Quantity: item.Quantity.String()}
		if len(matches) > 1 {
			occurrence.Reason = "Multiple routines apply. Choose a meal for this slot."
		} else if item.RecipeID != "" && (item.Mode == "fixed" || item.Mode == "flexible") {
			currentRecipe, failure := r.Recipes.Get(r.ctx, item.RecipeID, r.workspace)
			if failure == nil {
				occurrence.RecipeID, occurrence.RecipeRevision, occurrence.RecipeName = currentRecipe.ID, currentRecipe.Revision, currentRecipe.Name
			} else if !isRecipeUnavailable(failure) {
				return failure
			} else {
				occurrence.Reason = "Routine recipe is unavailable"
			}
		}
		daySlots[key] = occurrence
	}
	for _, slot := range []string{"breakfast", "lunch", "dinner"} {
		if _, exists := daySlots[slot]; !exists {
			daySlots[slot] = planning.Occurrence{Date: date, SlotName: slot}
		}
	}
	return nil
}

func slotsForIntake(event IntakeEvent, slots map[string]planning.Occurrence, logged map[string]MealIntake, prepared map[string][]inventory.Event) []string {
	var found []string
	if event.RecipeID == "" || event.RecipeRevision <= 0 {
		return found
	}
	for key, item := range slots {
		actual, consumed := logged[key]
		if linked := prepared[key]; len(linked) > 0 {
			if slices.ContainsFunc(linked, func(portion inventory.Event) bool {
				return portion.RecipeID == event.RecipeID && portion.Intake.RecipeRevision == event.RecipeRevision
			}) {
				found = append(found, key)
			}
			continue
		}
		if consumed && actual.RecipeID == event.RecipeID && actual.RecipeRevision == event.RecipeRevision ||
			!consumed && item.RecipeID == event.RecipeID && item.RecipeRevision == event.RecipeRevision {
			found = append(found, key)
		}
	}
	return found
}

func currentIntakes(events []IntakeEvent) []IntakeEvent {
	replaced := make(map[string]bool)
	byID := make(map[string]IntakeEvent, len(events))
	for _, event := range events {
		byID[event.ID] = event
	}
	for _, event := range events {
		if previous, ok := byID[event.CorrectionOf]; ok && previous.Date == event.Date && previous.NutrientID == event.NutrientID {
			replaced[previous.ID] = true
		}
	}
	var active []IntakeEvent
	for _, event := range events {
		if !replaced[event.ID] {
			if event.RecipeID == "" {
				seen := make(map[string]bool)
				for ref := event.CorrectionOf; ref != "" && !seen[ref]; {
					seen[ref] = true
					prior, ok := byID[ref]
					if !ok || prior.Date != event.Date || prior.NutrientID != event.NutrientID {
						break
					}
					if prior.RecipeID != "" {
						event.RecipeID, event.RecipeRevision = prior.RecipeID, prior.RecipeRevision
						break
					}
					ref = prior.CorrectionOf
				}
			}
			active = append(active, event)
		}
	}
	return active
}

func recordedValue(event IntakeEvent) contributor {
	label := "Logged nutrient intake"
	amount := event.Amount
	if !isPositive(amount) {
		amount = decimalx.Unknown
	}
	return contributor{label: label, limited: true, values: map[string]measuredNutrient{
		event.NutrientID: {event.Unit, amount, CoverageSource{label, "", "recorded"}},
	}}
}

func slotKey(slot string) string {
	if slot == "" {
		return "meal"
	}
	return slot
}

func isRecipeUnavailable(err error) bool {
	var notFound recipe.ErrNotFound
	var forbidden recipe.ErrForbidden
	return errors.As(err, &notFound) || errors.As(err, &forbidden)
}

func mealLabel(item planning.Occurrence) string {
	label := slotKey(item.SlotName)
	if item.RecipeName != "" {
		label += " · " + item.RecipeName
	}
	return label
}

func (r *coverageRead) plannedMeal(item planning.Occurrence) ([]contributor, error) {
	quantity, _ := decimalx.Parse(item.Quantity)
	meals, err := r.meal(item.RecipeID, item.RecipeRevision, mealLabel(item), quantity)
	if err == nil && item.RecipeID == "" && item.Reason != "" {
		meals[0].gap = item.Reason
	}
	return meals, err
}

func (r *coverageRead) meal(id string, rev int64, label string, quantity decimalx.Decimal) ([]contributor, error) {
	switch {
	case id == "":
		return []contributor{{label: label, gap: "no food is specified"}}, nil
	case rev <= 0:
		return []contributor{{label: label, gap: "recipe revision is missing"}}, nil
	case !isPositive(quantity):
		return []contributor{{label: label, gap: "portion quantity is unknown"}}, nil
	}
	key := recipeVersionKey(id, rev)
	item, ok := r.recipes[key]
	if !ok {
		var err error
		item, err = r.Recipes.GetRevision(r.ctx, id, r.workspace, rev)
		if isRecipeUnavailable(err) {
			return []contributor{{label: label, gap: "pinned recipe is unavailable"}}, nil
		}
		if err != nil {
			return nil, err
		}
		r.recipes[key] = item
	}
	yield, _ := decimalx.Parse(item.CanonicalYield)
	if !isPositive(yield) {
		return []contributor{{label: label, gap: "recipe yield is unknown"}}, nil
	}
	if len(item.Ingredients) == 0 {
		return []contributor{{label: label, gap: "recipe ingredients are missing"}}, nil
	}
	ratio, _ := decimalx.Div(quantity, yield)
	var facts []contributor
	for _, ingredient := range item.Ingredients {
		title := label + " · " + ingredient.Name
		amount, _ := decimalx.Parse(ingredient.Amount)
		if !isPositive(amount) {
			facts = append(facts, contributor{label: title, gap: "ingredient quantity is unknown"})
			continue
		}
		amount, _ = decimalx.Mul(ratio, amount)
		fact, err := r.food(ingredient.CatalogRevisionID, ingredient.CatalogRevision, title, amount, ingredient.Unit)
		if err != nil {
			return nil, err
		}
		facts = append(facts, fact)
	}
	return facts, nil
}

func recipeVersionKey(id string, rev int64) string { return fmt.Sprintf("%s:%d", id, rev) }

func (r *coverageRead) food(id string, rev int64, label string, quantity decimalx.Decimal, unit string) (contributor, error) {
	result := contributor{label: label}
	if id == "" || rev <= 0 {
		result.gap = "no pinned food evidence"
		return result, nil
	}
	key := fmt.Sprintf("%s:%d", id, rev)
	revision, ok := r.catalog[key]
	if !ok {
		item, err := r.Catalog.Get(r.ctx, id, r.workspace, rev)
		var unavailable catalog.ErrNotFound
		if errors.As(err, &unavailable) {
			result.gap = "pinned food evidence is unavailable"
			return result, nil
		}
		if err != nil {
			return contributor{}, err
		}
		r.catalog[key] = item
		revision = item
	}
	result.values = map[string]measuredNutrient{}
	for _, value := range revision.Nutrients {
		// More than one row for the same nutrient needs explicit source selection.
		if _, duplicate := result.values[value.NutrientID]; duplicate {
			result.values[value.NutrientID] = measuredNutrient{amount: decimalx.Unknown}
			continue
		}
		base := convertCoverageUnit(quantity, unit, value.BasisUnit)
		total := decimalx.Unknown
		nonnegative, _ := decimalx.Compare(value.Amount, decimalx.KnownInt(0))
		if !base.IsUnknown() && !value.Amount.IsUnknown() && nonnegative >= 0 && isPositive(value.Basis) {
			scale, _ := decimalx.Div(base, value.Basis)
			total, _ = decimalx.Mul(value.Amount, scale)
		}
		ref := value.SourceRef
		if ref == "" {
			ref = revision.SourceRef
		}
		result.values[value.NutrientID] = measuredNutrient{value.Unit, total, CoverageSource{revision.Name, ref, string(value.Evidence)}}
	}
	if len(result.values) == 0 {
		result.gap = "no nutrients are mapped"
	} else {
		result.product = newCoverageProduct(revision, label, quantity, unit)
	}
	return result, nil
}

func isPositive(value decimalx.Decimal) bool {
	cmp, err := decimalx.Compare(value, decimalx.KnownInt(0))
	return err == nil && cmp > 0
}

func convertCoverageUnit(amount decimalx.Decimal, from, to string) decimalx.Decimal {
	from, to = strings.ToLower(strings.TrimSpace(from)), strings.ToLower(strings.TrimSpace(to))
	if from != "" && from == to {
		return amount
	}
	a, compatibleA := units.Lookup(from)
	b, compatibleB := units.Lookup(to)
	if !compatibleA || !compatibleB || a.Dimension != b.Dimension {
		return decimalx.Unknown
	}
	numer, _ := decimalx.Mul(amount, decimalx.KnownInt(a.ToBase*b.BaseScale))
	result, _ := decimalx.Div(numer, decimalx.KnownInt(a.BaseScale*b.ToBase))
	return result
}

func dailyTargets(targets []Target, scope, date string) []Target {
	var selected []Target
	seenTargets := map[string]bool{}
	for _, item := range targets {
		if item.Scope == scope && item.Period == "local_day" && item.Active && !seenTargets[item.ID] &&
			item.EffectiveFrom.Format(LocalDateLayout) <= date &&
			(item.EffectiveTo == nil || item.EffectiveTo.Format(LocalDateLayout) >= date) {
			seenTargets[item.ID] = true
			selected = append(selected, item)
		}
	}
	return selected
}

func summarize(facts []contributor, targets []Target, scope string, day time.Time) CoverageSlice {
	out := CoverageSlice{Nutrients: []CoverageNutrient{}, Unresolved: []string{}, Contributions: []string{}}
	ids := map[string]string{}
	order := make([]string, 0)
	for _, id := range standardNutrients {
		item, _ := nutrients.Lookup(id)
		ids[id] = item.CanonicalUnit
		order = append(order, id)
	}
	selected := dailyTargets(targets, scope, day.Format(LocalDateLayout))
	extra := make([]string, 0)
	for _, fact := range facts {
		if fact.gap != "" {
			out.Unresolved = append(out.Unresolved, fact.label+": "+fact.gap)
		} else {
			out.Contributions = append(out.Contributions, fact.label)
		}
		for id, value := range fact.values {
			if _, exists := ids[id]; !exists {
				if registered, ok := nutrients.Lookup(id); ok {
					ids[id] = registered.CanonicalUnit
				} else {
					ids[id] = value.unit
				}
				extra = append(extra, id)
			} else if ids[id] == "" && value.unit != "" {
				ids[id] = value.unit
			}
		}
	}
	for _, target := range selected {
		if _, exists := ids[target.NutrientID]; !exists {
			registered, _ := nutrients.Lookup(target.NutrientID)
			ids[target.NutrientID] = registered.CanonicalUnit
			extra = append(extra, target.NutrientID)
		}
	}
	sort.Strings(extra)
	order = append(order, extra...)
	for _, id := range order {
		info := CoverageNutrient{NutrientID: id, Unit: ids[id], Known: "unknown", Unresolved: []string{}, Sources: []CoverageSource{}, Targets: []CoverageTarget{}}
		result, measured, _ := measureNutrient(facts, id, info.Unit, &info)
		info.Complete = result.Complete && measured > 0
		result.Complete = info.Complete
		if measured > 0 {
			info.Known = result.Known.RoundedString(6)
		}
		for _, target := range selected {
			if target.NutrientID == id {
				evaluation := Evaluate(result, target)
				if measured == 0 {
					evaluation = Evaluation{Status: Unknown, Reason: "no compatible evidence is available"}
				}
				info.Targets = append(info.Targets, CoverageTarget{target.Lower.String(), target.Upper.String(), evaluation.Status, evaluation.Reason, target.Provenance, target.Enforcement})
			}
		}
		info.Sources = slices.Compact(info.Sources)
		out.Nutrients = append(out.Nutrients, info)
	}
	out.Unresolved = slices.Compact(out.Unresolved)
	out.Contributions = slices.Compact(out.Contributions)
	return out
}

func measureNutrient(facts []contributor, id, unit string, info *CoverageNutrient) (Result, int, int) {
	result := Result{NutrientID: id, Known: decimalx.KnownInt(0), Complete: len(facts) != 0}
	measured, gaps := 0, 0
	for _, fact := range facts {
		if fact.ignored[id] {
			continue
		}
		value, ok := fact.values[id]
		if !ok && fact.limited && fact.gap == "" {
			continue
		}
		var why string
		switch {
		case fact.gap != "":
			why = fact.gap
		case !ok:
			why = "nutrient value is missing"
		default:
			amount := convertCoverageUnit(value.amount, value.unit, unit)
			if amount.IsUnknown() {
				why = "evidence units or amount are unresolved"
			} else {
				if info != nil {
					info.Sources = append(info.Sources, value.source)
				}
				if value.source.Kind == "" || value.source.Kind == string(catalog.EvidenceEstimate) {
					why = "only an estimate or an unspecified source is available"
				} else {
					result.Known, _ = decimalx.Add(result.Known, amount)
					measured++
				}
			}
		}
		if why != "" {
			gaps++
			result.Complete = false
			if info != nil {
				info.Unresolved = append(info.Unresolved, fact.label+": "+why)
			}
		}
	}
	return result, measured, gaps
}
