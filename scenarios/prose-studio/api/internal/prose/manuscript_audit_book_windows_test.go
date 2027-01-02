package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBookAuditChapterWindowsNumberedHeadingsAndFences(t *testing.T) {
	text := strings.Join([]string{
		"# Book",
		"",
		"## 1. Arrival",
		"",
		"Body one.",
		"",
		"```md",
		"## 2. False",
		"```",
		"",
		"## 2. Departure",
		"",
		"Body two.",
	}, "\n")
	windows, err := bookAuditChapterWindows(text, []string{"Arrival", "Departure"})
	require.NoError(t, err)
	require.Equal(t, 3, windows[1].headingLine)
	require.Equal(t, 11, windows[2].headingLine)
	bodyOne := text[windows[1].bodyStart:windows[1].bodyEnd]
	require.Contains(t, bodyOne, "Body one.")
	require.Contains(t, bodyOne, "## 2. False")
	require.NotContains(t, bodyOne, "Body two.")
	bodyTwo := text[windows[2].bodyStart:windows[2].bodyEnd]
	require.Contains(t, bodyTwo, "Body two.")
}

func TestBookAuditChapterWindowsReverseNumbering(t *testing.T) {
	text := "# Book\n\n## Arrival\n\nBody.\n\n## Departure\n\nMore.\n"
	windows, err := bookAuditChapterWindows(text, []string{"1. Arrival", "2. Departure"})
	require.NoError(t, err)
	require.Equal(t, 3, windows[1].headingLine)
	require.Equal(t, 7, windows[2].headingLine)
}

func TestBookAuditChapterWindowsStrictMismatchRefusal(t *testing.T) {
	t.Run("wrong number", func(t *testing.T) {
		_, err := bookAuditChapterWindows("## 2. Arrival\n\nBody.\n", []string{"Arrival"})
		require.Error(t, err)
	})
	t.Run("ambiguous headings", func(t *testing.T) {
		_, err := bookAuditChapterWindows("## Arrival\n\nOne.\n\n## 1. Arrival\n\nTwo.\n", []string{"Arrival"})
		require.Error(t, err)
	})
	t.Run("missing heading", func(t *testing.T) {
		_, err := bookAuditChapterWindows("## Departure\n\nBody.\n", []string{"Arrival"})
		require.Error(t, err)
	})
}
