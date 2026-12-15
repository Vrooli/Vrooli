package services

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestVolumeInventorySkipsAttributionAndKeepsPressure(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	mount := t.TempDir()
	dir := filepath.Join(mount, "data")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "large")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, 51<<20); err != nil {
		t.Fatal(err)
	}
	volumes := []models.DiskPartitionInfo{{MountPoint: mount, UsePercent: 90, Status: "measured", ObservedAt: now}}
	request := models.DiskDetailRequest{Mount: mount, VolumesOnly: true, IncludeFiles: true, Depth: 4}
	inventory, err := diskDetailForMount(ctx, request, volumes, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if inventory.Depth != 0 || inventory.TopDirectories != nil || inventory.LargestFiles != nil {
		t.Fatalf("expected inventory without attribution: %+v", inventory)
	}
	if inventory.ActiveMount != mount || !inventory.Timestamp.Equal(now) || len(inventory.Partitions) != 1 || inventory.Partitions[0] != volumes[0] || !strings.Contains(strings.Join(inventory.Notes, " "), "High disk pressure") {
		t.Fatalf("missing volume evidence: %+v", inventory)
	}
	if _, err := diskDetailForMount(ctx, request, nil, nil, now); err == nil {
		t.Fatal("inventory accepted an unknown mount")
	}
	// The same fixture must still yield attribution on the default scan path.
	scan, err := diskDetailForMount(ctx, models.DiskDetailRequest{Mount: mount, IncludeFiles: true}, volumes, nil, now)
	if err != nil {
		t.Fatal(err)
	}
	if scan.Depth != 2 {
		t.Fatalf("default scan depth = %d", scan.Depth)
	}
	if runtime.GOOS == "linux" && (len(scan.TopDirectories) != 1 || scan.TopDirectories[0].Path != dir || len(scan.LargestFiles) != 1 || scan.LargestFiles[0].Path != path) {
		t.Fatalf("incomplete scan: %+v", scan)
	}
}

func TestVolumeInventoryDoesNotWarnOnUnreliablePressure(t *testing.T) {
	mount := t.TempDir()
	for _, status := range []string{"stale", "failed", "not_yet_sampled"} {
		volumes := []models.DiskPartitionInfo{{MountPoint: mount, Status: status, UsePercent: 97}}
		inventory, err := diskDetailForMount(context.Background(), models.DiskDetailRequest{Mount: mount, VolumesOnly: true}, volumes, nil, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(strings.Join(inventory.Notes, " "), "High disk pressure") {
			t.Errorf("pressure warning on %s data", status)
		}
	}
}
