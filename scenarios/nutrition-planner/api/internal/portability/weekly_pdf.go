package portability

import (
	"fmt"
	"slices"
	"strings"

	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

type WeeklyPrintOptions struct {
	PageSize, Scope string
	// AllMeals retains the complete saved plan for source and reservation
	// relationships. Only the scoped draft supplies menu and shopping rows.
	AllMeals []planning.Occurrence
	Prep     planning.PrepWorkload
}

func WeeklyPDF(draft planning.Draft, lines []shopping.Line) ([]byte, error) {
	return WeeklyPDFWithPageSize(draft, lines, "A4")
}

func WeeklyPDFWithPageSize(draft planning.Draft, lines []shopping.Line, pageSize string) ([]byte, error) {
	return WeeklyPDFWithScope(draft, lines, pageSize, "All saved plan dates")
}

func WeeklyPDFWithScope(draft planning.Draft, lines []shopping.Line, pageSize, scope string) ([]byte, error) {
	return WeeklyPDFWithOptions(draft, lines, WeeklyPrintOptions{PageSize: pageSize, Scope: scope})
}

func WeeklyPDFWithOptions(draft planning.Draft, lines []shopping.Line, options WeeklyPrintOptions) ([]byte, error) {
	pdf, err := newPDF(options.PageSize)
	if err != nil {
		return nil, err
	}
	all := options.AllMeals
	if all == nil {
		all = draft.Occurrences
	}
	yields, err := planning.BatchYields(all)
	if err != nil {
		return nil, err
	}
	reserved := make(map[planning.MealSlotKey][]planning.Occurrence)
	for _, meal := range all {
		if source := meal.LeftoverSource(); source != (planning.MealSlotKey{}) {
			reserved[source] = append(reserved[source], meal)
		}
	}
	prep := make(map[string]planning.PrepDay)
	for _, day := range options.Prep.Days {
		prep[day.Date] = day
	}
	scopeDates := make(map[string]bool)
	for _, meal := range draft.Occurrences {
		scopeDates[meal.Date] = true
	}
	pdf.SetTitle("Weekly nutrition plan", true)
	pdf.SetHeaderFunc(weeklyPrintHeading(pdf, "Weekly nutrition plan", options.Scope))
	weeklyPrintHeading(pdf, "Weekly nutrition plan", options.Scope)()
	pdf.MultiCell(0, 5, "Meal scope: all saved slots in the selected dates.", "", "L", false)
	pdf.Ln(3)
	if len(draft.Occurrences) == 0 && len(draft.Unresolved) == 0 {
		pdf.MultiCell(0, 5, "No meals saved in this scope.", "", "L", false)
	}
	meals := slices.Clone(draft.Occurrences)
	slices.SortStableFunc(meals, func(a, b planning.Occurrence) int { return planning.CompareMealSlots(a.Key(), b.Key()) })
	var lastDate string
	var lastPage int
	for _, meal := range meals {
		day := prep[meal.Date]
		pdf.SetFont("DejaVu", "B", 10)
		title := weeklyMealTitle(meal)
		keepRecipeRows(pdf, pdfWrappedHeight(pdf, title, 5)+16)
		if lastDate != meal.Date || lastPage != pdf.PageNo() {
			label := meal.Date
			if lastDate == meal.Date {
				label += " (continued)"
			}
			weeklyGroupBand(pdf, label)
			lastDate, lastPage = meal.Date, pdf.PageNo()
		}
		printWeeklyMeal(pdf, title, meal, day, yields[meal.Key()], reserved[meal.Key()], scopeDates)
	}
	if len(draft.Unresolved) > 0 {
		recipeSectionTitle(pdf, "Unresolved slots")
		for _, gap := range draft.Unresolved {
			line := strings.TrimSpace(gap.Date+" "+gap.SlotName) + " - " + unknownIfEmpty(gap.Message)
			if gap.Quantity != "" || gap.HouseholdQuantity != "" {
				line += " · " + weeklyServingScope(gap.Quantity, gap.HouseholdQuantity, "")
			}
			pdf.MultiCell(0, 5, line, "", "L", false)
		}
	}
	heading := weeklyPrintHeading(pdf, "Shopping checklist", options.Scope+" · Plan-derived items")
	pdf.SetHeaderFunc(heading)
	pdf.AddPage()
	printWeeklyShopping(pdf, lines)
	return finishPDF(pdf)
}

func weeklyPrintHeading(pdf *printPDF, title, scope string) func() {
	return func() {
		pdf.SetFont("DejaVu", "B", 19)
		pdf.SetTextColor(39, 64, 89)
		pdf.MultiCell(0, 9, title, "", "L", false)
		pdf.SetFont("DejaVu", "", 10)
		pdf.SetTextColor(0, 0, 0)
		pdf.MultiCell(0, 5, scope, "", "L", false)
		pdf.Ln(3)
	}
}

func weeklyGroupBand(pdf *printPDF, label string) {
	pdf.SetFont("DejaVu", "B", 10)
	pdf.SetFillColor(232, 237, 232)
	pdf.MultiCell(0, 6, label, "", "L", true)
}

func weeklyMealTitle(meal planning.Occurrence) string {
	name := meal.RecipeName
	if name == "" {
		name = "Open slot"
		if meal.Mode == "social" {
			name = "Social meal"
		}
	}
	title := meal.Key().Slot + " · " + name
	if meal.Locked {
		title += " (locked)"
	}
	return title
}

func weeklyServingScope(personal, household, unit string) string {
	if household == "" {
		return "Planned portions: " + weeklyPortions(personal, unit)
	}
	return "Personal: " + weeklyPortions(personal, unit) + " · Household: " + weeklyPortions(household, unit)
}

func weeklyPortions(value, unit string) string {
	amount, err := decimalx.Parse(value)
	sign, signErr := decimalx.Compare(amount, decimalx.KnownInt(0))
	if err != nil || signErr != nil || sign <= 0 {
		return "unknown"
	}
	if unit == "" || unit == "serving" || unit == "servings" {
		unit = "servings"
		if amount.String() == "1" {
			unit = "serving"
		}
	}
	return amount.String() + " " + unit
}

func printWeeklyMeal(pdf *printPDF, title string, meal planning.Occurrence, day planning.PrepDay, batch decimalx.Decimal, later []planning.Occurrence, scopeDates map[string]bool) {
	pdf.SetFont("DejaVu", "B", 10)
	pdf.MultiCell(0, 5, title, "", "L", false)
	pdf.SetFont("DejaVu", "", 9)
	unit := ""
	if row := slices.IndexFunc(day.Meals, func(row planning.PrepMeal) bool { return row.SlotName == meal.Key().Slot }); row >= 0 {
		unit = day.Meals[row].ServingUnit
	}
	if meal.RecipeID != "" || meal.RecipeName != "" || meal.Quantity != "" || meal.HouseholdQuantity != "" {
		pdf.MultiCell(0, 4.5, weeklyServingScope(meal.Quantity, meal.HouseholdQuantity, unit), "", "L", false)
	}
	if meal.LeftoverSourceDate != "" {
		pdf.MultiCell(0, 4.5, "Leftovers from "+meal.LeftoverSourceDate+" "+meal.LeftoverSourceSlot, "", "L", false)
	}
	if len(later) > 0 {
		pdf.MultiCell(0, 4.5, "Planned batch yield: "+weeklyPortions(batch.String(), unit), "", "L", false)
		for _, consumer := range later {
			task := fmt.Sprintf("Reserve %s for %s %s", weeklyPortions(consumer.PrepQuantity(), unit), consumer.Date, consumer.Key().Slot)
			if !scopeDates[consumer.Date] {
				task += " (linked meal outside menu dates)"
			}
			pdf.MultiCell(0, 4.5, task, "", "L", false)
		}
	}
	printWeeklyPrep(pdf, meal, day)
	if meal.Reason != "" {
		pdf.MultiCell(0, 4.5, "Plan note: "+meal.Reason, "", "L", false)
	}
	pdf.Ln(2)
}

func printWeeklyPrep(pdf *printPDF, meal planning.Occurrence, day planning.PrepDay) {
	slot := meal.Key().Slot
	row := slices.IndexFunc(day.Meals, func(row planning.PrepMeal) bool { return row.SlotName == slot })
	if row < 0 {
		return
	}
	if note := day.Meals[row].Unknown; note != "" {
		pdf.MultiCell(0, 4.5, "Prep estimate unavailable: "+note, "", "L", false)
		return
	}
	var tasks []string
	for _, task := range day.Tasks {
		if task.SlotName == slot {
			tasks = append(tasks, fmt.Sprintf("%s (%d min active, %d min waiting)", task.Label, task.ActiveMinutes, task.PassiveMinutes))
		}
	}
	if len(tasks) > 0 {
		pdf.MultiCell(0, 4.5, "Planned prep estimates: "+strings.Join(tasks, " · "), "", "L", false)
	}
}

func printWeeklyShopping(pdf *printPDF, lines []shopping.Line) {
	if len(lines) == 0 {
		pdf.MultiCell(0, 5, "No grocery demand in this scope.", "", "L", false)
		return
	}
	pdf.MultiCell(0, 5, "Checkmarks reflect saved list checks. Price and checkout estimates use available evidence.", "", "L", false)
	pdf.Ln(3)
	groups := make(map[string][]shopping.Line)
	var order []string
	for _, line := range lines {
		aisle := recipe.ComponentName(line.Aisle)
		if aisle == "" {
			aisle = "Unassigned aisle"
		}
		if len(groups[aisle]) == 0 {
			order = append(order, aisle)
		}
		groups[aisle] = append(groups[aisle], line)
	}
	for _, aisle := range order {
		page := -1
		for index, line := range groups[aisle] {
			label := unknownIfEmpty(line.Label)
			price := fmt.Sprintf("Package price: %s · Ingredient cost estimate: %s · Checkout estimate: %s",
				unknownIfEmpty(line.Price), unknownIfEmpty(line.PortionCost), unknownIfEmpty(line.CheckoutTotal))
			pdf.SetFont("DejaVu", "", 9)
			priceHeight := pdfWrappedHeight(pdf, price, 4.5)
			pdf.SetFont("DejaVu", "B", 10)
			keepRecipeRows(pdf, pdfWrappedHeight(pdf, label, 5.5)+priceHeight+22)
			if page != pdf.PageNo() {
				band := aisle
				if index > 0 {
					band += " (continued)"
				}
				weeklyGroupBand(pdf, band)
				page = pdf.PageNo()
			}
			printGroceryLine(pdf, GroceryChecklistLine{Label: label, Need: line.Need, Stock: line.Stock, AvailableStock: line.AvailableStock, Remaining: line.Missing, Picked: line.Checked})
			pdf.SetFont("DejaVu", "", 9)
			pdf.MultiCell(0, 4.5, price, "", "L", false)
			pdf.Ln(2)
		}
	}
}
