//go:build !windows

package main

import (
	"errors"
	"os"
	"strconv"
	"syscall"
)

func checkVaultAccess(path, account string, directory bool) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || strconv.FormatUint(uint64(stat.Uid), 10) != account || info.Mode().Perm()&0o077 != 0 || info.IsDir() != directory || (!directory && (!info.Mode().IsRegular() || stat.Nlink != 1)) {
		return errors.New("vault path requires private permissions and service account ownership")
	}
	return nil
}
