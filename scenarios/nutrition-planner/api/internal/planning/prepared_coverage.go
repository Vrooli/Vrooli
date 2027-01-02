package planning

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"nutrition-planner/internal/decimalx"
)

const preparedServingUnit = "servings"

// PreparedBatch is stock evidence linked to the plan slot that produced it.
type PreparedBatch struct {
	ID        string
	Source    MealSlotKey
	Recipe    RecipeVersion
	Unit      string
	Yield     decimalx.Decimal
	Available decimalx.Decimal
}

// PreparedPortionEvent attributes a stock debit to an optional plan slot.
// A correction reverses a specific debit of the same amount from the same batch.
type PreparedPortionEvent struct {
	ID       string
	BatchID  string
	Reverses string
	Meal     MealSlotKey
	Amount   decimalx.Decimal
}

type PreparedCoverageState string

const (
	PreparedCovered   PreparedCoverageState = "covered"
	PreparedPartial   PreparedCoverageState = "partial"
	PreparedShortfall PreparedCoverageState = "shortfall"
	PreparedUnknown   PreparedCoverageState = "unknown"
)

// PreparedCoverage describes one source and all of its valid reservations.
// Actual is measured yield. Available is current stock after recorded debits.
type PreparedCoverage struct {
	Source       MealSlotKey
	Recipe       RecipeVersion
	BatchIDs     []string
	Unit         string
	Planned      decimalx.Decimal
	Actual       decimalx.Decimal
	Available    decimalx.Decimal
	Shortfall    decimalx.Decimal
	Reservations []PreparedReservation
}

type PreparedReservation struct {
	Meal        MealSlotKey
	Requested   decimalx.Decimal // Household demand in servings.
	Consumed    decimalx.Decimal // Active prepared intake attributed to this slot.
	Outstanding decimalx.Decimal // Requested servings still needed after attributed intake.
	Reserved    decimalx.Decimal // The part of Outstanding allocated from current stock.
	Shortfall   decimalx.Decimal
	State       PreparedCoverageState
	Locked      bool
	Recorded    bool
}

// ProjectPreparedCoverage projects reservations without mutating either plans
// or stock. The source meal has priority, followed by its dependents in meal order.
func ProjectPreparedCoverage(occurrences []Occurrence, batches []PreparedBatch, events []PreparedPortionEvent) []PreparedCoverage {
	bySlot := make(map[MealSlotKey]Occurrence, len(occurrences))
	ambiguous := make(map[MealSlotKey]bool)
	for _, meal := range occurrences {
		key := meal.Key()
		if _, exists := bySlot[key]; exists {
			ambiguous[key] = true
		}
		bySlot[key] = meal
	}

	groups := make(map[MealSlotKey][]Occurrence)
	uniqueBatches, conflictingBatches := indexPreparedBatches(batches)
	sourceBatches := make(map[MealSlotKey][]PreparedBatch)
	for _, batch := range batches {
		source, exists := bySlot[batch.Source]
		if !exists || ambiguous[batch.Source] || !validPreparedSource(source) || source.RecipeVersion() != batch.Recipe {
			continue
		}
		if _, exists := groups[batch.Source]; !exists {
			groups[batch.Source] = []Occurrence{source}
		}
	}
	for _, batch := range uniqueBatches {
		if _, exists := groups[batch.Source]; exists && bySlot[batch.Source].RecipeVersion() == batch.Recipe {
			sourceBatches[batch.Source] = append(sourceBatches[batch.Source], batch)
		}
	}

	for mealKey, meal := range bySlot {
		sourceKey := meal.LeftoverSource()
		source, exists := bySlot[sourceKey]
		if !exists || ambiguous[sourceKey] || ambiguous[mealKey] || !validPreparedSource(source) ||
			!withinLeftoverWindow(sourceKey.Date, meal.Date) || source.RecipeVersion() != meal.RecipeVersion() {
			continue
		}
		if _, exists := groups[sourceKey]; !exists {
			groups[sourceKey] = []Occurrence{source}
		}
		groups[sourceKey] = append(groups[sourceKey], meal)
	}

	keys := make([]MealSlotKey, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	slices.SortFunc(keys, CompareMealSlots)
	active := activePreparedPortions(events)
	result := make([]PreparedCoverage, 0, len(keys))
	for _, key := range keys {
		meals := groups[key]
		slices.SortFunc(meals[1:], func(a, b Occurrence) int {
			return CompareMealSlots(a.Key(), b.Key())
		})
		result = append(result, allocatePrepared(key, meals, sourceBatches[key], conflictingBatches, active))
	}
	return result
}

func validPreparedSource(meal Occurrence) bool {
	return meal.LeftoverSource() == (MealSlotKey{}) && meal.RecipeID != "" && meal.RecipeRevision > 0
}

// CompareMealSlots orders saved local dates and the usual daily meal slots.
// Custom slots use their names as a stable fallback after the usual slots.
func CompareMealSlots(a, b MealSlotKey) int {
	return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(mealSlotOrder(a.Slot), mealSlotOrder(b.Slot)), cmp.Compare(a.Slot, b.Slot))
}

