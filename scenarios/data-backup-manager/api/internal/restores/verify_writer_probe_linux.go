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

func defaultVerifyWriterActive(ctx context.Context, restoreID string) (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, fmt.Errorf("list host processes: %w", err)
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return false, err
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
			return false, fmt.Errorf("observe process %d name: %w", pid, err)
		}
		if name != "resource-kopia" && name != "kopia" {
			continue
		}
		command, err := platform.ProcessCommandLine(pid)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return false, fmt.Errorf("observe repository process %d command: %w", pid, err)
		}
		if verifyWriterCommandMatches(name, command, restoreID) {
			return true, nil
		}
	}
	return false, nil
}

func verifyWriterCommandMatches(processName, command, restoreID string) bool {
	if processName != "resource-kopia" && processName != "kopia" {
		return false
	}
	command = strings.ToLower(command)
	needle := "dbm-verify-" + strings.ToLower(strings.TrimSpace(restoreID))
	return needle != "dbm-verify-" && strings.Contains(command, needle) && strings.Contains(command, "snapshot") && strings.Contains(command, "restore")
}
