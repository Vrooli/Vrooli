package portability

import (
	"bytes"
	"fmt"
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestGroceryPDFRepeatsScopeAndPageNumbersAcrossLongA4Checklist(t *testing.T) {
	lines := make([]GroceryChecklistLine, 0, 47)
	for i := 1; i <= 47; i++ {
		lines = append(lines, GroceryChecklistLine{
			Label: fmt.Sprintf("Item %d · Café towels and a long label with ingredients kept under a kitchen sink", i),
			Aisle: "household", Need: "½ pack", Picked: i == 1,
		})
	}
	lines[0].Stock = "2 packs"
	lines[0].AvailableStock = "¼ pack"
	lines[0].Remaining = "¼ pack"
	const scope = "2026-11-30 through 2026-12-06 · Active manual items included"
	content, err := GroceryChecklistPDF(lines, scope, "A4")
	require.NoError(t, err)
	require.Contains(t, string(content), "/MediaBox [0 0 595.28 841.89]")
	require.Contains(t, string(content), "/FontFile2")

	extractor, err := exec.LookPath("pdftotext")
	if err != nil {
		t.Log("pdftotext unavailable for PDF content assertions")
		return
	}
	cmd := exec.CommandContext(t.Context(), extractor, "-", "-")
	cmd.Stdin = bytes.NewReader(content)
	decoded, err := cmd.Output()
	require.NoError(t, err)
	pages := strings.Split(strings.TrimSpace(string(decoded)), "\f")
	require.Greater(t, len(pages), 1)
	for i, page := range pages {
		require.Contains(t, page, "Grocery checklist")
		require.Contains(t, page, scope)
		require.Contains(t, page, fmt.Sprintf("Page %d of %d", i+1, len(pages)))
	}
	require.Contains(t, pages[0], "On hand 2 packs")
	require.Contains(t, pages[0], "Available for these meals ¼ pack")
	require.Contains(t, pages[0], "Remaining ¼ pack")
	require.Contains(t, pages[len(pages)-1], "Item 47 · Café towels")
	require.Contains(t, pages[len(pages)-1], "Need ½ pack")
}