func mealSlotOrder(slot string) int {
	switch slot {
	case "breakfast":
		return 0
	case "lunch":
		return 1
	case "dinner":
		return 2
	case "snack":
		return 3
	default:
		return 4
	}
}

func indexPreparedBatches(batches []PreparedBatch) (map[string]PreparedBatch, map[MealSlotKey]bool) {
	index := make(map[string]PreparedBatch, len(batches))
	conflicts := make(map[MealSlotKey]bool)
	conflictingIDs := make(map[string]bool)
	for _, batch := range batches {
		if batch.ID == "" {
			conflicts[batch.Source] = true
			continue
		}
		if previous, exists := index[batch.ID]; exists {
			if previous.Source != batch.Source || previous.Recipe != batch.Recipe || previous.Unit != batch.Unit ||
				previous.Yield.String() != batch.Yield.String() || previous.Available.String() != batch.Available.String() {
				conflicts[previous.Source], conflicts[batch.Source] = true, true
				conflictingIDs[batch.ID] = true
			}
			continue
		}
		index[batch.ID] = batch
	}
	// Conflicting copies cannot contribute measured stock to any source.
	for id := range conflictingIDs {
		delete(index, id)
	}
	return index, conflicts
}

func activePreparedPortions(events []PreparedPortionEvent) map[string][]PreparedPortionEvent {
	index := make(map[string]PreparedPortionEvent, len(events))
	conflicts := make(map[string]bool)
	for _, event := range events {
		if event.ID == "" || event.BatchID == "" || !decimalGreater(event.Amount, decimalx.KnownInt(0)) {
			continue
		}
		if previous, exists := index[event.ID]; exists {
			if previous.BatchID != event.BatchID || previous.Reverses != event.Reverses || previous.Meal != event.Meal || previous.Amount.String() != event.Amount.String() {
				conflicts[event.ID] = true
			}
			continue
		}
		index[event.ID] = event
	}
	reversed := make(map[string]bool)
	for id, event := range index {
		original, exists := index[event.Reverses]
		if exists && !conflicts[id] && !conflicts[original.ID] && original.Reverses == "" &&
			original.BatchID == event.BatchID && original.Amount.String() == event.Amount.String() {
			reversed[original.ID] = true
		}
	}
	active := make(map[string][]PreparedPortionEvent)
	for id, event := range index {
		if event.Reverses == "" && !reversed[id] && !conflicts[id] {
			active[event.BatchID] = append(active[event.BatchID], event)
		}
	}
	return active
}

