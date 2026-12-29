package main

import "golang.org/x/sys/unix"

func publishReviewedBundle(candidate, dest string) error {
	return unix.RenamexNp(candidate, dest, unix.RENAME_EXCL)
}
