package portability

import (
	"bytes"
	_ "embed"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jung-kurt/gofpdf"
	"nutrition-planner/internal/decimalx"
	"nutrition-planner/internal/nutrition"
	"nutrition-planner/internal/planning"
	"nutrition-planner/internal/recipe"
	"nutrition-planner/internal/shopping"
)

//go:embed fonts/DejaVuSans.ttf
var printRegular []byte

//go:embed fonts/DejaVuSans-Bold.ttf
var printBold []byte

// RecipePDF renders a print-friendly A4 recipe document.
func RecipePDF(item recipe.Recipe) ([]byte, error) {
	return RecipePDFWithPageSize(item, "A4")
}

// RecipePDFWithPageSize renders a recipe using A4 or US Letter paper.
func RecipePDFWithPageSize(item recipe.Recipe, pageSize string) ([]byte, error) {
	return RecipePDFWithOptions(item, RecipePDFOptions{PageSize: pageSize})
}

type RecipePDFOptions struct {
	PageSize, MethodID, DisplayYield string
	Nutrition                        *nutrition.CoverageSlice
	Cost                             string
}

type InvalidRecipePDFOptions struct{ Reason string }

func (e InvalidRecipePDFOptions) Error() string { return e.Reason }

var displayYieldPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,11})(\.[0-9]{1,6})?$`)

func validDisplayYield(value string) bool {
	return displayYieldPattern.MatchString(value) && strings.Trim(value, "0.") != ""
}

func RecipePDFWithOptions(item recipe.Recipe, options RecipePDFOptions) ([]byte, error) {
	methods := item.Methods
	if options.MethodID != "" {
		methods = nil
		for _, method := range item.Methods {
			if method.ID == options.MethodID {
				methods = []recipe.Method{method}
				break
			}
		}
		if len(methods) == 0 {
			return nil, InvalidRecipePDFOptions{"selected method does not belong to this recipe revision"}
		}
	}
	targetYield := strings.TrimSpace(options.DisplayYield)
	if targetYield == "" {
		targetYield = item.CanonicalYield
	} else if !validDisplayYield(targetYield) || !validDisplayYield(strings.TrimSpace(item.CanonicalYield)) {
		return nil, InvalidRecipePDFOptions{"display yield and stored yield must be positive decimal quantities"}
	}

	pdf, err := newPDF(options.PageSize)
	if err != nil {
		return nil, err
	}
	pdf.SetTitle(item.Name, true)
	pdf.SetHeaderFunc(func() {
		pdf.SetFont("DejaVu", "B", 9)
		pdf.SetTextColor(39, 64, 89)
		pdf.MultiCell(0, 4, fmt.Sprintf("%s  ·  Revision %d", item.Name, item.Revision), "", "L", false)
		pdf.SetTextColor(0, 0, 0)
		pdf.Ln(3)
	})
	pdf.SetFont("DejaVu", "B", 20)
	pdf.MultiCell(0, 9, item.Name, "", "L", false)
	pdf.SetFont("DejaVu", "", 10)
	pdf.SetTextColor(70, 75, 78)
	pdf.MultiCell(0, 5, fmt.Sprintf("Revision %d  ·  Generated %s", item.Revision, time.Now().UTC().Format("2006-01-02")), "", "L", false)
	pdf.SetTextColor(0, 0, 0)
	if targetYield != "" || item.ServingUnit != "" {
		pdf.MultiCell(0, 5, "Yield  ·  "+recipe.UnitAmount(targetYield, item.ServingUnit), "", "L", false)
	}
	if targetYield != item.CanonicalYield && item.CanonicalYield != "" {
		pdf.MultiCell(0, 5, "Base recipe  ·  "+recipe.UnitAmount(item.CanonicalYield, item.ServingUnit), "", "L", false)
	}
	pdf.Ln(4)

	recipeSectionTitle(pdf, "Ingredients")
	if len(item.Ingredients) == 0 {
		pdf.MultiCell(0, 5, "No ingredients added yet.", "", "L", false)
	}
	for index, ingredient := range item.Ingredients {
		amount := recipe.DisplayAmount(ingredient.Amount, item.CanonicalYield, targetYield)
		label := recipe.UnitAmount(amount, ingredient.Unit) + "  ·  " + unknownIfEmpty(ingredient.Name)
		if ingredient.Preparation != "" {
			label += " (" + ingredient.Preparation + ")"
		}
		if ingredient.Discrete && strings.Contains(amount, ".") {
			label += "  ·  Adjust servings to use whole units."
		}
		pdf.SetFillColor(245, 246, 242)
		pdf.MultiCell(0, 5, label, "", "L", index%2 == 1)
	}
	pdf.Ln(4)

	for _, method := range methods {
		actions := recipe.ProjectMethod(item, method, targetYield)
		name := strings.TrimSpace(method.Name)
		if name == "" {
			name = method.ID
		}
		if len(actions) > 0 {
			printMethodMap(pdf, name, actions)
		}
		recipeSectionTitle(pdf, "Method - "+name)
		printMethodRequirements(pdf, method, targetYield, item.ServingUnit)
		if len(actions) == 0 {
			instruction := "No steps recorded."
			if method.PreparationMode == "ready_to_eat" {
				instruction = "Ready to eat. No preparation required."
			}
			pdf.MultiCell(0, 5, instruction, "", "L", false)
		}
		for _, action := range actions {
			title := fmt.Sprintf("%d. %s", action.Number, action.Title)
			pdf.SetFont("DejaVu", "B", 10)
			keepRecipeRows(pdf, pdfWrappedHeight(pdf, title, 5)+7)
			pdf.MultiCell(0, 5, title, "", "L", false)
			pdf.SetFont("DejaVu", "", 10)
			if instruction := strings.TrimSpace(action.Step.Instruction); instruction != action.Title {
				pdf.MultiCell(0, 5, unknownIfEmpty(instruction), "", "L", false)
			}
			if timing := methodTiming(action.Step); timing != "" {
				pdf.MultiCell(0, 5, timing, "", "L", false)
			}
			if len(action.Step.Equipment) > 0 {
				pdf.MultiCell(0, 5, "Equipment: "+strings.Join(action.Step.Equipment, ", "), "", "L", false)
			}
			if len(action.Step.Settings) > 0 {
				pdf.MultiCell(0, 5, "Settings: "+strings.Join(action.Step.Settings, ", "), "", "L", false)
			}
			pdf.Ln(2)
		}
	}

	recipeSectionTitle(pdf, "Nutrition for the selected yield")
	printRecipeNutrition(pdf, options.Nutrition)
	if options.Cost == "" || options.Cost == "unknown" {
		pdf.MultiCell(0, 5, "Ingredient cost for the selected yield: unknown.", "", "L", false)
	} else {
		pdf.MultiCell(0, 5, "Estimated ingredient cost for the selected yield: "+options.Cost+".", "", "L", false)
	}
	if len(item.AllergenEvidence) > 0 {
		var allergens []string
		for allergen, evidence := range item.AllergenEvidence {
			allergens = append(allergens, recipe.ComponentName(allergen)+" · "+recipe.ComponentName(evidence))
		}
		sort.Strings(allergens)
		recipeSectionTitle(pdf, "Recorded allergens")
		pdf.MultiCell(0, 5, strings.Join(allergens, "\n"), "", "L", false)
	}
	if item.Notes != "" || item.SourceURL != "" || item.OriginalText != "" || item.SourceType != "" {
		recipeSectionTitle(pdf, "Notes & source")
		if item.Notes != "" {
			pdf.MultiCell(0, 5, item.Notes, "", "L", false)
		}
		if item.SourceType != "" {
			pdf.MultiCell(0, 5, "Source: "+recipe.ComponentName(item.SourceType), "", "L", false)
		}
		if item.SourceURL != "" {
			pdf.MultiCell(0, 5, item.SourceURL, "", "L", false)
		}
		if item.OriginalText != "" {
			if strings.TrimSpace(item.OriginalText) == strings.TrimSpace(item.Notes) {
				pdf.MultiCell(0, 5, "Original source text appears in the notes above.", "", "L", false)
			} else {
				recipeSectionTitle(pdf, "Original source text")
				pdf.MultiCell(0, 5, item.OriginalText, "", "L", false)
			}
		}
	}
	return finishPDF(pdf)
}

func printMethodRequirements(pdf *gofpdf.Fpdf, method recipe.Method, targetYield, unit string) {
	var requirements []string
	for _, values := range [][]string{method.RequiredAppliances, method.RequiredCookware, method.RequiredTools, method.RequiredDeviceFunctions} {
		for _, value := range values {
			requirements = append(requirements, recipe.ComponentName(value))
		}
	}
	if len(requirements) > 0 {
		pdf.MultiCell(0, 5, "Method requirements: "+strings.Join(requirements, ", "), "", "L", false)
	}
	if method.MaxBatchServings == "" {
		return
	}
	limit := recipe.UnitAmount(method.MaxBatchServings, unit)
	pdf.MultiCell(0, 5, "Documented capacity per run: "+limit+".", "", "L", false)
	if amount, err := decimalx.Parse(targetYield); err == nil && !amount.IsUnknown() && !method.FitsOneRun(amount, "") {
		pdf.MultiCell(0, 5, "The displayed yield exceeds that capacity. Review the batch size before cooking.", "", "L", false)
	}
}

func printRecipeNutrition(pdf *gofpdf.Fpdf, evidence *nutrition.CoverageSlice) {
	if evidence == nil || len(evidence.Nutrients) == 0 {
		pdf.MultiCell(0, 5, "Nutrition evidence unavailable.", "", "L", false)
		return
	}
	for _, nutrient := range evidence.Nutrients {
		label := recipe.ComponentName(nutrient.NutrientID)
		if nutrient.NutrientID == "energy_kcal" {
			label = "energy"
		}
		value := nutrient.Known
		if value == "" || value == "unknown" {
			value = "Unknown"
		} else {
			value = recipe.UnitAmount(value, nutrient.Unit)
			if !nutrient.Complete {
				value += " (known subtotal)"
			}
		}
		pdf.MultiCell(0, 5, label+"  ·  "+value, "", "L", false)
	}
	if len(evidence.Unresolved) > 0 {
		pdf.MultiCell(0, 5, "Evidence gaps: "+strings.Join(evidence.Unresolved, "; "), "", "L", false)
	}
}

func keepRecipeRows(pdf *gofpdf.Fpdf, height float64) {
	_, pageHeight := pdf.GetPageSize()
	if pdf.GetY()+height > pageHeight-16 {
		pdf.AddPage()
	}
}

func recipeSectionTitle(pdf *gofpdf.Fpdf, title string) {
	pdf.SetFont("DejaVu", "B", 12)
	keepRecipeRows(pdf, pdfWrappedHeight(pdf, title, 7)+13)
	pdf.SetTextColor(39, 64, 89)
	pdf.MultiCell(0, 7, title, "", "L", false)
	pdf.SetFont("DejaVu", "", 10)
	pdf.SetTextColor(0, 0, 0)
}

func pdfWrappedHeight(pdf *gofpdf.Fpdf, text string, lineHeight float64) float64 {
	left, _, right, _ := pdf.GetMargins()
	width, _ := pdf.GetPageSize()
	return float64(len(pdf.SplitText(text, width-left-right))) * lineHeight
}

func methodTiming(step recipe.MethodStep) string {
	var values []string
	if step.ActiveMinutes != nil && *step.ActiveMinutes > 0 {
		values = append(values, fmt.Sprintf("%d min active", *step.ActiveMinutes))
	}
	if step.PassiveMinutes != nil && *step.PassiveMinutes > 0 {
		values = append(values, fmt.Sprintf("%d min waiting", *step.PassiveMinutes))
	}
	return strings.Join(values, " · ")
}

// WeeklyPDF renders the generated week and its shopping context. Open/social
// slots and unknown values are written literally, never silently omitted.
func WeeklyPDF(draft planning.Draft, lines []shopping.Line) ([]byte, error) {
	return WeeklyPDFWithPageSize(draft, lines, "A4")
}

// WeeklyPDFWithPageSize renders the generated week and shopping context using
// A4 or US Letter paper.
func WeeklyPDFWithPageSize(draft planning.Draft, lines []shopping.Line, pageSize string) ([]byte, error) {
	return WeeklyPDFWithScope(draft, lines, pageSize, "All saved plan dates")
}

func WeeklyPDFWithScope(draft planning.Draft, lines []shopping.Line, pageSize, scope string) ([]byte, error) {
	pdf, err := newPDF(pageSize)
	if err != nil {
		return nil, err
	}
	pdf.SetTitle("Weekly nutrition plan", false)
	header := func() {
		pdf.SetFont("DejaVu", "B", 18)
		pdf.CellFormat(0, 12, "Weekly nutrition plan", "", 1, "L", false, 0, "")
		pdf.SetFont("DejaVu", "", 10)
		pdf.CellFormat(0, 7, scope, "", 1, "L", false, 0, "")
	}
	pdf.SetHeaderFunc(header)
	header()
	pdf.CellFormat(0, 7, "Objective: "+unknownIfEmpty(draft.ObjectiveVersion), "", 1, "L", false, 0, "")
	if len(draft.Occurrences) == 0 && len(draft.Unresolved) == 0 {
		pdf.MultiCell(0, 5, "No meals saved in this scope.", "", "L", false)
	}
	for _, occurrence := range draft.Occurrences {
		label := occurrence.Date + "  " + unknownIfEmpty(occurrence.SlotName)
		if occurrence.Mode != "" {
			label += " (" + occurrence.Mode + ")"
		}
		if occurrence.RecipeName != "" {
			label += ": " + occurrence.RecipeName
		} else {
			label += ": open slot"
		}
		pdf.MultiCell(0, 5, label, "", "L", false)
		if occurrence.LeftoverSourceDate != "" {
			pdf.MultiCell(0, 5, "  Leftovers from "+occurrence.LeftoverSourceDate+" · "+occurrence.LeftoverSourceSlot, "", "L", false)
		}
		if occurrence.Reason != "" {
			pdf.SetTextColor(90, 90, 90)
			pdf.MultiCell(0, 5, "  "+occurrence.Reason, "", "L", false)
			pdf.SetTextColor(0, 0, 0)
		}
	}
	if len(draft.Unresolved) > 0 {
		section(pdf, "Unresolved", unresolvedText(draft.Unresolved))
	}
	pdf.AddPage()
	pdf.SetFont("DejaVu", "B", 15)
	pdf.CellFormat(0, 9, "Shopping", "", 1, "L", false, 0, "")
	pdf.SetFont("DejaVu", "", 10)
	if len(lines) == 0 {
		pdf.MultiCell(0, 5, "No grocery demand in this scope.", "", "L", false)
	}
	for _, line := range lines {
		pdf.MultiCell(0, 5, fmt.Sprintf("%s — need %s; stock %s; price %s", line.Label, unknownIfEmpty(line.Need), unknownIfEmpty(line.Stock), unknownIfEmpty(line.Price)), "", "L", false)
	}
	return finishPDF(pdf)
}

func newPDF(pageSize string) (*gofpdf.Fpdf, error) {
	format := strings.ToUpper(strings.TrimSpace(pageSize))
	if format == "" {
		format = "A4"
	}
	if format != "A4" && format != "LETTER" {
		return nil, fmt.Errorf("unsupported PDF page size %q; use A4 or LETTER", pageSize)
	}
	pdf := gofpdf.New("P", "mm", format, "")
	pdf.SetMargins(16, 16, 16)
	pdf.SetAutoPageBreak(true, 16)
	pdf.SetFooterFunc(func() {
		pdf.SetY(-12)
		pdf.SetFont("DejaVu", "", 8)
		pdf.SetTextColor(90, 90, 90)
		pdf.CellFormat(0, 6, fmt.Sprintf("Page %d of {nb}", pdf.PageNo()), "", 0, "C", false, 0, "")
		pdf.SetTextColor(0, 0, 0)
	})
	pdf.AliasNbPages("")
	pdf.AddUTF8FontFromBytes("DejaVu", "", printRegular)
	pdf.AddUTF8FontFromBytes("DejaVu", "B", printBold)
	pdf.AddPage()
	pdf.SetFont("DejaVu", "", 10)
	return pdf, nil
}

func finishPDF(pdf *gofpdf.Fpdf) ([]byte, error) {
	var out bytes.Buffer
	if err := pdf.Output(&out); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func section(pdf *gofpdf.Fpdf, title, text string) {
	pdf.SetFont("DejaVu", "B", 12)
	pdf.CellFormat(0, 8, title, "", 1, "L", false, 0, "")
	pdf.SetFont("DejaVu", "", 10)
	pdf.MultiCell(0, 5, text, "", "L", false)
	pdf.Ln(2)
}

func unresolvedText(items []planning.Unresolved) string {
	values := make([]string, 0, len(items))
	for _, item := range items {
		values = append(values, fmt.Sprintf("%s: %s", unknownIfEmpty(item.Date), unknownIfEmpty(item.Message)))
	}
	return strings.Join(values, "\n")
}

func unknownIfEmpty(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}
