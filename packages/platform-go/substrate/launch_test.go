package substrate

import "testing"

func TestPlanLaunchDerivesFromMachine(t *testing.T) {
	machine := Machine{OS: Linux, Arch: "amd64", Cores: 16, Memory: 32 << 30, Hypervisors: []SubstrateKind{LinuxKVM}}
	plan := PlanLaunch(LinuxKVM, machine, LaunchOptions{Headless: true})
	if plan.Accel != AccelOn {
		t.Fatalf("accel = %q, want %q", plan.Accel, AccelOn)
	}
	if plan.GPU != GPUSoftware {
		t.Fatalf("headless gpu = %q, want %q", plan.GPU, GPUSoftware)
	}
	if plan.Cores != 4 {
		t.Fatalf("cores = %d, want 4 (capped)", plan.Cores)
	}
	if plan.MemoryMB != 8192 {
		t.Fatalf("memory = %d, want 8192 (quarter of 32 GiB, capped)", plan.MemoryMB)
	}
}

func TestPlanLaunchFailsClosedWithoutHypervisor(t *testing.T) {
	plan := PlanLaunch(LinuxKVM, Machine{OS: Windows, Cores: 2}, LaunchOptions{Headless: true})
	if plan.Accel != AccelOff {
		t.Fatalf("accel = %q, want %q without a hypervisor", plan.Accel, AccelOff)
	}
	if len(plan.Reasons) == 0 {
		t.Fatal("expected a reason naming the missing hypervisor")
	}
}

func TestPlanLaunchHonoursOverrides(t *testing.T) {
	machine := Machine{OS: Linux, Cores: 8, Memory: 8 << 30, Hypervisors: []SubstrateKind{LinuxKVM}, GPU: GPU{Present: true, Vendor: "nvidia"}}
	plan := PlanLaunch(LinuxKVM, machine, LaunchOptions{
		Headless: false, Accel: AccelOff, GPU: GPUGuest, Cores: 2, MemoryMB: 3072,
	})
	if plan.Accel != AccelOff || plan.GPU != GPUGuest || plan.Cores != 2 || plan.MemoryMB != 3072 {
		t.Fatalf("overrides not applied: %+v", plan)
	}
}

func TestPlanLaunchUsesHostGPUWhenWindowed(t *testing.T) {
	machine := Machine{OS: Windows, Cores: 4, Hypervisors: []SubstrateKind{WindowsWHPX}, GPU: GPU{Present: true, Vendor: "amd"}}
	plan := PlanLaunch(WindowsWHPX, machine, LaunchOptions{Headless: false})
	if plan.GPU != GPUHost {
		t.Fatalf("windowed gpu = %q, want %q with a present adapter", plan.GPU, GPUHost)
	}
}

func TestPlanLaunchUnmeasuredMemoryUsesDefault(t *testing.T) {
	plan := PlanLaunch(LinuxKVM, Machine{OS: Linux, Cores: 1}, LaunchOptions{})
	if plan.MemoryMB != 2048 {
		t.Fatalf("memory = %d, want 2048 default", plan.MemoryMB)
	}
}
