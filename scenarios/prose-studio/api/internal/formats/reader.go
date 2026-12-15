package formats

import "strings"

// ReaderText projects Studio draft source onto visible text for recipient
// review. Imported reader bytes and plain text must not be parsed a second time.
func ReaderText(source string) string {
	lines := strings.Split(strings.ReplaceAll(source, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if line == pageBreak {
			lines[i] = ""
			continue
		}
		if cells := tableCells(line); cells != nil {
			for j, cell := range cells {
				cells[j] = visibleInline(cell)
			}
			lines[i] = strings.Join(cells, "\t")
		} else {
			lines[i] = visibleInline(strings.TrimPrefix(line, "# "))
		}
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func visibleInline(line string) string {
	return inline.ReplaceAllStringFunc(line, func(token string) string {
		if token[0] == '[' {
			return token[1:strings.Index(token, "](")]
		}
		return strings.Trim(token, "*")
	})
}