func allocatePrepared(source MealSlotKey, meals []Occurrence, batches []PreparedBatch, conflicts map[MealSlotKey]bool, active map[string][]PreparedPortionEvent) PreparedCoverage {
	zero := decimalx.KnownInt(0)
	coverage := PreparedCoverage{
		Source: source, Recipe: meals[0].RecipeVersion(), Unit: preparedServingUnit,
		Planned: zero, Actual: zero, Available: zero, Shortfall: zero,
	}
	consumed := make(map[MealSlotKey]decimalx.Decimal, len(meals))
	for _, meal := range meals {
		consumed[meal.Key()] = zero
	}
	recorded := make(map[MealSlotKey]bool)
	unmeasured := conflicts[source] || len(batches) == 0
	for _, batch := range batches {
		coverage.BatchIDs = append(coverage.BatchIDs, batch.ID)
		measured := batch.Measured()
		unmeasured = unmeasured || !measured
		if measured {
			coverage.Actual, _ = decimalx.Add(coverage.Actual, batch.Yield)
			coverage.Available, _ = decimalx.Add(coverage.Available, batch.Available)
		}

		debited, _ := decimalx.Sub(batch.Yield, batch.Available)
		events := active[batch.ID]
		eventTotal := zero
		for _, event := range events {
			eventTotal, _ = decimalx.Add(eventTotal, event.Amount)
		}
		attributable := measured && !decimalGreater(eventTotal, debited)
		for _, event := range events {
			amount, exists := consumed[event.Meal]
			if !exists {
				continue
			}
			recorded[event.Meal] = true
			if attributable {
				consumed[event.Meal], _ = decimalx.Add(amount, event.Amount)
			} else {
				consumed[event.Meal] = decimalx.Unknown
			}
		}
	}

	slices.Sort(coverage.BatchIDs)
	remaining := coverage.Available
	if unmeasured {
		coverage.Actual, coverage.Available = decimalx.Unknown, decimalx.Unknown
	}
	for _, meal := range meals {
		key := meal.Key()
		requested, _ := positivePortions(meal.PrepQuantity())
		outstanding, _ := decimalx.Sub(requested, consumed[key])
		if decimalGreater(zero, outstanding) {
			outstanding = zero
		}
		coverage.Planned, _ = decimalx.Add(coverage.Planned, requested)

		reservation := PreparedReservation{
			Meal: key, Requested: requested, Consumed: consumed[key], Outstanding: outstanding,
			Locked: meal.Locked, Recorded: recorded[key],
		}
		reservation.Reserved, reservation.Shortfall, reservation.State = reservePrepared(outstanding, remaining, unmeasured)
		if reservation.State == PreparedShortfall && decimalGreater(reservation.Consumed, zero) {
			reservation.State = PreparedPartial
		}
		if outstanding.IsUnknown() {
			// An earlier reservation may still consume every known serving.
			remaining, unmeasured = zero, true
		} else if !reservation.Reserved.IsUnknown() {
			remaining, _ = decimalx.Sub(remaining, reservation.Reserved)
		}
		coverage.Shortfall, _ = decimalx.Add(coverage.Shortfall, reservation.Shortfall)
		coverage.Reservations = append(coverage.Reservations, reservation)
	}
	return coverage
}

func (batch PreparedBatch) Measured() bool {
	switch strings.ToLower(strings.TrimSpace(batch.Unit)) {
	case "serving", "servings", "portion", "portions":
		zero := decimalx.KnownInt(0)
		return !batch.Available.IsUnknown() && decimalGreater(batch.Yield, zero) &&
			!decimalGreater(zero, batch.Available) && !decimalGreater(batch.Available, batch.Yield)
	default:
		return false
	}
}

