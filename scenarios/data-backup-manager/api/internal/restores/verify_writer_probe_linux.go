//go:build linux

package restores

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	platform "github.com/vrooli/platform-go"
)

// verifyWriters finds the repository processes that fill the scratch folder of
// one verification. They outlive an API that was killed.
func verifyWriters(ctx context.Context, restoreID string) ([]int, error) {
	var found []int
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("list host processes: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		name, err := platform.ProcessName(pid)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("observe process %d name: %w", pid, err)
		}
		if name != "resource-kopia" && name != "kopia" {
			continue
		}
		command, err := platform.ProcessCommandLine(pid)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("observe repository process %d command: %w", pid, err)
		}
		if verifyWriterCommandMatches(name, command, restoreID) {
			found = append(found, pid)
		}
	}
	return found, nil
}

func verifyWriterCommandMatches(processName, command, restoreID string) bool {
	if processName != "resource-kopia" && processName != "kopia" {
		return false
	}
	command = strings.ToLower(command)
	needle := "dbm-verify-" + strings.ToLower(strings.TrimSpace(restoreID))
	return needle != "dbm-verify-" && strings.Contains(command, needle) && strings.Contains(command, "snapshot") && strings.Contains(command, "restore")
}
