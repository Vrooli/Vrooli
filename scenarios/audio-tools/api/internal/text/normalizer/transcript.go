package normalizer

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var listLine = regexp.MustCompile(`^([0-9]+[.)]|[-*•]) `)

// Transcript joins provider line wraps while retaining explicit paragraphs
// and list items. It is idempotent across decoding, policy and serving.
func Transcript(text string) string {
	if !strings.Contains(text, "\n") {
		return strings.Join(strings.Fields(text), " ")
	}
	var out strings.Builder
	paragraph := false
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		line = strings.Join(strings.Fields(line), " ")
		if line == "" {
			paragraph = true
			continue
		}
		if out.Len() > 0 {
			switch {
			case paragraph:
				out.WriteString("\n\n")
			case listLine.MatchString(line):
				out.WriteByte('\n')
			default:
				out.WriteString(segmentSeparator(out.String(), line))
			}
		}
		out.WriteString(line)
		paragraph = false
	}
	return out.String()
}

// JoinSegments preserves the provider's text inside each segment. Only infer
// spacing at a decode boundary, never rewrite a space the speaker supplied.
func JoinSegments(parts ...string) string {
	var out strings.Builder
	for _, part := range parts {
		next := strings.TrimSpace(part)
		if next == "" {
			continue
		}
		if out.Len() > 0 {
			if strings.Count(part[:len(part)-len(strings.TrimLeftFunc(part, unicode.IsSpace))], "\n") >= 2 {
				out.WriteString("\n\n")
			} else {
				out.WriteString(segmentSeparator(out.String(), next))
			}
		}
		out.WriteString(next)
	}
	return out.String()
}

func segmentSeparator(left, right string) string {
	if listLine.MatchString(right) && listLine.MatchString(left[strings.LastIndexByte(left, '\n')+1:]) {
		return "\n"
	}
	a, _ := utf8.DecodeLastRuneInString(left)
	b, _ := utf8.DecodeRuneInString(right)
	const marks = "、。，！？：；）】」』"
	if strings.ContainsRune(marks, b) || (compactScript(b) && (compactScript(a) || strings.ContainsRune(marks, a))) {
		return ""
	}
	return " "
}

func compactScript(r rune) bool {
	return unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana) || r == 'ー'
}

// SplitWords splits after count whitespace-delimited words, leaving the
// original boundary (including paragraph breaks) on the right.
func SplitWords(text string, count int) (string, string) {
	if count <= 0 {
		return "", text
	}
	inWord := false
	for i, r := range text {
		if unicode.IsSpace(r) {
			if inWord {
				count--
				if count == 0 {
					return text[:i], text[i:]
				}
			}
			inWord = false
		} else {
			inWord = true
		}
	}
	return text, ""
}
