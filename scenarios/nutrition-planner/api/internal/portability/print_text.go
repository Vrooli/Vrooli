package portability

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
	"unicode"

	"github.com/jung-kurt/gofpdf"
)

const (
	printLatin = "DejaVu"
	printJP    = "NoochPrintJP"
)

//go:embed fonts/NoochPrintJP-Regular.ttf.gz
var printJPRegular []byte

//go:embed fonts/NoochPrintJP-Bold.ttf.gz
var printJPBold []byte

var japaneseRegular = sync.OnceValues(func() ([]byte, error) { return expandPrintFont(printJPRegular) })
var japaneseBold = sync.OnceValues(func() ([]byte, error) { return expandPrintFont(printJPBold) })

func expandPrintFont(compressed []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(compressed))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

// printPDF keeps font choice and wrapping together. A mixed Japanese line
// uses one face for measurement and drawing, including at continuation cuts.
type printPDF struct {
	*gofpdf.Fpdf
	family, style string
	japaneseFaces map[string]bool
}

func (pdf *printPDF) SetFont(family, style string, size float64) {
	pdf.Fpdf.SetFont(family, style, size)
	pdf.family, pdf.style = family, style
}

func (pdf *printPDF) preserveFace(draw func()) func() {
	return func() {
		family, style := pdf.family, pdf.style
		draw()
		// gofpdf restores its own font after the header or footer returns.
		pdf.family, pdf.style = family, style
	}
}

func (pdf *printPDF) SetHeaderFunc(draw func()) {
	pdf.Fpdf.SetHeaderFunc(pdf.preserveFace(draw))
}

func (pdf *printPDF) SetFooterFunc(draw func()) {
	pdf.Fpdf.SetFooterFunc(pdf.preserveFace(draw))
}

func printJapaneseRune(r rune) bool {
	return unicode.IsOneOf([]*unicode.RangeTable{unicode.Han, unicode.Hiragana, unicode.Katakana}, r) ||
		r >= 0x3000 && r <= 0x303F || r >= 0xFF01 && r <= 0xFF9F
}

func withJapanese(pdf *printPDF, f func()) {
	style, family := pdf.style, pdf.family
	size, _ := pdf.GetFontSize()
	if !pdf.japaneseFaces[style] {
		load := japaneseRegular
		if style == "B" {
			load = japaneseBold
		}
		font, err := load()
		if err != nil {
			pdf.SetError(err)
			return
		}
		pdf.AddUTF8FontFromBytes(printJP, style, font)
		pdf.japaneseFaces[style] = true
	}
	pdf.SetFont(printJP, style, size)
	defer pdf.SetFont(family, style, size)
	f()
}

type printLine struct {
	text     string
	japanese bool
}

func (pdf *printPDF) wrapText(text string, width float64) []printLine {
	japanese := strings.ContainsFunc(text, printJapaneseRune)
	var lines []string
	if japanese {
		withJapanese(pdf, func() { lines = pdf.wrapJapanese(text, width) })
	} else {
		lines = pdf.Fpdf.SplitText(text, width)
	}
	result := make([]printLine, 0, len(lines))
	for _, line := range lines {
		result = append(result, printLine{line, japanese})
	}
	return result
}

func (pdf *printPDF) printCell(width, height float64, line printLine) {
	draw := func() { pdf.CellFormat(width, height, line.text, "", 0, "L", false, 0, "") }
	if line.japanese {
		withJapanese(pdf, draw)
	} else {
		draw()
	}
}

func (pdf *printPDF) MultiCell(width, height float64, text, border, align string, fill bool) {
	if !strings.ContainsFunc(text, printJapaneseRune) {
		pdf.Fpdf.MultiCell(width, height, text, border, align, fill)
		return
	}
	// gofpdf's native splitter can omit the character at a Han break. Draw
	// the measured lines directly for Japanese text and keep native layout
	// for all existing Latin-only exports.
	left, _, right, _ := pdf.GetMargins()
	if width == 0 {
		pageWidth, _ := pdf.GetPageSize()
		width = pageWidth - right - pdf.GetX()
	}
	withJapanese(pdf, func() {
		lines := pdf.wrapJapanese(text, width)
		if border == "1" {
			border = "LTRB"
		}
		for index, line := range lines {
			lineBorder := border
			if index > 0 {
				lineBorder = strings.ReplaceAll(lineBorder, "T", "")
			}
			if index < len(lines)-1 {
				lineBorder = strings.ReplaceAll(lineBorder, "B", "")
			}
			pdf.CellFormat(width, height, line, lineBorder, 2, align, fill, 0, "")
		}
	})
	pdf.SetX(left)
}

func (pdf *printPDF) wrapJapanese(text string, width float64) []string {
	available := width - 2*pdf.GetCellMargin()
	text = strings.TrimRight(strings.ReplaceAll(text, "\r", ""), "\n")
	widths := map[rune]float64{}
	var lines []string
	for _, paragraph := range strings.Split(text, "\n") {
		runes := []rune(paragraph)
		if len(runes) == 0 {
			lines = append(lines, "")
			continue
		}
		for start := 0; start < len(runes); {
			end, boundary := start, start
			var measured float64
			for end < len(runes) {
				r := runes[end]
				if end > start && japaneseBreak(runes[end-1], r) {
					boundary = end
				}
				advance, ok := widths[r]
				if !ok {
					advance = pdf.GetStringWidth(string(r))
					widths[r] = advance
				}
				if end > start && measured+advance > available {
					if boundary > start {
						end = boundary
					}
					break
				}
				measured += advance
				end++
			}
			lines = append(lines, strings.TrimRightFunc(string(runes[start:end]), unicode.IsSpace))
			start = end
			for start < len(runes) && unicode.IsSpace(runes[start]) {
				start++
			}
		}
	}
	return lines
}

func japaneseBreak(before, after rune) bool {
	// Keep closing punctuation and combining marks with the preceding
	// character, and keep an opening bracket with the following one.
	if unicode.Is(unicode.M, after) ||
		strings.ContainsRune("、。，．！？：；）］｝】」』〉》・ー", after) ||
		strings.ContainsRune("（［｛【「『〈《", before) {
		return false
	}
	return unicode.IsSpace(before) || unicode.IsSpace(after) || printJapaneseRune(before) || printJapaneseRune(after)
}
