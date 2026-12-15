package convert

import (
	"testing"
	"time"

	"github.com/vrooli/vrooli/scenarios/system-monitor/api/internal/models"
)

func TestDiskPartitionProtoPreservesMeasuredAndFailedEvidence(t *testing.T) {
	at := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	rows := diskPartitionInfoSliceToProto([]models.DiskPartitionInfo{
		{Device: "disk1", MountPoint: "/", FilesystemType: "ext4", Status: "measured", Provenance: "statfs", ObservedAt: at, UsePercent: 42},
		{Device: "disk2", MountPoint: "/Volumes/Offline", Status: "failed", Reason: "read timeout", Provenance: "statfs", ObservedAt: at},
	})
	if len(rows) != 2 || rows[0].Status != "measured" || rows[0].FilesystemType != "ext4" || rows[0].ObservedAt == nil || rows[0].ObservedAt.AsTime() != at {
		t.Fatalf("measured partition evidence = %+v", rows)
	}
	failed := rows[1]
	if failed.Status != "failed" || failed.Reason != "read timeout" || failed.Provenance != "statfs" || failed.ObservedAt == nil {
		t.Fatalf("failed partition evidence = %+v", failed)
	}
	if failed.SizeBytes != 0 || failed.UsedBytes != 0 || failed.AvailableBytes != 0 || failed.UsePercent != 0 {
		t.Fatalf("failed partition leaked capacity numbers: %+v", failed)
	}
}
