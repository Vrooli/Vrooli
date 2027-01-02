package communication

import (
	"strconv"
	"strings"
	"unicode/utf8"
)

// decodeCSSEscapes normalizes CSS escapes for conservative Content-ID checks.
// It does not render HTML, load resources, or alter the outgoing source.
func decodeCSSEscapes(input string) string {
	var out strings.Builder
	out.Grow(len(input))
	for i := 0; i < len(input); {
		if input[i] != '\\' {
			out.WriteByte(input[i])
			i++
			continue
		}
		i++
		if i == len(input) {
			out.WriteRune('\ufffd')
			break
		}
		if input[i] == '\n' || input[i] == '\f' {
			i++
			continue
		}
		if input[i] == '\r' {
			i++
			if i < len(input) && input[i] == '\n' {
				i++
			}
			continue
		}
		start := i
		for i < len(input) && i-start < 6 && isCSSHex(input[i]) {
			i++
		}
		if i > start {
			value, _ := strconv.ParseUint(input[start:i], 16, 32)
			r := rune(value)
			if r == 0 || r > utf8.MaxRune || r >= 0xd800 && r <= 0xdfff {
				r = '\ufffd'
			}
			out.WriteRune(r)
			if i < len(input) && isCSSSpace(input[i]) {
				if input[i] == '\r' && i+1 < len(input) && input[i+1] == '\n' {
					i++
				}
				i++
			}
			continue
		}
		r, width := utf8.DecodeRuneInString(input[i:])
		out.WriteRune(r)
		i += width
	}
	return out.String()
}

func isCSSHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}
func isCSSSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' }
