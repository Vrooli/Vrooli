//go:build !linux

package orchestration

import "time"

func hostProcessStartTimePlatform(int, time.Time) time.Time { return time.Time{} }
