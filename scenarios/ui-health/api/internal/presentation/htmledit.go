package presentation

import (
	"regexp"
	"strings"

	"ui-health/internal/brandsurface"
)

// htmledit holds the small, deterministic string transforms the self-contained
// fixers apply to ui/index.html. The scenarios are generated Vite templates with
// a predictable head, so targeted string edits (insert before </head>, rewrite a
// title, set a meta's content) are sufficient and keep the file's formatting.

var headCloseRe = regexp.MustCompile(`(?i)</head>`)

// headIndent returns the leading whitespace of the existing head children so an
// injected tag lines up. Defaults to four spaces.
func headIndent(content string) string {
	if m := regexp.MustCompile(`(?im)^(\s+)<(?:meta|title|link)\b`).FindStringSubmatch(content); m != nil {
		return m[1]
	}
	return "    "
}

// injectBeforeHeadClose inserts each line (already-rendered tags) immediately
// before </head>, indented to match the head. Returns content unchanged when
// there is no </head> or no lines to add.
func injectBeforeHeadClose(content string, lines []string) string {
	if len(lines) == 0 || !headCloseRe.MatchString(content) {
		return content
	}
	indent := headIndent(content)
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(indent)
		b.WriteString(l)
		b.WriteString("\n")
	}
	loc := headCloseRe.FindStringIndex(content)
	// Trim back to the start of the </head> line so the close tag keeps its own
	// indentation.
	insertAt := loc[0]
	lineStart := strings.LastIndexByte(content[:insertAt], '\n') + 1
	return content[:lineStart] + b.String() + content[lineStart:]
}

// metaLine renders a Tag as an HTML <meta> element.
func metaLine(t brandsurface.Tag) string {
	return `<meta ` + string(t.Kind) + `="` + t.Key + `" content="` + htmlAttr(t.Content) + `" />`
}

// htmlAttr escapes the double-quote and ampersand that would break a quoted
// attribute value.
func htmlAttr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, `"`, "&quot;")
	return s
}

// setMetaContent rewrites the content attribute of the first matching meta tag,
// returning changed=false when no such tag exists.
func setMetaContent(content string, kind brandsurface.TagKind, key, value string) (string, bool) {
	re := regexp.MustCompile(`(?is)<meta\b[^>]*\b` + string(kind) + `\s*=\s*"` + regexp.QuoteMeta(key) + `"[^>]*>`)
	tag := re.FindString(content)
	if tag == "" {
		return content, false
	}
	updated := setContentAttr(tag, value)
	if updated == tag {
		return content, false
	}
	return strings.Replace(content, tag, updated, 1), true
}

var crossOriginAttr = regexp.MustCompile(`(?i)\s+crossorigin\b(\s*=\s*("[^"]*"|'[^']*'|[^\s>]+))?`)
var contentAttrRe = regexp.MustCompile(`(?is)content\s*=\s*"[^"]*"`)

func setContentAttr(tag, value string) string {
	repl := `content="` + htmlAttr(value) + `"`
	if contentAttrRe.MatchString(tag) {
		return contentAttrRe.ReplaceAllString(tag, repl)
	}
	// No content attr — add one before the closing '>'.
	return strings.TrimRight(strings.TrimRight(tag, ">"), "/ ") + " " + repl + " />"
}
