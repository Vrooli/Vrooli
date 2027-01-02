package support

import "strings"

// OrDash renders missing optional values consistently across CLI reports.
func OrDash(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "-"
	}
	return value
}
