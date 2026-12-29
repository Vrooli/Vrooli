package domains

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func testPlan(t *testing.T) manuscriptPlan {
	t.Helper()
	plan := filepath.Join(t.TempDir(), "plan.json")
	data := `{"title":"Counting runs","audience":"Researchers","situation":"research-essay","purpose":"Distinguish eligibility and creation","continuity":"No writes during the scan","chapters":[{"title":"Limits","brief":"Qualify the conclusion","carry":"Need the watermark","minWords":4,"maxWords":100,"anchors":["SQLite"],"sources":[1]}],"sources":[{"url":"https://www.sqlite.org/isolation.html","notes":"Review transactions privately."},{"url":"https://www.sqlite.org/backup.html","notes":"Unused source"}]}`
	require.NoError(t, os.WriteFile(plan, []byte(data), 0600))
	p, err := readManuscriptPlan(plan)
	require.NoError(t, err)
	return p
}

func TestManuscriptEvidenceAndBoundaries(t *testing.T) {
	p := testPlan(t)
	for input, reason := range map[string]string{
		"SQLite omits the final marker [1].":                                     "truncation",
		"SQLite [1]\n[[END 1]]":                                                  "words",
		"SQLite has no marker.\n[[END 1]]":                                       "citation",
		"SQLite has this [2].\n[[END 1]]":                                        "unassigned",
		"SQLite documentation is here https://somewhere.invalid [1].\n[[END 1]]": "unexpected link",
		"Read the page now [1].\n[[END 1]]":                                      "required term",
		"SQLite terminal [1] text.\n```\n[[END 1]]":                              "fence",
		strings.Repeat("SQLite reads the page [1].\n", 3) + "[[END 1]]":          "repeated passage",
	} {
		_, err := p.checkedBody(0, input, map[string]bool{})
		require.ErrorContains(t, err, reason)
	}
	output, err := p.checkedBody(0, "SQLite isolates the transactions [1].\r\n[[END 1]]", map[string]bool{})
	require.NoError(t, err)
	require.Equal(t, "SQLite isolates the transactions [1].\n\n## Sources\n\n[1] <https://www.sqlite.org/isolation.html>", output)
	require.Equal(t, 5, p.bodyWords(0, output))
	p.Chapters[0].Sources = nil
	require.ErrorContains(t, p.validate(), "nonfiction")
	p.Situation = "novel-chapter"
	require.NoError(t, p.validate())
	output, err = p.checkedBody(0, "At noon SQLite rang the bell.\n[[END 1]]", map[string]bool{})
	require.NoError(t, err)
	require.Equal(t, "At noon SQLite rang the bell.", output)
}

func TestNovelLengthContinuityAndRepeats(t *testing.T) {
	p := testPlan(t)
	p.Situation = "novel-chapter"
	p.Chapters = nil
	seen := map[string]bool{}
	previous := ""
	for i := range 100 {
		p.Chapters = append(p.Chapters, chapterPlan{Title: fmt.Sprintf("Chapter %d", i+1), Brief: "Continue the story", Carry: fmt.Sprintf("Key %d moved", i), MinWords: 600, MaxWords: 620})
		var text strings.Builder
		for j := range 600 {
			fmt.Fprintf(&text, "word%d ", i*600+j)
		}
		raw := text.String() + "🌊\n" + endMarker(i)
		msg := p.instruction(i, previous, false)
		if i > 0 {
			require.Contains(t, msg, fmt.Sprintf("Key %d moved", i-1))
			require.Contains(t, msg, fmt.Sprintf("word%d 🌊", i*600-1))
		}
		body, err := p.checkedBody(i, raw, seen)
		require.NoError(t, err)
		previous = previousEnding(body)
		require.Len(t, []rune(previous), 1600)
	}
	require.NoError(t, p.validate())
	_, err := p.outline()
	require.NoError(t, err)
	require.True(t, repeatedPassage(strings.ToUpper(previous), seen))
}

func TestManuscriptNeverOverwritesExport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "book.md")
	require.NoError(t, writeNewManuscript(path, "First"))
	require.ErrorIs(t, writeNewManuscript(path, "Later"), os.ErrExist)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, "First", string(data))
}

func TestManuscriptRejectsReorderedOutline(t *testing.T) {
	a := chapterState{chapterRef: chapterRef{"a", 1}}
	b := chapterState{chapterRef: chapterRef{"b", 1}}
	p := outlineState{ID: "p", Generation: 1, Pieces: []chapterState{a, b}}
	q := p
	require.True(t, p.matches(q))
	q.Pieces = []chapterState{b, a}
	require.False(t, p.matches(q))
	q.Pieces = []chapterState{a, b}
	q.Pieces[1].Cut = true
	require.False(t, p.matches(q))
}

func TestNovelPreservesWriterEnding(t *testing.T) {
	p := testPlan(t)
	p.Situation = "novel-chapter"
	p.Chapters[0].Ending = "The page was blank."
	first := "She closed SQLite. The page was blank."
	got, err := p.checkedBody(0, first, map[string]bool{})
	require.NoError(t, err)
	require.Equal(t, first, got)
	_, err = p.checkedBody(0, first+" More.", map[string]bool{})
	require.ErrorContains(t, err, "planned ending")
	_, err = p.checkedBody(0, first+first, map[string]bool{})
	require.ErrorContains(t, err, "planned ending")
}

func TestManuscriptDocumentationPlans(t *testing.T) {
	data, err := os.ReadFile("../../docs/operations/MANUSCRIPT.md")
	require.NoError(t, err)
	examples := strings.Split(string(data), "```json\n")
	require.Len(t, examples, 3)
	for _, example := range examples[1:] {
		plan := filepath.Join(t.TempDir(), "plan.json")
		require.NoError(t, os.WriteFile(plan, []byte(strings.Split(example, "```")[0]), 0600))
		p, err := readManuscriptPlan(plan)
		require.NoError(t, err)
		require.Len(t, p.Chapters, 2)
		_, err = p.outline()
		require.NoError(t, err)
	}
}
