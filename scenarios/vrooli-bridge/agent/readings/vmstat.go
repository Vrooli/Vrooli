package readings

import (
	"strconv"
	"strings"
)

// parseVMStat returns the bytes macOS cannot drop: anonymous pages less the
// purgeable ones, wired pages and the pages the compressor occupies. Any
// missing counter makes the answer unknown.
func parseVMStat(out string) (int64, bool) {
	header, _, _ := strings.Cut(out, "\n")
	_, rest, ok := strings.Cut(header, "page size of ")
	if !ok {
		return 0, false
	}
	size, _, _ := strings.Cut(rest, " ")
	pageSize, err := strconv.ParseInt(size, 10, 64)
	if err != nil || pageSize <= 0 {
		return 0, false
	}
	pages := map[string]int64{}
	for _, line := range strings.Split(out, "\n") {
		name, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if n, err := strconv.ParseInt(strings.Trim(value, " ."), 10, 64); err == nil {
			pages[name] = n
		}
	}
	anonymous, a := pages["Anonymous pages"]
	purgeable, p := pages["Pages purgeable"]
	wired, w := pages["Pages wired down"]
	compressed, c := pages["Pages occupied by compressor"]
	if !a || !p || !w || !c {
		return 0, false
	}
	return (anonymous - purgeable + wired + compressed) * pageSize, true
}
