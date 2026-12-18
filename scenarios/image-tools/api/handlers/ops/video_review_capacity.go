package ops

import (
	"fmt"
	"strconv"
	"strings"
)

// VideoReviewRAMBytes parses an operator estimate, not a hard memory limit.
func VideoReviewRAMBytes(raw string) (int64, error) {
	if strings.TrimSpace(raw) == "" {
		return 2 << 30, nil
	}
	mib, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || mib < 256 || mib > 65536 {
		return 0, fmt.Errorf("video review RAM estimate must be 256 to 65536 MiB")
	}
	return mib << 20, nil
}