func reservePrepared(outstanding, available decimalx.Decimal, unmeasured bool) (reserved, shortfall decimalx.Decimal, state PreparedCoverageState) {
	if outstanding.IsUnknown() {
		return decimalx.Unknown, decimalx.Unknown, PreparedUnknown
	}
	if !decimalGreater(outstanding, available) {
		return outstanding, decimalx.KnownInt(0), PreparedCovered
	}
	if unmeasured {
		if available.IsZero() {
			return decimalx.Unknown, decimalx.Unknown, PreparedUnknown
		}
		return available, decimalx.Unknown, PreparedUnknown
	}
	shortfall, _ = decimalx.Sub(outstanding, available)
	if available.IsZero() {
		return available, shortfall, PreparedShortfall
	}
	return available, shortfall, PreparedPartial
}

func decimalGreater(a, b decimalx.Decimal) bool {
	order, err := decimalx.Compare(a, b)
	return err == nil && order > 0
}

type PreparedRepairAction string

const (
	PreparedRepairReduce     PreparedRepairAction = "reduce"
	PreparedRepairReplace    PreparedRepairAction = "replace"
	PreparedRepairUnresolved PreparedRepairAction = "unresolved"
	PreparedShortfallGap                          = "prepared_portion_shortfall"
)

type PreparedRepairChoice struct {
	Meal            MealSlotKey
	Action          PreparedRepairAction
	Replacement     RecipeVersion
	ReplacementName string
}

// PreviewPreparedRepair applies one reviewed choice to a dependent occurrence.
// The caller owns freshness checks, recipe eligibility and other intake evidence.
func PreviewPreparedRepair(draft Draft, coverage PreparedCoverage, choice PreparedRepairChoice) (Draft, error) {
	slot := choice.Meal
	if slot == coverage.Source {
		return Draft{}, fmt.Errorf("a prepared repair must select a dependent meal")
	}
	reservationIndex := slices.IndexFunc(coverage.Reservations, func(reservation PreparedReservation) bool {
		return reservation.Meal == slot
	})
	if reservationIndex < 0 {
		return Draft{}, fmt.Errorf("the meal is outside this prepared reservation")
	}
	reservation := coverage.Reservations[reservationIndex]
	if !decimalGreater(reservation.Shortfall, decimalx.KnownInt(0)) {
		return Draft{}, fmt.Errorf("the meal has no measured prepared shortfall")
	}
	if reservation.Locked || reservation.Recorded {
		return Draft{}, fmt.Errorf("locked or recorded meals cannot be repaired")
	}

	sourceIndex := slices.IndexFunc(draft.Occurrences, func(meal Occurrence) bool { return meal.Key() == coverage.Source })
	mealIndex := slices.IndexFunc(draft.Occurrences, func(meal Occurrence) bool { return meal.Key() == slot })
	if sourceIndex < 0 || mealIndex < 0 {
		return Draft{}, fmt.Errorf("the source or dependent meal is no longer planned")
	}
	source, meal := draft.Occurrences[sourceIndex], draft.Occurrences[mealIndex]
	requested, err := positivePortions(meal.PrepQuantity())
	if err != nil || meal.Locked || !validPreparedSource(source) || source.RecipeVersion() != coverage.Recipe ||
		meal.RecipeVersion() != coverage.Recipe || meal.LeftoverSource() != coverage.Source ||
		!withinLeftoverWindow(source.Date, meal.Date) || requested.String() != reservation.Requested.String() {
		return Draft{}, fmt.Errorf("the planned meal changed after prepared portions were reviewed")
	}

	out := draft
	out.Occurrences = slices.Clone(draft.Occurrences)
	out.Unresolved = slices.Clone(draft.Unresolved)
	for i := range out.Unresolved {
		out.Unresolved[i].CandidateIDs = slices.Clone(out.Unresolved[i].CandidateIDs)
	}
	switch choice.Action {
	case PreparedRepairReduce:
		updated, gap, err := reducePreparedMeal(meal, reservation)
		if err != nil {
			return Draft{}, err
		}
		out.Occurrences[mealIndex] = updated
		if err := addPreparedGap(&out, gap); err != nil {
			return Draft{}, err
		}
	case PreparedRepairReplace:
		if choice.Replacement.ID == "" || choice.Replacement.Revision <= 0 || strings.TrimSpace(choice.ReplacementName) == "" {
			return Draft{}, fmt.Errorf("replacement requires a pinned recipe")
		}
		replacement := &out.Occurrences[mealIndex]
		replaceMeal(replacement, choice.Replacement.ID, choice.ReplacementName, choice.Replacement.Revision)
		replacement.LeftoverSourceDate, replacement.LeftoverSourceSlot = "", ""
	case PreparedRepairUnresolved:
		out.Occurrences = slices.Delete(out.Occurrences, mealIndex, mealIndex+1)
		if err := addPreparedGap(&out, preparedGap(meal, meal.Quantity, meal.HouseholdQuantity)); err != nil {
			return Draft{}, err
		}
	default:
		return Draft{}, fmt.Errorf("unsupported prepared repair action %q", choice.Action)
	}
	return out, nil
}

