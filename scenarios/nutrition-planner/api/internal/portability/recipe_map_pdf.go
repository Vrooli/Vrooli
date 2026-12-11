package portability

import (
	"fmt"
	"math"
	"strings"

	"nutrition-planner/internal/recipe"
)

const (
	mapLineHeight   = 4.4
	mapRowPadding   = 1.5
	mapHeaderHeight = 6
)

// The print map uses the same allocations and producer identities as Reading.
// Stage bands are dependency groups, never a time axis.
func printMethodMap(pdf *printPDF, method string, actions []recipe.MethodAction) {
	left, _, right, bottom := pdf.GetMargins()
	width, height := pdf.GetPageSize()
	width -= left + right
	table := methodMapPDF{
		pdf: pdf, method: method, left: left, bottom: height - bottom, width: width,
		columns: [3]float64{width * .30, width * .45, width * .25},
	}
	cellMargin := pdf.GetCellMargin()
	pdf.SetCellMargin(2)
	defer pdf.SetCellMargin(cellMargin)

	// Projection retains the saved step index even if two start steps are
	// listed on either side of a dependent step in conventional Reading.
	stages := make([][]recipe.MethodAction, 0)
	for _, action := range actions {
		for len(stages) <= action.Stage {
			stages = append(stages, nil)
		}
		stages[action.Stage] = append(stages[action.Stage], action)
	}
	first := table.actionLines(stages[0][0])
	pdf.SetFont("DejaVu", "B", 12)
	titleHeight := 7 * float64(len(pdf.wrapText("Preparation map - "+method, width)))
	keepRecipeRows(pdf, titleHeight+2*mapHeaderHeight+mapRowHeight(min(6, first.lineCount())))
	table.header(false)
	for stage, group := range stages {
		for index, action := range group {
			cells := table.actionLines(action)
			minimum := min(6, cells.lineCount())
			room := table.availableLines()
			if index == 0 {
				if room < minimum+2 {
					table.nextPage(stage, false)
				} else {
					table.stage(stage, false)
				}
			} else if room < minimum {
				table.nextPage(stage, true)
			}
			table.action(stage, action.Number, index%2 == 1, cells)
		}
	}
	pdf.Ln(3)
}

type methodMapPDF struct {
	pdf                 *printPDF
	method              string
	left, bottom, width float64
	columns             [3]float64
}

type methodMapRow struct {
	columns    [3][]printLine
	inputEnds  []int
	titleLines int
}

func (table methodMapPDF) header(continued bool) {
	title := "Preparation map - " + table.method
	if continued {
		title += " (continued)"
	}
	recipeSectionTitle(table.pdf, title)
	table.pdf.SetFont("DejaVu", "B", 9)
	table.pdf.SetTextColor(39, 64, 89)
	table.pdf.SetFillColor(227, 235, 242)
	for i, label := range []string{"Step & dependencies", "Ingredient allocations / inputs", "Named outputs"} {
		table.pdf.CellFormat(table.columns[i], mapHeaderHeight, label, "", 0, "L", true, 0, "")
	}
	table.pdf.Ln(mapHeaderHeight)
	table.pdf.SetTextColor(0, 0, 0)
}

func (table methodMapPDF) stage(stage int, continued bool) {
	label := fmt.Sprintf("Stage %d", stage+1)
	if continued {
		label += " (continued)"
	}
	table.pdf.SetFont("DejaVu", "B", 9)
	table.pdf.SetFillColor(232, 237, 232)
	table.pdf.CellFormat(0, mapHeaderHeight, label, "", 1, "L", true, 0, "")
}

func (table methodMapPDF) availableLines() int {
	return int(math.Floor((table.bottom - table.pdf.GetY() - 2*mapRowPadding) / mapLineHeight))
}

func (table methodMapPDF) nextPage(stage int, continued bool) {
	table.pdf.AddPage()
	table.header(true)
	table.stage(stage, continued)
}

