package formats

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const scanLimit = 10

var scanSlot = make(chan struct{}, 1)
var pageCount = regexp.MustCompile(`(?m)^Pages:\s+([0-9]+)\s*$`)

// Rasterize one page at a time. A single slot and fixed dimensions bound
// concurrent OCR memory even when a résumé declares a very large page size.
func scanPDF(ctx context.Context, path string) (string, error) {
	select {
	case scanSlot <- struct{}{}:
		defer func() { <-scanSlot }()
	default:
		return "", fmt.Errorf("another PDF is being recognized. Retry when it finishes")
	}
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	count, err := scanPageCount(ctx, path)
	if err != nil {
		return "", err
	}
	base := filepath.Join(filepath.Dir(path), "page")
	pages := make([]string, count)
	for i := range pages {
		page := strconv.Itoa(i + 1)
		render := exec.CommandContext(ctx, "pdftoppm", "-f", page, "-l", page, "-singlefile", "-gray", "-scale-to", "2400", path, base)
		if err := render.Run(); err != nil {
			return "", fmt.Errorf("could not render page %s for recognition: %w", page, err)
		}
		cmd := exec.CommandContext(ctx, "tesseract", base+".pgm", "stdout", "-l", "eng", "--dpi", "220")
		cmd.Env = append(os.Environ(), "OMP_THREAD_LIMIT=1")
		text, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("English recognition failed on page %s. Check the Tesseract English language pack: %w", page, err)
		}
		pages[i] = strings.TrimSpace(string(text))
		if pages[i] == "" {
			return "", fmt.Errorf("no text recognized on page %s. Remove blank pages or try a clearer scan", page)
		}
	}
	return strings.Join(pages, "\n"+pageBreak+"\n"), nil
}

func scanPageCount(ctx context.Context, path string) (int, error) {
	for _, tool := range []string{"pdfinfo", "pdftoppm", "tesseract"} {
		if _, err := exec.LookPath(tool); err != nil {
			return 0, fmt.Errorf("local scan recognition requires %s", tool)
		}
	}
	info := exec.CommandContext(ctx, "pdfinfo", path)
	info.Env = append(os.Environ(), "LC_ALL=C")
	out, err := info.Output()
	match := pageCount.FindSubmatch(out)
	if err != nil || match == nil {
		return 0, fmt.Errorf("could not read PDF pages. Check that the file is valid and unlocked")
	}
	count, err := strconv.Atoi(string(match[1]))
	if err != nil || count < 1 || count > scanLimit {
		return 0, fmt.Errorf("scan recognition accepts 1 to %d pages. Split the PDF first", scanLimit)
	}
	return count, nil
}
