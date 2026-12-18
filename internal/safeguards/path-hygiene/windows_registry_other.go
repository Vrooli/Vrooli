//go:build !windows

package pathhygiene

import "errors"

func readWindowsUserPath() (string, error) {
	return "", errors.New("Windows user PATH registry is unavailable on this host")
}

func writeWindowsUserPath(string) error {
	return errors.New("Windows user PATH registry is unavailable on this host")
}