func (table methodMapPDF) actionLines(action recipe.MethodAction) methodMapRow {
	title := fmt.Sprintf("%d. %s", action.Number, action.Title)
	dependency := "Start anytime"
	if len(action.Prerequisites) > 0 {
		dependency = "After " + strings.Join(stepNumbers(action.Prerequisites), " + ")
	}
	if len(action.UnresolvedDependencies) > 0 {
		unresolved := "Unresolved dependency: " + strings.Join(action.UnresolvedDependencies, ", ")
		if len(action.Prerequisites) > 0 {
			unresolved = dependency + "\n" + unresolved
		}
		dependency = unresolved
	}
	var inputs, outputs []string
	for _, input := range action.Inputs {
		value := recipe.UnitAmount(input.Amount, input.Unit)
		switch {
		case input.Producer > 0:
			value = fmt.Sprintf("from step %d", input.Producer)
		case input.Unresolved:
			value = "source unknown"
		case input.Split && input.Amount == "":
			value = "allocation unknown"
		}
		inputs = append(inputs, input.Name+" ("+value+")")
	}
	for _, output := range action.Step.Outputs {
		outputs = append(outputs, recipe.ComponentName(output))
	}
	table.pdf.SetFont("DejaVu", "B", 9)
	step := table.pdf.wrapText(title, table.columns[0])
	titleLines := len(step)
	table.pdf.SetFont("DejaVu", "", 9)
	step = append(step, table.pdf.wrapText(dependency, table.columns[0])...)
	inputLines, inputEnds := table.wrapCells(inputs, 1)
	outputLines, _ := table.wrapCells(outputs, 2)
	return methodMapRow{columns: [3][]printLine{step, inputLines, outputLines}, inputEnds: inputEnds, titleLines: titleLines}
}

func stepNumbers(numbers []int) []string {
	values := make([]string, len(numbers))
	for i, number := range numbers {
		values[i] = fmt.Sprint(number)
	}
	return values
}

func (table methodMapPDF) wrapCells(lines []string, column int) (wrapped []printLine, lineEnds []int) {
	if len(lines) == 0 {
		return []printLine{{text: "-"}}, nil
	}
	for _, line := range lines {
		wrapped = append(wrapped, table.pdf.wrapText(line, table.columns[column])...)
		lineEnds = append(lineEnds, len(wrapped))
	}
	return wrapped, lineEnds
}

func (table methodMapPDF) action(stage, step int, shaded bool, row methodMapRow) {
	total := row.lineCount()
	for offset := 0; offset < total; {
		pdf := table.pdf
		capacity := table.availableLines()
		firstLine := 0
		if offset > 0 {
			pdf.SetFont("DejaVu", "B", 9)
			pdf.CellFormat(table.columns[0], mapLineHeight, fmt.Sprintf("Step %d (continued)", step), "", 1, "L", false, 0, "")
			firstLine = 1
		}
		lines := min(total-offset, capacity-firstLine)
		if lines <= 0 {
			pdf.SetErrorf("preparation map heading leaves no room for a row")
			return
		}
		lines = row.keepInputTogether(offset, lines)
		height := mapRowHeight(lines)
		top := pdf.GetY()
		if shaded {
			pdf.SetFillColor(245, 246, 242)
			pdf.Rect(table.left, top, table.width, height, "F")
		}
		x := table.left
		for i, column := range row.columns {
			for j := offset; j < min(offset+lines, len(column)); j++ {
				pdf.SetXY(x, top+mapRowPadding+float64(j-offset)*mapLineHeight)
				style := ""
				if i == 0 && j < row.titleLines {
					style = "B"
				}
				pdf.SetFont("DejaVu", style, 9)
				pdf.printCell(table.columns[i], mapLineHeight, column[j])
			}
			x += table.columns[i]
		}
		pdf.SetDrawColor(218, 223, 220)
		pdf.Line(table.left, top+height, table.left+table.width, top+height)
		pdf.SetY(top + height)
		offset += lines
		if offset < total {
			table.nextPage(stage, true)
		}
	}
}

func (row methodMapRow) lineCount() int {
	return max(len(row.columns[0]), len(row.columns[1]), len(row.columns[2]))
}

func (row methodMapRow) keepInputTogether(offset, lines int) int {
	limit := offset + lines
	if limit >= len(row.columns[1]) {
		return lines
	}
	end := offset
	for _, inputEnd := range row.inputEnds {
		if inputEnd > limit {
			break
		}
		end = max(end, inputEnd)
	}
	if end == offset {
		return lines
	}
	return end - offset
}

func mapRowHeight(lines int) float64 {
	return float64(lines)*mapLineHeight + 2*mapRowPadding
}
