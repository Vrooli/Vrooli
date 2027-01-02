package capacity

import (
	"testing"

	"github.com/vrooli/vrooli/internal/hostinventory"
)

func TestGPUProcessResidency(t *testing.T) {
	device := GPUIdentity{UUID: "card", Index: 2}
	proc := hostinventory.GPUProcess{GPUUUID: "card", GPUIndex: 2, PID: 42, UsedBytes: 800}
	snapshot := hostinventory.Snapshot{
		RuntimeTools:  map[string]hostinventory.Tool{hostinventory.ToolNvidiaSMI: {Present: true}},
		ProbeStatuses: map[string]string{"nvidia_gpu": "ok", "nvidia_gpu_processes": "ok"},
		GPUProcesses:  []hostinventory.GPUProcess{proc},
	}
	if n, err := device.processBytes(snapshot, 42); err != nil || n != 800 {
		t.Fatalf("bytes %d, error %v", n, err)
	}
	for name, rows := range map[string][]hostinventory.GPUProcess{
		"missing":       nil,
		"duplicate":     {proc, proc},
		"wrong device":  {{GPUUUID: "other", GPUIndex: 2, PID: 42, UsedBytes: 800}},
		"wrong index":   {{GPUUUID: "card", GPUIndex: 1, PID: 42, UsedBytes: 800}},
		"wrong pid":     {{GPUUUID: "card", GPUIndex: 2, PID: 43, UsedBytes: 800}},
		"no allocation": {{GPUUUID: "card", GPUIndex: 2, PID: 42}},
	} {
		snapshot.GPUProcesses = rows
		if _, err := device.processBytes(snapshot, 42); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
	snapshot.GPUProcesses = []hostinventory.GPUProcess{proc}
	snapshot.ProbeStatuses["nvidia_gpu_processes"] = "partial"
	if _, err := device.processBytes(snapshot, 42); err == nil {
		t.Fatal("accepted incomplete probe")
	}
}
