package prose

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func mustAuditPlan(t *testing.T, raw string) manuscriptAuditPlan {
	t.Helper()
	plan, err := parseManuscriptAuditPlan(raw)
	require.NoError(t, err)
	return plan
}

const evidencePlan = `{
  "title": "Tides",
  "continuity": "The tide turns.",
  "chapters": [
    {"title": "Biennial", "brief": "First chapter.", "carry": "The tide turns."},
    {"title": "Interval", "brief": "Second chapter.", "carry": "Night falls."}
  ]
}`

func TestExtractAuditChapterAcceptsUnmodifiedAndNumberedHeadings(t *testing.T) {
	plan := mustAuditPlan(t, evidencePlan)
	unmodified := "# Tides\n\n## Biennial\n\nOpening line.\n\n## Interval\n\nSecond.\n"
	window, err := extractAuditChapter(unmodified, plan, 1)
	require.NoError(t, err)
	require.Equal(t, 3, window.HeadingLine)
	require.Equal(t, strings.Index(unmodified, "\nOpening line."), window.BodyStartByte)
	require.Equal(t, "\nOpening line.\n\n", window.Body)

	numbered := "# Tides\r\n\r\n## 1. Biennial\r\n\r\nOpening line.\r\n\r\n## 2. Interval\r\n\r\nSecond.\r\n"
	window, err = extractAuditChapter(numbered, plan, 1)
	require.NoError(t, err)
	require.Equal(t, 3, window.HeadingLine)
	require.Equal(t, strings.Index(numbered, "\r\nOpening line."), window.BodyStartByte)
	require.Equal(t, "\r\nOpening line.\r\n\r\n", window.Body)

	window, err = extractAuditChapter(numbered, plan, 2)
	require.NoError(t, err)
	require.Equal(t, 7, window.HeadingLine)
	require.Equal(t, strings.Index(numbered, "\r\nSecond."), window.BodyStartByte)
	require.Equal(t, "\r\nSecond.\r\n", window.Body)
}

func TestExtractAuditChapterPreservesNumberedLiteralTitles(t *testing.T) {
	plan := mustAuditPlan(t, `{
  "title": "Tides",
  "continuity": "The tide turns.",
  "chapters": [
    {"title": "1984. Biennial", "brief": "First chapter.", "carry": "The tide turns."},
    {"title": "7. Habits", "brief": "Second chapter.", "carry": "Night falls."}
  ]
}`)
	text := "# Tides\n\n## 1984. Biennial\n\nLiteral.\n\n## 7. Habits\n\nLiteral two.\n"
	for chapter, title := range map[int]string{1: "1984. Biennial", 2: "7. Habits"} {
		window, err := extractAuditChapter(text, plan, chapter)
		require.NoError(t, err)
		require.Equal(t, title, window.Title)
		require.Contains(t, window.Body, "Literal")
	}
	// A literal numbered title is not treated as the planned chapter number.
	_, err := extractAuditChapter("# Tides\n\n## Habits\n", plan, 2)
	require.ErrorContains(t, err, "heading")
}

func TestExtractAuditChapterRejectsWrongChapterNumbers(t *testing.T) {
	plan := mustAuditPlan(t, evidencePlan)
	for _, text := range []string{
		"# Tides\n\n## 2. Biennial\n\nBody.\n",
		"# Tides\n\n## 3. Biennial\n\nBody.\n",
		"# Tides\n\n## 0. Biennial\n\nBody.\n",
	} {
		_, err := extractAuditChapter(text, plan, 1)
		require.ErrorContains(t, err, "heading")
	}
}

func TestExtractAuditChapterRejectsAmbiguousHeadingsAndPlanTitles(t *testing.T) {
	plan := mustAuditPlan(t, evidencePlan)
	duplicateHeadings := "# Tides\n\n## Biennial\n\nOne.\n\n## 1. Biennial\n\nTwo.\n\n## Interval\n\nThree.\n"
	_, err := extractAuditChapter(duplicateHeadings, plan, 1)
	require.ErrorContains(t, err, "ambiguous")

	duplicateTitles := mustAuditPlan(t, `{
  "title": "Tides",
  "continuity": "The tide turns.",
  "chapters": [
    {"title": "Biennial", "brief": "First.", "carry": "One."},
    {"title": "Biennial", "brief": "Second.", "carry": "Two."}
  ]
}`)
	_, err = extractAuditChapter("# Tides\n\n## Biennial\n\nBody.\n", duplicateTitles, 1)
	require.ErrorContains(t, err, "ambiguous")
}

func TestAuditMarkdownHeadingsIgnoresCRLFFencedPseudoHeadings(t *testing.T) {
	text := "# Tides\r\n\r\n```md\r\n## Biennial\r\n```\r\n\r\n~~~md\r\n## Interval\r\n~~~\r\n\r\n## Biennial\r\n\r\nReal body.\r\n"
	headings := auditMarkdownHeadings(text)
	require.Len(t, headings, 1)
	require.Equal(t, "Biennial", headings[0].title)
	require.Equal(t, 11, headings[0].line)
	require.Equal(t, strings.Index(text, "## Biennial\r\n\r\nReal body."), headings[0].start)
	require.Equal(t, strings.Index(text, "\r\nReal body."), headings[0].next)

	plan := mustAuditPlan(t, evidencePlan)
	window, err := extractAuditChapter(text, plan, 1)
	require.NoError(t, err)
	require.Equal(t, 11, window.HeadingLine)
	require.Equal(t, "\r\nReal body.\r\n", window.Body)
}

func TestManuscriptAuditAcceptsNumberedImportedManuscript(t *testing.T) {
	gateway := &auditFixtureGateway{reply: `{"findings":[]}`}
	studio := NewStudio(NewWithGateway(nil, gateway))
	resp, err := studio.AuditManuscriptContinuity(t.Context(), ManuscriptAuditRequest{
		Plan:       evidencePlan,
		Manuscript: "# Tides\n\n## 1. Biennial\n\nOpening line.\n\n## 2. Interval\n\nSecond.\n",
		Chapter:    1,
	})
	require.NoError(t, err)
	require.Equal(t, "complete", resp.Status)
	require.Equal(t, 3, resp.Chapters[0].HeadingLine)
}