func reducePreparedMeal(meal Occurrence, reservation PreparedReservation) (Occurrence, Unresolved, error) {
	if !decimalGreater(reservation.Reserved, decimalx.KnownInt(0)) || !decimalGreater(reservation.Requested, reservation.Reserved) {
		return Occurrence{}, Unresolved{}, fmt.Errorf("reducing requires a positive measured amount available for this meal")
	}
	personal, err := positivePortions(meal.Quantity)
	if err != nil {
		return Occurrence{}, Unresolved{}, err
	}
	original := meal
	var residualHousehold string
	if meal.HouseholdQuantity != "" {
		meal.HouseholdQuantity = reservation.Reserved.String()
		residualHousehold = reservation.Shortfall.String()
	}
	kept := personal
	if decimalGreater(personal, reservation.Reserved) {
		kept = reservation.Reserved
	}
	residualPersonal, _ := decimalx.Sub(personal, kept)
	meal.Quantity = kept.String()
	return meal, preparedGap(original, residualPersonal.String(), residualHousehold), nil
}

func preparedGap(meal Occurrence, quantity, household string) Unresolved {
	return Unresolved{
		Date: meal.Date, SlotName: meal.Key().Slot, Code: PreparedShortfallGap,
		Message: "Some planned portions still need a meal.", Quantity: quantity, HouseholdQuantity: household,
	}
}

func addPreparedGap(draft *Draft, gap Unresolved) error {
	index := slices.IndexFunc(draft.Unresolved, func(existing Unresolved) bool {
		return planGapKey(existing) == planGapKey(gap) && existing.Code == gap.Code
	})
	if index < 0 {
		draft.Unresolved = append(draft.Unresolved, gap)
		return nil
	}
	existing := &draft.Unresolved[index]
	// Use personal portions as the legacy household basis when no separate
	// household count was saved.
	if existing.HouseholdQuantity != "" || gap.HouseholdQuantity != "" {
		household, err := sumPreparedGapQuantity(gapPrepQuantity(*existing), gapPrepQuantity(gap))
		if err != nil {
			return err
		}
		existing.HouseholdQuantity = household
	}
	personal, err := sumPreparedGapQuantity(existing.Quantity, gap.Quantity)
	if err != nil {
		return err
	}
	existing.Quantity = personal
	return nil
}

func gapPrepQuantity(gap Unresolved) string {
	if gap.HouseholdQuantity != "" {
		return gap.HouseholdQuantity
	}
	return gap.Quantity
}

func sumPreparedGapQuantity(a, b string) (string, error) {
	left, leftErr := decimalx.Parse(a)
	right, rightErr := decimalx.Parse(b)
	zero := decimalx.KnownInt(0)
	if leftErr != nil || rightErr != nil || left.IsUnknown() || right.IsUnknown() ||
		decimalGreater(zero, left) || decimalGreater(zero, right) {
		return "", fmt.Errorf("existing unresolved quantities need review")
	}
	total, _ := decimalx.Add(left, right)
	return total.String(), nil
}
