//go:build darwin

package infrastructure

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"time"
)

const diskCounterProvenance = "macOS IOKit IOBlockStorageDriver statistics"

const diskQueueUnavailableReason = "macOS IOBlockStorageDriver statistics do not expose in-flight request depth"

func readPhysicalDiskCounters() (diskCounters, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	ioreg := exec.CommandContext(ctx, "/usr/sbin/ioreg", "-r", "-c", "IOBlockStorageDriver", "-k", "Statistics", "-a")
	raw, err := ioreg.Output()
	if err != nil {
		return diskCounters{}, fmt.Errorf("ioreg IOBlockStorageDriver: %w", err)
	}
	plutil := exec.CommandContext(ctx, "/usr/bin/plutil", "-convert", "json", "-o", "-", "--", "-")
	plutil.Stdin = bytes.NewReader(raw)
	converted, err := plutil.Output()
	if err != nil {
		return diskCounters{}, fmt.Errorf("convert IOBlockStorageDriver statistics: %w", err)
	}
	return parseDarwinBlockStorageCounters(converted)
}
