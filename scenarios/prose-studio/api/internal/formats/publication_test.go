package formats

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func publish(t *testing.T, req exportRequest) []byte {
	t.Helper()
	body, err := json.Marshal(req)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	exportHandler(w, httptest.NewRequest(http.MethodPost, "/api/v1/formats/export", bytes.NewReader(body)))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, media[req.Format], w.Header().Get("Content-Type"))
	require.Contains(t, w.Header().Get("Content-Disposition"), "."+exportExtension(req.Format))
	return w.Body.Bytes()
}

func publicationFiles(t *testing.T, data []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := map[string]string{}
	for i, f := range z.File {
		r, err := f.Open()
		require.NoError(t, err)
		raw, err := io.ReadAll(r)
		require.NoError(t, err)
		require.NoError(t, r.Close())
		if f.Name == "mimetype" {
			require.Zero(t, i)
			require.Zero(t, f.Method)
			require.Empty(t, f.Extra)
			require.Equal(t, "application/epub+zip", string(raw))
		} else if !strings.HasSuffix(f.Name, ".css") {
			require.NoError(t, xml.Unmarshal(raw, new(any)), f.Name)
		}
		files[f.Name] = string(raw)
	}
	return files
}

func TestCleanSourcePreservesUnicodeWhitespaceAndOrder(t *testing.T) {
	c := chapter{Text: "  Café — 読む\n\tالفصل\n\n"}
	for _, format := range []string{"txt", "md"} {
		req := exportRequest{Format: format, Title: "Draft", Chapters: []chapter{c}}
		require.Equal(t, []byte(c.Text), publish(t, req))
	}
	req := exportRequest{Format: "md", Chapters: []chapter{{"One", "First."}, {"Two", "Second."}}}
	require.Equal(t, "# One\n\nFirst.\n\n---\n\n# Two\n\nSecond.", string(publish(t, req)))
	req.Format = "txt"
	require.Equal(t, "One\n\nFirst.\n\n⁂\n\nTwo\n\nSecond.", string(publish(t, req)))
}

func TestPublicationMarkupAndSafeLinks(t *testing.T) {
	req := exportRequest{Title: "Reports & findings", Language: "en-GB", Format: "epub", Chapters: []chapter{
		{"Tables <1>", "## Unit costs\n| units | cost |\n| --- | --- |\n| 3 | 6 |\n- [source](https://example.org/a?x=1&y=2)\n> **Keep** this.\n" + "```go\n3 * 2 * 1\n```"},
		{"Limits", "[unsafe](file:///tmp/test) <script>\nA * B * C"},
	}}
	epub := publicationFiles(t, publish(t, req))
	require.Contains(t, epub["EPUB/book.opf"], "<dc:language>en-GB</dc:language>")
	require.Contains(t, epub["EPUB/nav.xhtml"], `href="chapter-2.xhtml">Limits`)
	require.Contains(t, epub["EPUB/chapter-1.xhtml"], "<strong>Keep</strong>")
	require.Contains(t, epub["EPUB/chapter-1.xhtml"], "3 * 2 * 1")
	require.NotContains(t, epub["EPUB/chapter-1.xhtml"], "---")
	require.Contains(t, epub["EPUB/chapter-1.xhtml"], `href="https://example.org/a?x=1&amp;y=2"`)
	require.NotContains(t, epub["EPUB/chapter-2.xhtml"], `href="file:`)
	require.NotContains(t, epub["EPUB/chapter-2.xhtml"], "<script>")
	require.Contains(t, epub["EPUB/chapter-2.xhtml"], "A * B * C")

	req.Format = "docx"
	doc := publicationFiles(t, publish(t, req))
	require.Contains(t, doc["word/document.xml"], "<w:pageBreakBefore/>")
	require.Contains(t, doc["word/document.xml"], "A * B * C")
	require.Contains(t, doc["word/document.xml"], "<w:tbl>")
	require.Contains(t, doc["word/footer.xml"], `w:instr="PAGE"`)
	require.Contains(t, doc["word/_rels/document.xml.rels"], "https://example.org/a?x=1&amp;y=2")
	require.NotContains(t, doc["word/_rels/document.xml.rels"], "file:")
}

func TestLongManuscriptKeepsEveryChapter(t *testing.T) {
	// Distinct boundaries catch chapter omissions, reordering and truncation.
	req := exportRequest{Title: "Length regression", Format: "docx"}
	var expected []string
	for n := 1; n <= 60; n++ {
		chapterText := strings.Repeat("river bridge morning light ", 500) + fmt.Sprintf("line %d", n)
		title := fmt.Sprintf("Part %d", n)
		req.Chapters = append(req.Chapters, chapter{title, chapterText})
		expected = append(expected, title, chapterText)
	}
	plain, err := docxText(publish(t, req), true)
	require.NoError(t, err)
	require.True(t, strings.Join(expected, "\n") == plain, "Word content changed")
	req.Format = "epub"
	book := publicationFiles(t, publish(t, req))
	for i, c := range req.Chapters {
		require.Contains(t, book[fmt.Sprintf("EPUB/chapter-%d.xhtml", i+1)], "<p>"+c.Text+"</p>")
	}
}

func TestPublicationRejectsAmbiguousOrInvalidInput(t *testing.T) {
	for _, input := range []string{
		`{"format":"docx","text":"other","chapters":[{"text":"one"}]}`,
		`{"format":"md","chapters":[]}`,
		`{"format":"epub","language":"bad <tag>"}`,
		`{"format":"epub","chapters":[{"text":"bad\u0001data"}]}`,
		`{"format":"epub","text":"first"} {"text":"second"}`,
	} {
		w := httptest.NewRecorder()
		exportHandler(w, httptest.NewRequest(http.MethodPost, "/api/v1/formats/export", strings.NewReader(input)))
		require.Equal(t, http.StatusBadRequest, w.Code, input)
		require.Empty(t, w.Header().Get("Content-Disposition"))
	}
}

func TestPublicationSeparatesSceneOrnamentsFromListItems(t *testing.T) {
	source := "The door closed.\n\n* * *\n\nMorning.\n***\n* Pack a lunch\n```\n* * *\n```"
	req := exportRequest{Format: "docx", Chapters: []chapter{{Text: source}}}
	file := publicationFiles(t, publish(t, req))
	doc := file["word/document.xml"]
	require.Equal(t, 2, strings.Count(doc, `<w:pStyle w:val="SceneBreak"/>`))
	require.Equal(t, 1, strings.Count(doc, "<w:numPr>"))
	require.Equal(t, 2, strings.Count(doc, ">* * *</w:t>"))
	require.Contains(t, doc, ">***</w:t>")
	require.Contains(t, file["word/styles.xml"], `<w:jc w:val="center"/>`)
	req.Format = "epub"
	page := publicationFiles(t, publish(t, req))["EPUB/chapter-1.xhtml"]
	require.Contains(t, page, `<div class="scene" role="separator">* * *</div>`)
	require.Contains(t, page, `<div class="scene" role="separator">***</div>`)
	require.Contains(t, page, "<li>Pack a lunch</li>")
	require.Contains(t, page, "<pre><code>* * *")
	for _, format := range []string{"txt", "md"} {
		req.Format = format
		require.Equal(t, source, string(publish(t, req)))
	}
}
