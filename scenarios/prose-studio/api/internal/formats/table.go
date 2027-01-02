package formats

import (
	"fmt"
	"strings"
)

var cellDecode = strings.NewReplacer("&#124;", "|", "&amp;", "&")
var cellEncode = strings.NewReplacer("&", "&amp;", "|", "&#124;")

// Pipe rows form a small, editable common format across the writer and the
// visual editor. Cap column count so malformed input cannot expand arbitrarily.
func tableCells(line string) []string {
	if len(line) < 3 || line[0] != '|' || line[len(line)-1] != '|' {
		return nil
	}
	cells := strings.SplitN(line[1:len(line)-1], "|", 17)
	if len(cells) < 2 || len(cells) > 16 {
		return nil
	}
	for i, cell := range cells {
		cells[i] = cellDecode.Replace(strings.TrimSpace(cell))
	}
	return cells
}

func (d *wordDocument) writeTable(body *strings.Builder, lines []string, first []string) int {
	width := 10080 / len(first)
	body.WriteString(`<w:tbl><w:tblPr><w:tblW w:w="5000" w:type="pct"/><w:tblLayout w:type="fixed"/></w:tblPr><w:tblGrid>`)
	for range first {
		fmt.Fprintf(body, `<w:gridCol w:w="%d"/>`, width)
	}
	body.WriteString("</w:tblGrid>")
	consumed := 0
	for cells := first; len(cells) == len(first) && body.Len() <= maxUpload; {
		divider := consumed == 1 && tableDivider(cells)
		if !divider {
			body.WriteString(`<w:tr><w:trPr><w:cantSplit/></w:trPr>`)
			for _, cell := range cells {
				fmt.Fprintf(body, `<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/></w:tcPr><w:p><w:pPr><w:spacing w:after="100"/></w:pPr>%s</w:p></w:tc>`, width, d.runs(cell))
			}
			body.WriteString("</w:tr>")
		}
		consumed++
		if consumed == len(lines) {
			break
		}
		cells = tableCells(lines[consumed])
	}
	body.WriteString("</w:tbl>")
	return consumed
}

func tableDivider(cells []string) bool {
	for _, cell := range cells {
		marks := strings.Trim(cell, ":")
		if len(marks) < 3 || strings.Trim(marks, "-") != "" {
			return false
		}
	}
	return true
}
