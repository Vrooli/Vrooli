//go:build !linux

package programs

import "time"

func processMemoryBytes(int) (int64, bool) { return 0, false }

func processCPUTime(int) (time.Duration, bool) { return 0, false }
