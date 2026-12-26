package portability

import (
	"fmt"
	"strings"

	"nutrition-planner/internal/recipe"
)

type GroceryChecklistLine struct {
	Label, Aisle, Need, Stock, AvailableStock, Remaining string
	Picked, HaveThis                                     bool
}

type InvalidGroceryPageSize struct{ Value string }

func (e InvalidGroceryPageSize) Error() string {
	return fmt.Sprintf("unsupported PDF page size %q; use A4 or LETTER", e.Value)
}

// GroceryChecklistPDF prints the ordered, live grocery projection, preserving
// unknown quantities and the distinction between pickup and pantry assertions.
func GroceryChecklistPDF(lines []GroceryChecklistLine, scope, pageSize string) ([]byte, error) {
	format := strings.ToUpper(strings.TrimSpace(pageSize))
	if format != "" && format != "A4" && format != "LETTER" {
		return nil, InvalidGroceryPageSize{Value: pageSize}
	}
	pdf, err := newPDF(format)
	if err != nil {
		return nil, err
	}
	pdf.SetTitle("Nooch grocery checklist", true)

	header := func() {
		pdf.SetFont("DejaVu", "B", 18)
		pdf.SetTextColor(32, 61, 48)
		pdf.CellFormat(0, 10, "Grocery checklist", "", 1, "L", false, 0, "")
		pdf.SetFont("DejaVu", "", 9)
		pdf.SetTextColor(65, 72, 67)
		pdf.MultiCell(0, 5, scope, "", "L", false)
		x, y := pdf.GetXY()
		width, _ := pdf.GetPageSize()
		pdf.SetDrawColor(169, 180, 173)
		pdf.Line(x, y+2, width-x, y+2)
		pdf.Ln(6)
		pdf.SetTextColor(0, 0, 0)
	}
	pdf.SetHeaderFunc(header)
	header()

	if len(lines) == 0 {
		pdf.MultiCell(0, 5, "No grocery items in this scope.", "", "L", false)
	}
	var previousAisle string
	for _, line := range lines {
		keepRecipeRows(pdf, 21)
		aisle := recipe.ComponentName(strings.TrimSpace(line.Aisle))
		if aisle == "" {
			aisle = "Unassigned aisle"
		}
		if aisle != previousAisle {
			pdf.SetFont("DejaVu", "B", 10)
			pdf.SetFillColor(235, 240, 236)
			pdf.CellFormat(0, 6.5, aisle, "", 1, "L", true, 0, "")
			pdf.Ln(2)
			previousAisle = aisle
		}
		printGroceryLine(pdf, line)
	}
	return finishPDF(pdf)
}

func printGroceryLine(pdf *printPDF, line GroceryChecklistLine) {
	x, y := pdf.GetXY()
	pdf.SetDrawColor(92, 104, 96)
	pdf.Rect(x+1, y+1.3, 3.5, 3.5, "D")
	if line.Picked {
		pdf.Line(x+1.7, y+3.2, x+2.5, y+4)
		pdf.Line(x+2.5, y+4, x+3.9, y+2)
	}
	pdf.SetX(x + 7)
	pdf.SetFont("DejaVu", "B", 10)
	pdf.MultiCell(0, 5.5, unknownIfEmpty(line.Label), "", "L", false)
	pdf.SetX(x + 7)
	pdf.SetFont("DejaVu", "", 9)
	pdf.SetTextColor(62, 69, 64)
	evidence := fmt.Sprintf("Need %s  ·  On hand %s", unknownIfEmpty(line.Need), unknownIfEmpty(line.Stock))
	if line.AvailableStock != "" && line.AvailableStock != line.Stock {
		evidence += "  ·  Available for these meals " + line.AvailableStock
	}
	evidence += "  ·  Remaining " + unknownIfEmpty(line.Remaining)
	if line.HaveThis {
		evidence += "  ·  Marked on hand"
	}
	pdf.MultiCell(0, 4.8, evidence, "", "L", false)
	pdf.SetTextColor(0, 0, 0)
	pdf.Ln(2)
}
