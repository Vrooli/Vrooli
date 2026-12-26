package analysis

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Ask the engine for coordinates in the same pass as the text. Setting
// the option directly also works with just the managed language data.
func ocrArgs(path string) []string {
	return []string{path, "stdout", "-l", "eng", "-c", "tessedit_create_tsv=1"}
}

// Tesseract reports each word on a level-5 row. The first four IDs group
// words by page, block, paragraph and line. Scores are percentages while
// OCRResult, including the PaddleOCR backend, uses the interval [0,1].
func tesseractResult(data []byte) (OCRResult, error) {
	const header = "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext"
	raw := strings.ReplaceAll(string(data), "\r\n", "\n")
	first, rows, _ := strings.Cut(raw, "\n")
	if first != header {
		return OCRResult{}, fmt.Errorf("analysis: missing Tesseract word data")
	}
	var full strings.Builder
	var previous [4]string
	result := OCRResult{Language: "eng"}
	for row := range strings.SplitSeq(rows, "\n") {
		if row == "" {
			continue
		}
		fields := strings.SplitN(row, "\t", 12)
		if len(fields) != 12 {
			return OCRResult{}, fmt.Errorf("analysis: incomplete Tesseract row")
		}
		if fields[0] != "5" {
			continue
		}
		text := strings.TrimSpace(fields[11])
		if text == "" {
			continue
		}
		var coords [4]int
		for i, value := range fields[6:10] {
			n, err := strconv.ParseInt(value, 10, 32)
			if err != nil || n < 0 {
				return OCRResult{}, fmt.Errorf("analysis: invalid Tesseract word box")
			}
			coords[i] = int(n)
		}
		score, err := strconv.ParseFloat(fields[10], 64)
		if err != nil || math.IsNaN(score) || score < -1 || score > 100 {
			return OCRResult{}, fmt.Errorf("analysis: invalid Tesseract confidence")
		}
		line := [4]string(fields[1:5])
		if full.Len() > 0 {
			if line == previous {
				full.WriteByte(' ')
			} else {
				full.WriteByte('\n')
			}
		}
		full.WriteString(text)
		previous = line
		result.Blocks = append(result.Blocks, OCRBlock{
			Text:       text,
			Confidence: max(0, score) / 100,
			Box:        Box{X: coords[0], Y: coords[1], Width: coords[2], Height: coords[3]},
		})
	}
	result.FullText = full.String()
	return result, nil
}
