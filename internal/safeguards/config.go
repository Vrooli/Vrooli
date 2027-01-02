package safeguards

import (
	"strconv"
	"strings"
)

// IntFromConfig converts the numeric forms used by decoded configuration maps
// into an integer. Unknown or malformed values leave the caller's default in
// place.
func IntFromConfig(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(v))
		return n, err == nil
	default:
		return 0, false
	}
}
