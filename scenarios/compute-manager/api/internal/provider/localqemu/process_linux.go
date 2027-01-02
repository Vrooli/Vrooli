//go:build linux

package localqemu

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func verifyQEMUProcess(pid int, instanceID string) (bool, error) {
	if pid <= 0 {
		return false, nil
	}
	command, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("verify local-QEMU process %d identity: %w", pid, err)
	}
	arguments := strings.Split(strings.TrimRight(string(command), "\x00"), "\x00")
	if !processArgsMatchQEMU(arguments, instanceID) {
		return false, fmt.Errorf("refusing to signal PID %d because it does not identify local-QEMU instance %s", pid, instanceID)
	}
	return true, nil
}

func findQEMUProcessPID(instanceID string) (int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, fmt.Errorf("read process table: %w", err)
	}
	found := 0
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		command, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "cmdline"))
		if err != nil || len(command) == 0 {
			continue
		}
		arguments := strings.Split(strings.TrimRight(string(command), "\x00"), "\x00")
		if !processArgsMatchQEMU(arguments, instanceID) {
			continue
		}
		if found != 0 {
			return 0, fmt.Errorf("multiple QEMU processes claim instance %s", instanceID)
		}
		found = pid
	}
	return found, nil
}
