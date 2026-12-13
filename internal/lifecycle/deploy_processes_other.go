//go:build !linux

package lifecycle

func procRunningExecutables() ([]string, bool) { return nil, false }
