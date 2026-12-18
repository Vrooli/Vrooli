//go:build !linux

package capacity

func processStartTicks(int) (uint64, bool) { return 0, false }
