//go:build linux

package capacity

import (
	"os"
	"strconv"
	"strings"
)

// processStartTicks reads field 22 (starttime) of /proc/<pid>/stat. The command
// name is parenthesised and may hold spaces, so fields are counted after the
// last closing parenthesis.
func processStartTicks(pid int) (uint64, bool) {
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	text := string(raw)
	end := strings.LastIndex(text, ")")
	if end < 0 {
		return 0, false
	}
	fields := strings.Fields(text[end+1:])
	// fields[0] is field 3 (state); starttime is field 22.
	if len(fields) < 20 {
		return 0, false
	}
	start, err := strconv.ParseUint(fields[19], 10, 64)
	return start, err == nil
}
