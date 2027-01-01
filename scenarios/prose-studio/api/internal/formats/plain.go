package formats

import (
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

// plain renders the shared Markdown dialect as readable text for pasting into
// plain-text fields. It is opt-in: txt and md remain byte-exact source.
func (req exportRequest) plain() []byte {
	if req.Chapters == nil {
		return []byte(cleanText(req.Text))
	}
	var b strings.Builder
	for i, c := range req.Chapters {
		if i > 0 {
			b.WriteString("\n\n⁂\n\n")
		}
		if c.Title != "" {
			b.WriteString(c.Title + "\n\n")
		}
		b.WriteString(cleanText(c.Text))
	}
	return []byte(b.String())
}

func cleanText(source string) string {
	source = strings.ReplaceAll(source, "\r\n", "\n")
	var lines []string
	emitted := false
	_ = walkChapter(chapter{Text: source}, func(b block) error {
		line, keep := plainBlock(b)
		if !keep {
			return nil
		}
		lines = append(lines, line)
		emitted = true
		return nil
	})
	out := strings.Join(lines, "\n")
	if emitted && strings.HasSuffix(source, "\n") {
		out += "\n"
	}
	return out
}

func plainBlock(b block) (string, bool) {
	switch b.kind {
	case "row":
		return plainRow(b.text)
	case "code", "scene", "chapter":
		return b.text, true
	case "break":
		return "", true
	case "bullet":
		return b.marker + " " + cleanInline(b.text), true
	case "quote":
		return cleanInline(stripQuotes(b.text)), true
	default:
		return cleanInline(b.text), true
	}
}

func plainRow(line string) (string, bool) {
	cells := tableCells(line)
	if tableDivider(cells) {
		return "", false
	}
	for i, cell := range cells {
		cells[i] = cleanInline(cell)
	}
	return strings.Join(cells, "\t"), true
}

func stripQuotes(text string) string {
	for strings.HasPrefix(text, "> ") {
		text = text[2:]
	}
	return text
}

func cleanInline(source string) string {
	var out strings.Builder
	for i := 0; i < len(source); {
		end, text, ok := plainToken(source, i)
		if !ok {
			out.WriteByte(source[i])
			i++
			continue
		}
		out.WriteString(text)
		i = end
	}
	return out.String()
}

func plainToken(s string, i int) (int, string, bool) {
	switch s[i] {
	case '`':
		return plainCode(s, i)
	case '[':
		return plainLink(s, i)
	case '*':
		return plainEmphasis(s, i)
	case 'h', 'm':
		return plainURL(s, i)
	}
	return 0, "", false
}

func plainCode(s string, i int) (int, string, bool) {
	n := backtickRun(s[i:])
	for j := i + n; j < len(s); {
		if s[j] != '`' {
			j++
			continue
		}
		m := backtickRun(s[j:])
		if m == n {
			return j + m, s[i+n : j], true
		}
		j += m
	}
	return i + n, s[i : i+n], true
}

func backtickRun(s string) int {
	n := 0
	for n < len(s) && s[n] == '`' {
		n++
	}
	return n
}

func plainLink(s string, i int) (int, string, bool) {
	closeLabel := strings.IndexByte(s[i+1:], ']')
	if closeLabel < 0 {
		return 0, "", false
	}
	labelEnd := i + 1 + closeLabel
	label := s[i+1 : labelEnd]
	if label == "" || strings.ContainsAny(label, "[\n") || labelEnd+1 >= len(s) || s[labelEnd+1] != '(' {
		return 0, "", false
	}
	targetEnd, target, ok := parseLinkTarget(s, labelEnd+2)
	if !ok {
		return 0, "", false
	}
	end := targetEnd + 1
	if !plainLinkAllowed(target) {
		return end, s[i:end], true
	}
	return end, cleanInline(label) + " (" + target + ")", true
}

func parseLinkTarget(s string, start int) (int, string, bool) {
	depth := 1
	for j := start; j < len(s); j++ {
		switch s[j] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return j, s[start:j], true
			}
		case '\n', '\r':
			return 0, "", false
		}
	}
	return 0, "", false
}

func plainLinkAllowed(target string) bool {
	if target == "" || strings.ContainsAny(target, " \t\r\n\\") || hasControl(target) {
		return false
	}
	if strings.HasPrefix(target, "//") {
		return false
	}
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	if u.Scheme == "" {
		return u.Host == ""
	}
	return linkTarget(target) != ""
}

func hasControl(s string) bool {
	for _, r := range s {
		if r < 32 || r == 0x7f {
			return true
		}
	}
	return false
}

func plainURL(s string, i int) (int, string, bool) {
	if i > 0 && !isURLBoundary(s[i-1]) {
		return 0, "", false
	}
	if !hasURLPrefix(s[i:]) {
		return 0, "", false
	}
	end := i
	for end < len(s) && !isASCIISpace(s[end]) {
		end++
	}
	return end, s[i:end], true
}

func hasURLPrefix(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "mailto:")
}

func isURLBoundary(b byte) bool {
	switch b {
	case ' ', '\t', '\r', '\n', '(', '[', '<', '"', '\'', ':', '=', '>':
		return true
	}
	return false
}

func isASCIISpace(b byte) bool {
	return b == ' ' || b == '\t' || b == '\r' || b == '\n'
}

func plainEmphasis(s string, i int) (int, string, bool) {
	n := starRun(s[i:])
	marker := s[i : i+n]
	if !canOpenEmphasis(s, i, n) {
		return i + n, marker, true
	}
	offset := strings.IndexByte(s[i+n:], '*')
	if offset <= 0 {
		return i + n, marker, true
	}
	contentEnd := i + n + offset
	if !strings.HasPrefix(s[contentEnd:], marker) || !validEmphasisContent(s[i+n:contentEnd]) || wordAfter(s, contentEnd+len(marker)) || slashAt(s, contentEnd+len(marker)) {
		return i + n, marker, true
	}
	return contentEnd + len(marker), cleanInline(s[i+n : contentEnd]), true
}

func canOpenEmphasis(s string, i, n int) bool {
	if n < 1 || n > 3 || wordBefore(s, i) || prevSlash(s, i) {
		return false
	}
	start := i + n
	return start < len(s) && s[start] != '*'
}

func validEmphasisContent(content string) bool {
	if content == "" {
		return false
	}
	first, _ := utf8.DecodeRuneInString(content)
	last, _ := utf8.DecodeLastRuneInString(content)
	return !unicode.IsSpace(first) && !unicode.IsSpace(last)
}

func starRun(s string) int {
	n := 0
	for n < len(s) && s[n] == '*' {
		n++
	}
	return n
}

func wordBefore(s string, i int) bool {
	if i == 0 {
		return false
	}
	r, _ := utf8.DecodeLastRuneInString(s[:i])
	return isWordRune(r)
}

func wordAfter(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return isWordRune(r)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

func prevSlash(s string, i int) bool {
	return i > 0 && s[i-1] == '/'
}

func slashAt(s string, i int) bool {
	return i >= 0 && i < len(s) && s[i] == '/'
}
