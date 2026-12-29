package main

import "golang.org/x/sys/unix"

func publishReviewedBundle(candidate, dest string) error {
	return unix.Renameat2(unix.AT_FDCWD, candidate, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE)
}
