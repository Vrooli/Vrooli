package gocache

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
)

func verifyAlternateBoundaries(path string, info os.FileInfo) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Geteuid()) || !info.IsDir() {
		return errors.New("alternate cache must be a directory owned by the current user")
	}
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return fmt.Errorf("verify alternate cache mount boundaries: %w", err)
	}
	return checkAlternateMounts(path, string(mounts))
}

func checkAlternateMounts(path, mounts string) error {
	decode := strings.NewReplacer("\\040", " ", "\\011", "\t", "\\012", "\n", "\\134", "\\")
	for _, line := range strings.Split(strings.TrimSpace(mounts), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 6 {
			return errors.New("cannot parse mount boundaries for the alternate cache")
		}
		mount := decode.Replace(fields[4])
		if mount == path || strings.HasPrefix(mount, path+"/") {
			return fmt.Errorf("alternate cache contains a mount boundary at %s", mount)
		}
	}
	return nil
}
