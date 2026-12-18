//go:build !linux

package cliutil

func readPPid(int) (int, bool) { return 0, false }
