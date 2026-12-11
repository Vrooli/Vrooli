package technique

import (
	"fmt"
	"regexp"
	"strconv"
)

// The iteration-rate suffix distinguishes sampling from byte-loading bars.
var sdSamplerLine = regexp.MustCompile(`\|[#=> ]*\|\s*(\d+)/(\d+)\s*-\s*[0-9.]+\s*(?:s/it|it/s)`)

// SamplingProgress parses an sd-cli sampler update without exposing its logs.
func SamplingProgress(line string) (float64, string, bool) {
	m := sdSamplerLine.FindStringSubmatch(line)
	if m == nil {
		return 0, "", false
	}
	cur, e1 := strconv.Atoi(m[1])
	total, e2 := strconv.Atoi(m[2])
	if e1 != nil || e2 != nil || total <= 0 {
		return 0, "", false
	}
	cur = min(cur, total)
	return float64(cur) / float64(total), fmt.Sprintf("sampling step %d/%d", cur, total), true
}
