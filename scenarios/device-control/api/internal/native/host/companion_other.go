//go:build !windows

package host

func bindWindowsDesktop(*Backend) error { return ErrUnavailable }
