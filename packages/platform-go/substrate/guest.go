package substrate

import "runtime"

// GuestKind returns the substrate kind that hosts a hardware-accelerated guest
// on the current host: linux-kvm on Linux, windows-whpx on Windows, macos-hvf
// on macOS. It returns the empty kind where no guest hypervisor is catalogued.
//
// It is the single answer to "which guest substrate is this host?" so a guest
// runtime never repeats an operating-system switch and the platform set is
// defined in exactly one place.
func GuestKind() SubstrateKind {
	switch runtime.GOOS {
	case "linux":
		return LinuxKVM
	case "windows":
		return WindowsWHPX
	case "darwin":
		return MacOSHVF
	default:
		return ""
	}
}

// GuestOnHost returns the guest substrate this host is and whether a probe found
// its hypervisor present. An empty kind means the host defines no guest
// substrate at all.
func GuestOnHost() (SubstrateKind, bool) {
	kind := GuestKind()
	if kind == "" {
		return "", false
	}
	return kind, CurrentMachine().HasHypervisor(kind)
}

// GuestSubstrates returns the execution substrates that can host a
// hardware-accelerated guest, in declared preference order. It is the set a
// guest operation resolves against a fleet inventory, so a host that cannot host
// a guest can still route it to one that can.
func GuestSubstrates() []SubstrateKind {
	return []SubstrateKind{LinuxKVM, WindowsWHPX, MacOSHVF}
}

// GuestRequirement is the placement requirement for a hardware-accelerated
// guest: any of the guest substrates, on any machine that offers one.
func GuestRequirement() Requirement {
	kinds := GuestSubstrates()
	names := make([]string, 0, len(kinds))
	for _, kind := range kinds {
		names = append(names, string(kind))
	}
	return RequirementFor(names)
}
