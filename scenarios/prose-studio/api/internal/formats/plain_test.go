package formats

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPlainExportReadableText(t *testing.T) {
	source := "# Heading *one*\n\n" +
		"Paragraph with **bold**, *italic*, ***both***, `code *literal* [x](y)` and [Label](https://example.org/a_(b)?x=1&y=2#frag).\n" +
		"Second line with a * b * c, 2*3*4, snake_case_name and https://example.org/a*b*c.\n" +
		"- Bullet with **bold**\n" +
		"1. Ordered *step*\n" +
		"> Quoted text\n" +
		"> > Nested quote\n" +
		"| Name | Link |\n" +
		"| --- | --- |\n" +
		"| **A** &#124; B | [Site](https://example.org/x) |\n" +
		"This is `**literal**`.\n" +
		"```go\n" +
		"* * *\n" +
		"# not heading\n" +
		"fmt.Println(\"*x*\")\n" +
		"```\n" +
		"Trailing paragraph."
	want := "Heading one\n\n" +
		"Paragraph with bold, italic, both, code *literal* [x](y) and Label (https://example.org/a_(b)?x=1&y=2#frag).\n" +
		"Second line with a * b * c, 2*3*4, snake_case_name and https://example.org/a*b*c.\n" +
		"- Bullet with bold\n" +
		"1. Ordered step\n" +
		"Quoted text\n" +
		"Nested quote\n" +
		"Name\tLink\n" +
		"A | B\tSite (https://example.org/x)\n" +
		"This is **literal**.\n" +
		"* * *\n" +
		"# not heading\n" +
		"fmt.Println(\"*x*\")\n" +
		"Trailing paragraph."
	req := exportRequest{Format: "plain", Text: source}
	require.Equal(t, want, string(publish(t, req)))
}

func TestPlainProjectSeparatorAndDownloadName(t *testing.T) {
	req := exportRequest{Format: "plain", Title: "My Draft", Chapters: []chapter{
		{Title: "One", Text: "First **chapter**.\n"},
		{Title: "Two", Text: "Second [chapter](https://example.org/a_(b)?q=1)."},
	}}
	body, err := json.Marshal(req)
	require.NoError(t, err)
	w := httptest.NewRecorder()
	exportHandler(w, httptest.NewRequest(http.MethodPost, "/api/v1/formats/export", bytes.NewReader(body)))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="MyDraft.txt"`, w.Header().Get("Content-Disposition"))
	require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
	require.Equal(t, "One\n\nFirst chapter.\n\n\n⁂\n\nTwo\n\nSecond chapter (https://example.org/a_(b)?q=1).", w.Body.String())
}

func TestPlainLinksKeepRelativeAndUnsafeText(t *testing.T) {
	source := "[Guide](docs/guide.md) and [Top](#section) and [Wiki](https://example.org/wiki/A_(b)?x=1&y=2) " +
		"and [Mail](mailto:a@example.org) and [Unsafe](javascript:alert(1)) and [File](file:///tmp/x) " +
		"and [Raw](https://example.org/a b) and [Proto](//example.org/x)."
	want := "Guide (docs/guide.md) and Top (#section) and Wiki (https://example.org/wiki/A_(b)?x=1&y=2) " +
		"and Mail (mailto:a@example.org) and [Unsafe](javascript:alert(1)) and [File](file:///tmp/x) " +
		"and [Raw](https://example.org/a b) and [Proto](//example.org/x)."
	req := exportRequest{Format: "plain", Text: source}
	require.Equal(t, want, string(publish(t, req)))
}

func TestPlainCodeAndUnicodePreserved(t *testing.T) {
	source := "Café — 読む\n\n`**not bold** *not italic*` and ``a ` b``\n```\n# heading\n> quote\n| a | b |\n| --- | --- |\n```\nEnd.\n"
	want := "Café — 読む\n\n**not bold** *not italic* and a ` b\n# heading\n> quote\n| a | b |\n| --- | --- |\nEnd.\n"
	req := exportRequest{Format: "plain", Text: source}
	require.Equal(t, want, string(publish(t, req)))
}

func TestPlainLeavesTxtAndMarkdownByteExact(t *testing.T) {
	raw := "  # Title  \n**bold** [Link](https://example.org/a_(b)?x=1)\n| a | b |\n| --- | --- |\n> quote\n"
	for _, format := range []string{"txt", "md"} {
		req := exportRequest{Format: format, Title: "Ignored", Text: raw}
		require.Equal(t, raw, string(publish(t, req)))
	}
	chapters := []chapter{{Title: "One", Text: "**First**\n"}, {Title: "", Text: "Second [x](docs/a.md)"}}
	txt := exportRequest{Format: "txt", Chapters: chapters}
	require.Equal(t, "One\n\n**First**\n\n\n⁂\n\nSecond [x](docs/a.md)", string(publish(t, txt)))
	md := exportRequest{Format: "md", Chapters: chapters}
	require.Equal(t, "# One\n\n**First**\n\n\n---\n\nSecond [x](docs/a.md)", string(publish(t, md)))
	plain := exportRequest{Format: "plain", Chapters: chapters}
	require.Equal(t, "One\n\nFirst\n\n\n⁂\n\nSecond x (docs/a.md)", string(publish(t, plain)))
}

func TestPlainIgnoresPrivateFieldsAndPreservesAmbiguousText(t *testing.T) {
	raw := "{\"format\":\"plain\",\"title\":\"Private Test\",\"text\":\"# Ideas\\nA * B * C\\nx_y = 2*3*4\\n<https://example.org>\\n[broken](https://example.org/a b)\\n[fence]\\n```\",\"notes\":\"secret note\",\"history\":[\"hidden\"]}"
	w := httptest.NewRecorder()
	exportHandler(w, httptest.NewRequest(http.MethodPost, "/api/v1/formats/export", strings.NewReader(raw)))
	require.Equal(t, http.StatusOK, w.Code)
	require.Equal(t, "text/plain; charset=utf-8", w.Header().Get("Content-Type"))
	require.Equal(t, `attachment; filename="PrivateTest.txt"`, w.Header().Get("Content-Disposition"))
	require.NotContains(t, w.Body.String(), "secret note")
	require.NotContains(t, w.Body.String(), "hidden")
	require.Equal(t, "Ideas\nA * B * C\nx_y = 2*3*4\n<https://example.org>\n[broken](https://example.org/a b)\n[fence]", w.Body.String())
	// Relative links stay inert text and no path is resolved or fetched.
	require.Equal(t, "x (../secret?y=1)", cleanInline("[x](../secret?y=1)"))
}
