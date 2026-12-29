package main

import "golang.org/x/sys/windows"

func publishReviewedBundle(candidate, dest string) error {
	from, err := windows.UTF16PtrFromString(candidate)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dest)
	if err != nil {
		return err
	}
	return windows.MoveFile(from, to)
}
