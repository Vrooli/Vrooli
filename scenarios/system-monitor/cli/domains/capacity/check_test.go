package capacity

import "testing"

func TestJobDemand(t *testing.T) {
	flags := map[string]string{"cpu-millis": "1000", "memory-mib": "1024"}
	get := func(name string) string { return flags[name] }
	if req, err := jobDemand(get); err != nil || req.GpuIndex != nil {
		t.Fatalf("CPU only: %v %v", req, err)
	}
	flags["gpu-index"] = "0"
	if _, err := jobDemand(get); err == nil {
		t.Fatal("accepted GPU without VRAM")
	}
	flags["gpu-memory-mib"] = "256"
	if req, err := jobDemand(get); err != nil || req.GpuIndex == nil || *req.GpuIndex != 0 || req.GpuMemoryMib != 256 {
		t.Fatalf("GPU zero: %v %v", req, err)
	}
	for _, bad := range []string{"", "0", "-1", "0.5", "2147483648"} {
		flags["cpu-millis"] = bad
		if _, err := jobDemand(get); err == nil {
			t.Errorf("accepted CPU %q", bad)
		}
	}
}

func TestJobDemandDuration(t *testing.T) {
	flags := map[string]string{"cpu-millis": "1000", "memory-mib": "1024"}
	get := func(name string) string { return flags[name] }
	for _, invalid := range []string{"-1", "0", "1.5", "1441"} {
		flags["duration-minutes"] = invalid
		if _, err := jobDemand(get); err == nil {
			t.Fatalf("accepted duration %s", invalid)
		}
	}
	flags["duration-minutes"] = "1440"
	if req, err := jobDemand(get); err != nil || req.DurationMinutes != 1440 {
		t.Fatalf("day request %v, %v", req, err)
	}
}
