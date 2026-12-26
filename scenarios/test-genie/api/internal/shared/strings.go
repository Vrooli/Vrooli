package shared

import "strings"

// FirstNonEmptyTrimmed returns the first non-empty value after trimming space.
func FirstNonEmptyTrimmed(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
