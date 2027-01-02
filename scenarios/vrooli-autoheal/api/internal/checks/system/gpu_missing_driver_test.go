package system

import (
	"context"
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
	"github.com/vrooli/vrooli/scenarios/vrooli-autoheal/api/internal/checks"
)

type gpuSnapshotFixture struct{ snapshot hostinventory.Snapshot }

func (f gpuSnapshotFixture) Collect(context.Context) (hostinventory.Snapshot, error) {
	return f.snapshot, nil
}

func TestGPUCheckReportsUnusableEnumeratedNVIDIAHardware(t *testing.T) {
	if checkOS != "linux" {
		t.Skip("NVIDIA health check is Linux-specific")
	}
	cases := []struct {
		name     string
		snapshot hostinventory.Snapshot
		want     checks.Status
	}{
		{"missing driver", hostinventory.Snapshot{Devices: []hostinventory.Device{{ID: "pci:0000:01:00.0", Class: hostinventory.DeviceClassGraphics, VendorID: "10de"}}}, checks.StatusWarning},
		{"no NVIDIA hardware", hostinventory.Snapshot{Devices: []hostinventory.Device{{Class: hostinventory.DeviceClassGraphics, VendorID: "1002"}}, ProbeStatuses: map[string]string{"device_tree": "ok"}}, checks.StatusOK},
		{"device probe failed", hostinventory.Snapshot{ProbeStatuses: map[string]string{"device_tree": "failed"}}, checks.StatusWarning},
		{"device probe missing", hostinventory.Snapshot{}, checks.StatusWarning},
		{"uppercase vendor prefix", hostinventory.Snapshot{Devices: []hostinventory.Device{{Class: hostinventory.DeviceClassGraphics, VendorID: "0X10DE"}}, ProbeStatuses: map[string]string{"device_tree": "ok"}}, checks.StatusWarning},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := NewGPUCheck(WithGPUHostCollector(gpuSnapshotFixture{tc.snapshot})).Run(context.Background())
			if got.Status != tc.want {
				t.Fatalf("status = %s, want %s: %s", got.Status, tc.want, got.Message)
			}
		})
	}
}
