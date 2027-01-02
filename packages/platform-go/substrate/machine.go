package substrate

import "runtime"

// Machine is the host profile that launch decisions read. It reports what this
// machine physically is so a guest runtime can choose acceleration, GPU,
// memory and core flags from facts instead of constants. Every field is
// best-effort: an unknown value is the zero value, never a guess.
type Machine struct {
	OS     HostOS `json:"os"`
	Arch   string `json:"arch"`
	Cores  int    `json:"cores"`
	Memory uint64 `json:"memory_bytes,omitempty"`
	// Hypervisors are the hardware-virtualisation substrates this machine
	// offers (linux-kvm, windows-whpx, macos-hvf). It is derived from Detect,
	// so a missing hypervisor is absent rather than assumed.
	Hypervisors []SubstrateKind `json:"hypervisors,omitempty"`
	// GPU is present when a host graphics adapter could be identified.
	GPU GPU `json:"gpu"`
}

// GPU is a best-effort description of the host graphics adapter.
type GPU struct {
	Present bool   `json:"present"`
	Vendor  string `json:"vendor,omitempty"`
}

// CurrentMachine profiles this machine now.
func CurrentMachine() Machine {
	m := Machine{OS: HostOSFromGOOS(runtime.GOOS), Arch: runtime.GOARCH, Cores: runtime.NumCPU(), Memory: totalMemoryBytes(), GPU: gpuAdapter()}
	for _, observation := range Detect() {
		if !observation.Available {
			continue
		}
		switch kind := SubstrateKind(observation.ID); kind {
		case LinuxKVM, WindowsWHPX, MacOSHVF:
			m.Hypervisors = append(m.Hypervisors, kind)
		}
	}
	return m
}

// Accelerated reports whether the machine offers any hardware hypervisor.
func (m Machine) Accelerated() bool { return len(m.Hypervisors) > 0 }

// HasHypervisor reports whether the machine offers the given hypervisor kind.
func (m Machine) HasHypervisor(kind SubstrateKind) bool {
	for _, present := range m.Hypervisors {
		if present == kind {
			return true
		}
	}
	return false
}
