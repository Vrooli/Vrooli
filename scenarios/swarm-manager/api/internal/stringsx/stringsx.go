// Package stringsx holds small, behaviorally shared string primitives.
package stringsx

import "strings"

// FirstNonEmpty returns the first non-blank value, trimmed.
func FirstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// TruncateRunes limits a string by Unicode code points without splitting a
// rune. A nonpositive limit leaves the input unchanged.
func TruncateRunes(value string, max int) string {
	if max <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}
